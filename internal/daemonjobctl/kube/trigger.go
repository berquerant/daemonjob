// Copyright 2026 berquerant.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package kube

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"sort"
	"strings"
	"time"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

const (
	dryRunNone   = "none"
	dryRunClient = "client"
	dryRunServer = "server"
)

// TriggerOptions configures manual Job creation from DaemonCronJob or DaemonCronJobSet CronJobs.
type TriggerOptions struct {
	Nodes        []string
	RunID        string
	DryRun       string // none | client | server
	Wait         bool
	Timeout      time.Duration
	FailFast     bool
	PollInterval time.Duration
}

// TriggerResult summarizes the Jobs constructed or created by Trigger.
type TriggerResult struct {
	RunID  string
	Jobs   []*batchv1.Job
	DryRun string
}

// GenerateRunID returns a DNS-1123-compatible timestamped run identifier (YYYYMMDD-HHMMSS-<4hex>).
func GenerateRunID(now time.Time) string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return now.UTC().Format("20060102-150405")
	}
	return fmt.Sprintf("%s-%s", now.UTC().Format("20060102-150405"), hex.EncodeToString(b[:]))
}

// Trigger creates manual Jobs from the CronJob(s) managed by a DaemonCronJob or DaemonCronJobSet.
// No OwnerReferences are attached to the created Jobs (matching `kubectl create job --from=cronjob`).
func Trigger(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts TriggerOptions, out, errOut io.Writer) (*TriggerResult, error) {
	dryRun, runID, err := validateTriggerOptions(ref.Kind, opts)
	if err != nil {
		return nil, err
	}
	jobs, err := buildTriggerJobs(ctx, c, ref, namespace, runID, opts.Nodes)
	if err != nil {
		return nil, err
	}
	res := &TriggerResult{RunID: runID, Jobs: jobs, DryRun: dryRun}
	if dryRun == dryRunClient {
		return res, writeTriggerClientYAML(out, jobs)
	}
	if err := applyTriggerJobs(ctx, c, jobs, runID, dryRun, out); err != nil {
		return nil, err
	}
	if dryRun == dryRunNone && opts.Wait {
		if err := Wait(ctx, c, ref, namespace, WaitOptions{
			For: WaitForComplete, Run: runID, Nodes: opts.Nodes,
			FailFast: opts.FailFast, Timeout: opts.Timeout, PollInterval: opts.PollInterval,
		}, errOut); err != nil {
			return res, err
		}
	}
	return res, nil
}

func validateTriggerOptions(kind ResourceKind, opts TriggerOptions) (string, string, error) {
	if kind == KindDaemonJob {
		return "", "", fmt.Errorf("trigger is only supported for DaemonCronJob and DaemonCronJobSet (DaemonJob is already one-shot)")
	}
	if kind == KindDaemonCronJob && len(opts.Nodes) > 0 {
		return "", "", fmt.Errorf("--node is not supported for DaemonCronJob trigger (broadcast Jobs always fan out to all matching nodes)")
	}
	dryRun := strings.ToLower(strings.TrimSpace(opts.DryRun))
	if dryRun == "" {
		dryRun = dryRunNone
	}
	switch dryRun {
	case dryRunNone, dryRunClient, dryRunServer:
	default:
		return "", "", fmt.Errorf("invalid --dry-run value %q (supported: none, client, server)", opts.DryRun)
	}
	runID := strings.TrimSpace(opts.RunID)
	if runID == "" {
		runID = GenerateRunID(time.Now())
	} else if errs := validation.IsDNS1123Label(runID); len(errs) > 0 {
		return "", "", fmt.Errorf("invalid --run-id %q (must be a valid DNS-1123 label): %s", runID, strings.Join(errs, "; "))
	}
	return dryRun, runID, nil
}

func buildTriggerJobs(ctx context.Context, c client.Client, ref ResourceRef, namespace, runID string, nodes []string) ([]*batchv1.Job, error) {
	switch ref.Kind {
	case KindDaemonCronJob:
		return buildDaemonCronJobManualJobs(ctx, c, ref.Name, namespace, runID)
	case KindDaemonCronJobSet:
		return buildDaemonCronJobSetManualJobs(ctx, c, ref.Name, namespace, runID, nodes)
	default:
		return nil, fmt.Errorf("unsupported resource kind %q", ref.Kind)
	}
}

