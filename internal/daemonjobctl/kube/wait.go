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
	"io"
	"strings"
	"time"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// WaitFor enumerates supported wait conditions.
type WaitFor string

const (
	WaitForComplete          WaitFor = "complete"
	WaitForAvailable         WaitFor = "available"
	WaitForBroadcastComplete WaitFor = "broadcast-complete"

	DefaultWaitTimeout      = 5 * time.Minute
	defaultWaitPollInterval = 1 * time.Second
)

// WaitOptions configures `daemonjobctl wait` behavior.
type WaitOptions struct {
	For          WaitFor
	Run          string // "" | "latest" | "next" | <id>
	Nodes        []string
	FailFast     bool
	Timeout      time.Duration
	PollInterval time.Duration
}

// ResolveWaitFor validates and computes the effective WaitFor condition for a ResourceKind.
func ResolveWaitFor(kind ResourceKind, opts WaitOptions) (WaitFor, error) {
	waitFor := opts.For
	if waitFor == "" {
		switch kind {
		case KindDaemonJob:
			waitFor = WaitForComplete
		case KindDaemonCronJob, KindDaemonCronJobSet:
			if opts.Run != "" {
				waitFor = WaitForComplete
			} else {
				waitFor = WaitForAvailable
			}
		default:
			return "", fmt.Errorf("unsupported resource kind %q", kind)
		}
	}

	switch waitFor {
	case WaitForComplete, WaitForAvailable, WaitForBroadcastComplete:
	default:
		return "", fmt.Errorf("invalid --for condition %q (supported: complete, available, broadcast-complete)", waitFor)
	}

	if kind == KindDaemonJob && opts.Run != "" {
		return "", fmt.Errorf("--run is not supported for DaemonJob")
	}
	if kind == KindDaemonCronJobSet && waitFor == WaitForBroadcastComplete {
		return "", fmt.Errorf("--for=broadcast-complete is not supported for DaemonCronJobSet (it has no broadcast Job)")
	}
	if (kind == KindDaemonCronJob || kind == KindDaemonCronJobSet) && (waitFor == WaitForComplete || waitFor == WaitForBroadcastComplete) && opts.Run == "" {
		return "", fmt.Errorf("--run (latest|next|<id>) is required when using --for=%s on %s", waitFor, kind)
	}
	if kind == KindDaemonJob && waitFor == WaitForAvailable {
		return "", fmt.Errorf("--for=available is only supported for DaemonCronJob and DaemonCronJobSet")
	}
	return waitFor, nil
}

// Wait blocks until the requested condition is satisfied, fails (under FailFast or terminal failure),
// or times out.
func Wait(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts WaitOptions, errOut io.Writer) error {
	waitFor, err := ResolveWaitFor(ref.Kind, opts)
	if err != nil {
		return err
	}

	waitCtx := ctx
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultWaitPollInterval
	}

	switch ref.Kind {
	case KindDaemonJob:
		return waitDaemonJob(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval, errOut)
	case KindDaemonCronJob:
		return waitDaemonCronJob(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval)
	case KindDaemonCronJobSet:
		return waitDaemonCronJobSet(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval)
	default:
		return fmt.Errorf("unsupported resource kind %q", ref.Kind)
	}
}

