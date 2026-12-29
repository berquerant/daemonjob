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
	"errors"
	"fmt"
	"strings"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func evaluateDaemonJob(item *ResourceInspection, waitFor WaitFor, opts WaitOptions) (bool, error) {
	if waitFor == WaitForBroadcastComplete {
		return evaluateBroadcastJobOnly(item)
	}
	if opts.FailFast && len(opts.Nodes) == 0 {
		return evaluateConditionWait(item, daemonjobv1.TypeDaemonJobComplete, daemonjobv1.TypeDaemonJobDegraded, opts.FailFast)
	}
	if len(item.Runs) == 0 || item.Runs[0].BroadcastJob == nil {
		return false, nil
	}
	bj := item.Runs[0].BroadcastJob
	if bj.Status == jobStatusFailed {
		return true, formatFailedRunError("broadcast Job failed", bj, item.TerminationLogs)
	}
	if bj.Status != jobStatusComplete {
		return false, nil
	}
	return evaluateWorkers(item.Runs[0].Workers, opts.Nodes, opts.FailFast, item.TerminationLogs)
}

func evaluateBroadcastJobOnly(item *ResourceInspection) (bool, error) {
	if len(item.Runs) == 0 || item.Runs[0].BroadcastJob == nil {
		return false, nil
	}
	bj := item.Runs[0].BroadcastJob
	switch bj.Status {
	case jobStatusComplete:
		return true, nil
	case jobStatusFailed:
		return true, formatFailedRunError("broadcast Job failed", bj, item.TerminationLogs)
	default:
		return false, nil
	}
}

func evaluateDaemonCronJob(item *ResourceInspection, waitFor WaitFor, opts WaitOptions, existingUIDs map[types.UID]struct{}) (bool, error) {
	if waitFor == WaitForAvailable {
		return evaluateConditionWait(item, daemonjobv1.TypeDaemonCronJobAvailable, daemonjobv1.TypeDaemonCronJobDegraded, opts.FailFast)
	}
	run := selectTargetBroadcastRun(item.Runs, opts.Run, existingUIDs)
	if run == nil || run.BroadcastJob == nil {
		return false, nil
	}
	if run.BroadcastJob.Status == jobStatusFailed {
		return true, formatFailedRunError("broadcast Job failed", run.BroadcastJob, item.TerminationLogs)
	}
	if run.BroadcastJob.Status != jobStatusComplete {
		return false, nil
	}
	if waitFor == WaitForBroadcastComplete {
		return true, nil
	}
	return evaluateWorkers(run.Workers, opts.Nodes, opts.FailFast, item.TerminationLogs)
}

func checkDaemonCronJobSetRun(ctx context.Context, c client.Client, name, namespace string, opts WaitOptions, existingJobUIDs map[types.UID]struct{}, targetNodes map[string]struct{}) (bool, error) {
	item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
	if err != nil {
		return false, err
	}
	switch opts.Run {
	case runSelectorLatest:
		return evaluateLatestCronJobSet(item, targetNodes, opts.FailFast)
	case runSelectorNext:
		return evaluateNextCronJobSet(item, targetNodes, existingJobUIDs, opts)
	default:
		return evaluateManualCronJobSet(ctx, c, item, name, namespace, opts)
	}
}

func evaluateLatestCronJobSet(item *ResourceInspection, targetNodes map[string]struct{}, failFast bool) (bool, error) {
	var workers []WorkerSummary
	for _, ncj := range item.NodeCronJobs {
		if !matchesNodeSet(targetNodes, ncj.NodeName) {
			continue
		}
		if len(ncj.Jobs) == 0 {
			return false, nil
		}
		workers = append(workers, ncj.Jobs[0])
	}
	return evaluateWorkers(workers, nil, failFast, item.TerminationLogs)
}

func evaluateNextCronJobSet(item *ResourceInspection, targetNodes map[string]struct{}, existingJobUIDs map[types.UID]struct{}, opts WaitOptions) (bool, error) {
	var workers []WorkerSummary
	matchedNodes := 0
	for _, ncj := range item.NodeCronJobs {
		if !matchesNodeSet(targetNodes, ncj.NodeName) {
			continue
		}
		matchedNodes++
		newest := findNewJob(ncj.Jobs, existingJobUIDs)
		if newest == nil {
			return false, nil
		}
		workers = append(workers, *newest)
	}
	if matchedNodes == 0 {
		if len(targetNodes) > 0 {
			return true, fmt.Errorf("no per-node CronJobs matched --node filter %v", opts.Nodes)
		}
		return true, nil
	}
	return evaluateWorkers(workers, nil, opts.FailFast, item.TerminationLogs)
}

func findNewJob(jobs []WorkerSummary, existing map[types.UID]struct{}) *WorkerSummary {
	for i := range jobs {
		if _, existed := existing[jobs[i].Job.UID]; !existed {
			return &jobs[i]
		}
	}
	return nil
}

