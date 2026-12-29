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
	"time"

	"github.com/berquerant/daemonjob/internal/controller"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func waitForLogTargets(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts LogOptions, pollInterval time.Duration) ([]logTarget, error) {
	deadline := time.Now().Add(opts.PodRunningTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, err := Inspect(ctx, c, ref, namespace, CollectOptions{})
		if err != nil {
			return nil, err
		}
		if failErr := checkLogWaitAbort(item, opts); failErr != nil {
			return nil, failErr
		}
		targets, err := resolveLogTargets(ctx, c, item, opts)
		if err != nil {
			return nil, err
		}
		for _, t := range targets {
			if t.ready {
				return targets, nil
			}
		}

		if time.Now().After(deadline) {
			if len(targets) == 0 {
				return nil, fmt.Errorf("timed out after %s waiting for matching pods to appear for %s/%s", opts.PodRunningTimeout, ref.Kind, ref.Name)
			}
			return nil, fmt.Errorf("timed out after %s waiting for matching pods to start running for %s/%s", opts.PodRunningTimeout, ref.Kind, ref.Name)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func checkLogWaitAbort(item *ResourceInspection, opts LogOptions) error {
	if opts.Role == controller.DaemonJobLabelRoleBroadcast {
		return nil
	}
	if item.Kind == KindDaemonJob && item.StatusSummary.State == "Degraded" {
		if len(item.Runs) > 0 && item.Runs[0].BroadcastJob != nil && item.Runs[0].BroadcastJob.Status == jobStatusFailed {
			return formatFailedRunError("broadcast Job failed before worker pods started", item.Runs[0].BroadcastJob, item.TerminationLogs)
		}
	}
	runSel := opts.Run
	if runSel == "" {
		runSel = runSelectorLatest
	}
	runs := selectRuns(item.Runs, runSel)
	if len(runs) > 0 && runs[0].BroadcastJob != nil && runs[0].BroadcastJob.Status == jobStatusFailed {
		return formatFailedRunError("broadcast Job failed before worker pods started", runs[0].BroadcastJob, item.TerminationLogs)
	}
	return nil
}

func formatFailedRunError(prefix string, bj *JobSummary, termLogs []TerminationEntry) error {
	msg := fmt.Sprintf("%s: Job/%s (%s: %s)", prefix, bj.Name, bj.Reason, bj.Message)
	if len(termLogs) > 0 {
		parts := make([]string, 0, len(termLogs))
		for _, tl := range termLogs {
			parts = append(parts, fmt.Sprintf("[%s/%s] %s exit=%d message=%q", displayNode(tl.NodeName), tl.PodName, tl.ContainerName, tl.ExitCode, tl.Message))
		}
		msg += "\n" + strings.Join(parts, "\n")
	}
	return errors.New(msg)
}

type podRef struct {
	namespace string
	name      string
	nodeName  string
	role      string
}

func resolveLogTargets(ctx context.Context, c client.Client, item *ResourceInspection, opts LogOptions) ([]logTarget, error) {
	nodeFilter := map[string]struct{}{}
	for _, n := range opts.Nodes {
		nodeFilter[n] = struct{}{}
	}
	matchNode := func(n string) bool {
		if len(nodeFilter) == 0 {
			return true
		}
		_, ok := nodeFilter[n]
		return ok
	}
	runSelector := opts.Run
	if opts.AllRuns {
		runSelector = runSelectorAll
	} else if runSelector == "" {
		runSelector = runSelectorLatest
	}

	var podRefs []podRef
	seen := map[string]struct{}{}
	addPod := func(ns, name, node, role string) {
		key := ns + "/" + name
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		podRefs = append(podRefs, podRef{namespace: ns, name: name, nodeName: node, role: role})
	}

	if item.Kind == KindDaemonCronJobSet {
		if opts.Role == controller.DaemonJobLabelRoleWorker || opts.Role == runSelectorAll {
			collectCronJobSetPodRefs(item, opts, runSelector, matchNode, addPod)
		}
	} else {
		collectBroadcastPodRefs(item, opts.Role, runSelector, matchNode, addPod)
	}

	return expandPodLogTargets(ctx, c, podRefs, opts)
}

func expandPodLogTargets(ctx context.Context, c client.Client, podRefs []podRef, opts LogOptions) ([]logTarget, error) {
	targets := make([]logTarget, 0, len(podRefs))
	for _, pr := range podRefs {
		pod := &corev1.Pod{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: pr.namespace, Name: pr.name}, pod); err != nil {
			return nil, fmt.Errorf("get pod %s/%s: %w", pr.namespace, pr.name, err)
		}
		ready := isPodLogReadable(pod)
		containers := resolveContainers(pod, opts.Container, opts.AllContainers)
		if len(containers) == 0 {
			targets = append(targets, logTarget{
				namespace: pr.namespace, podName: pr.name, nodeName: pr.nodeName,
				role: pr.role, phase: pod.Status.Phase, ready: ready,
			})
			continue
		}
		for _, cn := range containers {
			targets = append(targets, logTarget{
				namespace: pr.namespace, podName: pr.name, nodeName: pr.nodeName,
				role: pr.role, container: cn, phase: pod.Status.Phase, ready: ready,
			})
		}
	}
	return targets, nil
}

func collectCronJobSetPodRefs(item *ResourceInspection, opts LogOptions, runSelector string, matchNode func(string) bool, addPod func(string, string, string, string)) {
	if opts.Run != "" && opts.Run != runSelectorLatest {
		for _, run := range selectRuns(item.Runs, opts.Run) {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
		return
	}
	for _, ncj := range item.NodeCronJobs {
		if !matchNode(ncj.NodeName) {
			continue
		}
		for _, jw := range selectNodeCronJobs(ncj.Jobs, runSelector) {
			for _, p := range jw.Pods {
				addPod(p.Namespace, p.Name, ncj.NodeName, controller.DaemonJobLabelRoleWorker)
			}
		}
	}
	if opts.AllRuns {
		for _, run := range item.Runs {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
	}
}

func collectBroadcastPodRefs(item *ResourceInspection, role, runSelector string, matchNode func(string) bool, addPod func(string, string, string, string)) {
	wantWorker := role == controller.DaemonJobLabelRoleWorker || role == runSelectorAll
	wantBroadcast := role == controller.DaemonJobLabelRoleBroadcast || role == runSelectorAll
	for _, run := range selectRuns(item.Runs, runSelector) {
		if wantBroadcast {
			for _, bp := range run.BroadcastPod {
				addPod(bp.Namespace, bp.Name, bp.NodeName, controller.DaemonJobLabelRoleBroadcast)
			}
		}
		if wantWorker {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
	}
}

func appendWorkerPodRefs(workers []WorkerSummary, matchNode func(string) bool, addPod func(string, string, string, string)) {
	for _, w := range workers {
		if !matchNode(w.NodeName) {
			continue
		}
		for _, p := range w.Pods {
			addPod(p.Namespace, p.Name, w.NodeName, controller.DaemonJobLabelRoleWorker)
		}
	}
}

func isPodLogReadable(pod *corev1.Pod) bool {
	if pod.Status.Phase == corev1.PodRunning || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
		return true
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Running != nil || cs.State.Terminated != nil {
			return true
		}
	}
	for _, cs := range pod.Status.InitContainerStatuses {
		if cs.State.Running != nil || cs.State.Terminated != nil {
			return true
		}
	}
	return false
}

func resolveContainers(pod *corev1.Pod, explicit string, all bool) []string {
	if explicit != "" {
		return []string{explicit}
	}
	if all {
		out := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers))
		for _, c := range pod.Spec.InitContainers {
			out = append(out, c.Name)
		}
		for _, c := range pod.Spec.Containers {
			out = append(out, c.Name)
		}
		return out
	}
	out := make([]string, 0, len(pod.Spec.Containers))
	for _, c := range pod.Spec.Containers {
		out = append(out, c.Name)
	}
	return out
}

func hasMultipleContainers(targets []logTarget) bool {
	byPod := map[string]int{}
	for _, t := range targets {
		key := t.namespace + "/" + t.podName
		byPod[key]++
		if byPod[key] > 1 {
			return true
		}
	}
	return false
}