func waitDaemonJob(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration, errOut io.Writer) error {
	warnedSuspend := false
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonJob, Name: name}, namespace, CollectOptions{})
		if err != nil {
			return err
		}
		if !warnedSuspend && item.SpecSummary.Suspend != nil && *item.SpecSummary.Suspend {
			_, _ = fmt.Fprintf(errOut, "warning: DaemonJob %s/%s has spec.jobTemplate.spec.suspend=true; worker Jobs will not start until resumed\n", namespace, name)
			warnedSuspend = true
		}

		if waitFor == WaitForBroadcastComplete {
			if len(item.Runs) > 0 && item.Runs[0].BroadcastJob != nil {
				bj := item.Runs[0].BroadcastJob
				switch bj.Status {
				case jobStatusComplete:
					return nil
				case jobStatusFailed:
					return formatFailedRunError("broadcast Job failed", bj, item.TerminationLogs)
				}
			}
		} else if opts.FailFast && len(opts.Nodes) == 0 {
			if done, waitErr := evaluateConditionWait(item, daemonjobv1.TypeDaemonJobComplete, daemonjobv1.TypeDaemonJobDegraded, opts.FailFast); done {
				return waitErr
			}
		} else {
			if len(item.Runs) > 0 && item.Runs[0].BroadcastJob != nil {
				bj := item.Runs[0].BroadcastJob
				if bj.Status == jobStatusFailed {
					return formatFailedRunError("broadcast Job failed", bj, item.TerminationLogs)
				}
				if bj.Status == jobStatusComplete {
					if done, waitErr := evaluateWorkers(item.Runs[0].Workers, opts.Nodes, opts.FailFast, item.TerminationLogs); done {
						return waitErr
					}
				}
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonJob %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitDaemonCronJob(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration) error {
	existingBroadcastUIDs := map[types.UID]struct{}{}
	if opts.Run == runSelectorNext {
		item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJob, Name: name}, namespace, CollectOptions{})
		if err != nil {
			return err
		}
		for _, r := range item.Runs {
			if r.BroadcastJob != nil {
				existingBroadcastUIDs[r.BroadcastJob.UID] = struct{}{}
			}
		}
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJob, Name: name}, namespace, CollectOptions{})
		if err != nil {
			return err
		}

		if waitFor == WaitForAvailable {
			if done, waitErr := evaluateConditionWait(item, daemonjobv1.TypeDaemonCronJobAvailable, daemonjobv1.TypeDaemonCronJobDegraded, opts.FailFast); done {
				return waitErr
			}
		} else {
			run := selectTargetBroadcastRun(item.Runs, opts.Run, existingBroadcastUIDs)
			if run != nil && run.BroadcastJob != nil {
				bj := run.BroadcastJob
				if bj.Status == jobStatusFailed {
					return formatFailedRunError("broadcast Job failed", bj, item.TerminationLogs)
				}
				if bj.Status == jobStatusComplete {
					if waitFor == WaitForBroadcastComplete {
						return nil
					}
					if done, waitErr := evaluateWorkers(run.Workers, opts.Nodes, opts.FailFast, item.TerminationLogs); done {
						return waitErr
					}
				}
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonCronJob %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitDaemonCronJobSet(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration) error {
	existingJobUIDs := map[types.UID]struct{}{}
	targetNodes := map[string]struct{}{}
	for _, n := range opts.Nodes {
		targetNodes[n] = struct{}{}
	}
	if opts.Run == runSelectorNext {
		item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
		if err != nil {
			return err
		}
		for _, ncj := range item.NodeCronJobs {
			for _, j := range ncj.Jobs {
				existingJobUIDs[j.Job.UID] = struct{}{}
			}
		}
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		if waitFor == WaitForAvailable {
			item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
			if err != nil {
				return err
			}
			if done, waitErr := evaluateConditionWait(item, daemonjobv1.TypeDaemonCronJobSetAvailable, daemonjobv1.TypeDaemonCronJobSetDegraded, opts.FailFast); done {
				return waitErr
			}
		} else {
			done, waitErr := checkDaemonCronJobSetRun(ctx, c, name, namespace, opts, existingJobUIDs, targetNodes)
			if waitErr != nil && !done {
				return waitErr
			}
			if done {
				return waitErr
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonCronJobSet %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func checkDaemonCronJobSetRun(ctx context.Context, c client.Client, name, namespace string, opts WaitOptions, existingJobUIDs map[types.UID]struct{}, targetNodes map[string]struct{}) (bool, error) {
	item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
	if err != nil {
		return false, err
	}

	switch opts.Run {
	case runSelectorLatest:
		var workers []WorkerSummary
		for _, ncj := range item.NodeCronJobs {
			if len(targetNodes) > 0 {
				if _, ok := targetNodes[ncj.NodeName]; !ok {
					continue
				}
			}
			if len(ncj.Jobs) == 0 {
				return false, nil
			}
			workers = append(workers, ncj.Jobs[0])
		}
		return evaluateWorkers(workers, nil, opts.FailFast, item.TerminationLogs)

	case runSelectorNext:
		var workers []WorkerSummary
		matchedNodes := 0
		for _, ncj := range item.NodeCronJobs {
			if len(targetNodes) > 0 {
				if _, ok := targetNodes[ncj.NodeName]; !ok {
					continue
				}
			}
			matchedNodes++
			var newest *WorkerSummary
			for i := range ncj.Jobs {
				if _, existed := existingJobUIDs[ncj.Jobs[i].Job.UID]; !existed {
					newest = &ncj.Jobs[i]
					break
				}
			}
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

	default:
		// Manual run ID lookup via label.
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
			var parts []string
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
	var filtered []WorkerSummary
	if len(nodes) > 0 {
		nodeSet := map[string]struct{}{}
		for _, n := range nodes {
			nodeSet[n] = struct{}{}
		}
		for _, w := range workers {
			if _, ok := nodeSet[w.NodeName]; ok {
				filtered = append(filtered, w)
			}
		}
		if len(filtered) == 0 {
			return true, fmt.Errorf("no worker Jobs matched --node filter %v", nodes)
		}
	} else {
		filtered = workers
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