func evaluateManualCronJobSet(ctx context.Context, c client.Client, item *ResourceInspection, name, namespace string, opts WaitOptions) (bool, error) {
	jobList := &batchv1.JobList{}
	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonCronJobSetName: name,
		daemonjobctl.LabelManualRun:                   opts.Run,
	})
	if err := c.List(ctx, jobList, &client.ListOptions{Namespace: namespace, LabelSelector: sel}); err != nil {
		return false, err
	}
	if len(jobList.Items) == 0 {
		return false, nil
	}
	runs := selectRuns(item.Runs, opts.Run)
	if len(runs) == 0 {
		return false, nil
	}
	return evaluateWorkers(runs[0].Workers, opts.Nodes, opts.FailFast, item.TerminationLogs)
}

func evaluateConditionWait(item *ResourceInspection, successType, degradedType string, failFast bool) (bool, error) {
	var successCond, degradedCond *ConditionSummary
	for i := range item.StatusSummary.Conditions {
		c := &item.StatusSummary.Conditions[i]
		if c.ObservedGeneration != item.Generation {
			continue
		}
		switch c.Type {
		case successType:
			successCond = c
		case degradedType:
			degradedCond = c
		}
	}
	if successCond != nil && successCond.Status == string(metav1.ConditionTrue) {
		return true, nil
	}
	if failFast && degradedCond != nil && degradedCond.Status == string(metav1.ConditionTrue) {
		msg := fmt.Sprintf("%s/%s entered %s (%s: %s)", item.Kind, item.Name, degradedType, degradedCond.Reason, degradedCond.Message)
		if len(item.TerminationLogs) > 0 {
			parts := make([]string, 0, len(item.TerminationLogs))
			for _, tl := range item.TerminationLogs {
				parts = append(parts, fmt.Sprintf("[%s/%s] %s exit=%d message=%q", displayNode(tl.NodeName), tl.PodName, tl.ContainerName, tl.ExitCode, tl.Message))
			}
			msg += "\n" + strings.Join(parts, "\n")
		}
		return true, errors.New(msg)
	}
	return false, nil
}

func evaluateWorkers(workers []WorkerSummary, nodes []string, failFast bool, termLogs []TerminationEntry) (bool, error) {
	filtered := filterWorkersByNodes(workers, nodes)
	if len(nodes) > 0 && len(filtered) == 0 {
		return true, fmt.Errorf("no worker Jobs matched --node filter %v", nodes)
	}
	// Zero matched nodes (with no --node filter) succeeds cleanly.
	if len(filtered) == 0 {
		return true, nil
	}
	var failed []WorkerSummary
	pending := false
	for _, w := range filtered {
		switch w.Job.Status {
		case jobStatusComplete:
		case jobStatusFailed:
			failed = append(failed, w)
			if failFast {
				return true, formatFailedWorkersError(failed, termLogs)
			}
		default:
			pending = true
		}
	}
	if pending {
		return false, nil
	}
	if len(failed) > 0 {
		return true, formatFailedWorkersError(failed, termLogs)
	}
	return true, nil
}

func filterWorkersByNodes(workers []WorkerSummary, nodes []string) []WorkerSummary {
	if len(nodes) == 0 {
		return workers
	}
	nodeSet := makeStringSet(nodes)
	var out []WorkerSummary
	for _, w := range workers {
		if _, ok := nodeSet[w.NodeName]; ok {
			out = append(out, w)
		}
	}
	return out
}

func formatFailedWorkersError(failed []WorkerSummary, termLogs []TerminationEntry) error {
	var lines []string
	failedPods := map[string]struct{}{}
	for _, w := range failed {
		lines = append(lines, fmt.Sprintf("worker Job/%s (node=%s) failed (%s: %s)", w.Job.Name, displayNode(w.NodeName), w.Job.Reason, w.Job.Message))
		for _, p := range w.Pods {
			failedPods[p.Name] = struct{}{}
		}
	}
	for _, tl := range termLogs {
		if _, ok := failedPods[tl.PodName]; ok {
			lines = append(lines, fmt.Sprintf("  [%s/%s] %s exit=%d message=%q", displayNode(tl.NodeName), tl.PodName, tl.ContainerName, tl.ExitCode, tl.Message))
		}
	}
	return errors.New(strings.Join(lines, "\n"))
}

func selectTargetBroadcastRun(runs []RunInspection, runSel string, existingUIDs map[types.UID]struct{}) *RunInspection {
	switch runSel {
	case runSelectorLatest:
		if len(runs) == 0 {
			return nil
		}
		return &runs[0]
	case runSelectorNext:
		for i := range runs {
			if runs[i].BroadcastJob != nil {
				if _, existed := existingUIDs[runs[i].BroadcastJob.UID]; !existed {
					return &runs[i]
				}
			}
		}
		return nil
	default:
		for i := range runs {
			if runs[i].ID == runSel || runs[i].ManualRunID == runSel {
				return &runs[i]
			}
		}
		return nil
	}
}

func makeStringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, v := range values {
		set[v] = struct{}{}
	}
	return set
}

func matchesNodeSet(set map[string]struct{}, nodeName string) bool {
	if len(set) == 0 {
		return true
	}
	_, ok := set[nodeName]
	return ok
}