func writeTriggerClientYAML(out io.Writer, jobs []*batchv1.Job) error {
	for i, j := range jobs {
		if i > 0 {
			if _, err := fmt.Fprintln(out, "---"); err != nil {
				return err
			}
		}
		b, err := yaml.Marshal(j)
		if err != nil {
			return fmt.Errorf("marshal job %s: %w", j.Name, err)
		}
		if _, err := out.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func applyTriggerJobs(ctx context.Context, c client.Client, jobs []*batchv1.Job, runID, dryRun string, out io.Writer) error {
	// Stage 1: Validate every Job with server-side dry-run before creating any Job.
	for _, j := range jobs {
		if err := c.Create(ctx, j.DeepCopy(), client.DryRunAll); err != nil {
			return fmt.Errorf("server-side dry-run failed for job %s/%s: %w", j.Namespace, j.Name, err)
		}
	}
	if dryRun == "server" {
		for _, j := range jobs {
			_, _ = fmt.Fprintf(out, "job.batch/%s validated (run-id=%s, server dry run)\n", j.Name, runID)
		}
		return nil
	}
	// Stage 2: Create all validated Jobs.
	for _, j := range jobs {
		if err := c.Create(ctx, j); err != nil {
			return fmt.Errorf("create job %s/%s: %w", j.Namespace, j.Name, err)
		}
		_, _ = fmt.Fprintf(out, "job.batch/%s created (run-id=%s)\n", j.Name, runID)
	}
	return nil
}

func buildDaemonCronJobManualJobs(ctx context.Context, c client.Client, name, namespace, runID string) ([]*batchv1.Job, error) {
	dcj := &daemonjobv1.DaemonCronJob{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, dcj); err != nil {
		return nil, fmt.Errorf("get DaemonCronJob %s/%s: %w", namespace, name, err)
	}
	cjList := &batchv1.CronJobList{}
	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonCronJobName: name,
		controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleBroadcast,
	})
	if err := c.List(ctx, cjList, &client.ListOptions{Namespace: namespace, LabelSelector: sel}); err != nil {
		return nil, fmt.Errorf("list broadcast CronJobs for DaemonCronJob %s/%s: %w", namespace, name, err)
	}
	if len(cjList.Items) == 0 {
		return nil, fmt.Errorf("no broadcast CronJob found for DaemonCronJob %s/%s", namespace, name)
	}
	sort.Slice(cjList.Items, func(i, j int) bool {
		return cjList.Items[i].Name < cjList.Items[j].Name
	})
	return []*batchv1.Job{buildJobFromCronJob(&cjList.Items[0], runID, false)}, nil
}

func buildDaemonCronJobSetManualJobs(ctx context.Context, c client.Client, name, namespace, runID string, nodes []string) ([]*batchv1.Job, error) {
	dcjs := &daemonjobv1.DaemonCronJobSet{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, dcjs); err != nil {
		return nil, fmt.Errorf("get DaemonCronJobSet %s/%s: %w", namespace, name, err)
	}
	cjList := &batchv1.CronJobList{}
	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonCronJobSetName: name,
		controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
	})
	if err := c.List(ctx, cjList, &client.ListOptions{Namespace: namespace, LabelSelector: sel}); err != nil {
		return nil, fmt.Errorf("list per-node CronJobs for DaemonCronJobSet %s/%s: %w", namespace, name, err)
	}
	if len(cjList.Items) == 0 {
		return nil, fmt.Errorf("no per-node CronJobs found for DaemonCronJobSet %s/%s", namespace, name)
	}

	nodeFilter := map[string]struct{}{}
	for _, n := range nodes {
		nodeFilter[n] = struct{}{}
	}
	var jobs []*batchv1.Job
	for i := range cjList.Items {
		cj := &cjList.Items[i]
		resolvedNode := ResolveNodeName(cj.Spec.JobTemplate.Spec.Template.Spec.Affinity, cj.Labels, "")
		if len(nodeFilter) > 0 {
			if _, ok := nodeFilter[resolvedNode]; !ok {
				continue
			}
		}
		jobs = append(jobs, buildJobFromCronJob(cj, runID, true))
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("no per-node CronJobs matched --node filter %v for DaemonCronJobSet %s/%s", nodes, namespace, name)
	}
	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].Name < jobs[j].Name
	})
	return jobs, nil
}

func buildJobFromCronJob(cj *batchv1.CronJob, runID string, propagateLabelToPod bool) *batchv1.Job {
	tmpl := cj.Spec.JobTemplate.DeepCopy()
	jobLabels := maps.Clone(tmpl.Labels)
	if jobLabels == nil {
		jobLabels = map[string]string{}
	}
	for _, k := range []string{"controller-uid", "job-name", "batch.kubernetes.io/controller-uid", "batch.kubernetes.io/job-name"} {
		delete(jobLabels, k)
	}
	// Ensure daemonjob tracking labels are preserved even if the CronJob template omits them.
	for _, k := range []string{
		controller.DaemonJobLabelDaemonCronJobName,
		controller.DaemonJobLabelDaemonCronJobSetName,
		controller.DaemonJobLabelRole,
		controller.DaemonJobLabelNode,
	} {
		if _, exists := jobLabels[k]; !exists {
			if v, ok := cj.Labels[k]; ok {
				jobLabels[k] = v
			}
		}
	}
	jobLabels[daemonjobctl.LabelManualRun] = runID

	jobAnnotations := maps.Clone(tmpl.Annotations)
	if jobAnnotations == nil {
		jobAnnotations = map[string]string{}
	}
	jobAnnotations[daemonjobctl.AnnotationCronJobInstantiate] = daemonjobctl.InstantiateManual

	tmpl.Spec.Selector = nil
	if propagateLabelToPod {
		if tmpl.Spec.Template.Labels == nil {
			tmpl.Spec.Template.Labels = map[string]string{}
		}
		tmpl.Spec.Template.Labels[daemonjobctl.LabelManualRun] = runID
	}

	return &batchv1.Job{
		APIVersion: batchv1.SchemeGroupVersion.String(),
		Kind:       "Job",
		ObjectMeta: metav1.ObjectMeta{
			Name:        controller.BoundedResourceName(controller.MaxJobNameLength, cj.Name, "manual", runID),
			Namespace:   cj.Namespace,
			Labels:      jobLabels,
			Annotations: jobAnnotations,
			// OwnerReferences intentionally omitted to match `kubectl create job --from=cronjob`.
		},
		Spec: tmpl.Spec,
	}
}
