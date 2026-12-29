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
	"fmt"
	"slices"
	"sort"

	"github.com/berquerant/daemonjob/internal/controller"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

func summarizePods(byUID, byName []corev1.Pod, fallbackRole string) []PodSummary {
	merged := mergeUniquePods(byUID, byName)
	out := make([]PodSummary, 0, len(merged))
	for i := range merged {
		out = append(out, summarizeSinglePod(&merged[i], fallbackRole))
	}
	return out
}

func mergeUniquePods(byUID, byName []corev1.Pod) []corev1.Pod {
	seen := map[types.UID]struct{}{}
	merged := make([]corev1.Pod, 0, len(byUID)+len(byName))
	for _, list := range [][]corev1.Pod{byUID, byName} {
		for _, p := range list {
			if _, ok := seen[p.UID]; ok {
				continue
			}
			seen[p.UID] = struct{}{}
			merged = append(merged, p)
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	return merged
}

func summarizeSinglePod(p *corev1.Pod, fallbackRole string) PodSummary {
	role := p.Labels[controller.DaemonJobLabelRole]
	if role == "" {
		role = fallbackRole
	}
	readyCount, appRestarts, appReasons := inspectContainerStatuses(p.Status.ContainerStatuses, "Exit")
	_, initRestarts, initReasons := inspectContainerStatuses(p.Status.InitContainerStatuses, "InitExit")
	abnormalReasons := slices.Concat(appReasons, initReasons, podPhaseReasons(&p.Status))
	abnormalReasons = dedupeStrings(abnormalReasons)

	rawTermLogs := controller.CollectTerminationLogs(&p.Status)
	termEntries := make([]TerminationEntry, 0, len(rawTermLogs))
	for _, tl := range rawTermLogs {
		termEntries = append(termEntries, TerminationEntry{
			PodName: p.Name, NodeName: p.Spec.NodeName, Role: role,
			ContainerKind: tl.Kind, ContainerName: tl.Container, ExitCode: tl.ExitCode, Message: tl.Message,
		})
	}
	reason := p.Status.Reason
	if reason == "" && len(abnormalReasons) > 0 {
		reason = abnormalReasons[0]
	}
	return PodSummary{
		Name: p.Name, Namespace: p.Namespace, UID: p.UID, NodeName: p.Spec.NodeName, Role: role,
		Phase: p.Status.Phase, Reason: reason,
		Ready:    fmt.Sprintf("%d/%d", readyCount, len(p.Spec.Containers)),
		Restarts: appRestarts + initRestarts, CreationTime: p.CreationTimestamp,
		Abnormal: len(abnormalReasons) > 0, AbnormalReasons: abnormalReasons,
		TerminationLogs: termEntries,
		Metadata:        extractObjectMeta(&p.ObjectMeta, p.Spec.Affinity, p.Spec.NodeName),
	}
}

func inspectContainerStatuses(statuses []corev1.ContainerStatus, exitPrefix string) (int, int32, []string) {
	var ready int
	var restarts int32
	var reasons []string
	for _, cs := range statuses {
		if cs.Ready {
			ready++
		}
		restarts += cs.RestartCount
		if cs.State.Waiting != nil && isAbnormalWaitingReason(cs.State.Waiting.Reason) {
			reasons = append(reasons, cs.State.Waiting.Reason)
		}
		if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
			reasons = append(reasons, fmt.Sprintf("%s(%d)", exitPrefix, cs.State.Terminated.ExitCode))
		}
	}
	return ready, restarts, reasons
}

func podPhaseReasons(status *corev1.PodStatus) []string {
	var reasons []string
	if status.Phase == corev1.PodFailed {
		if status.Reason != "" {
			reasons = append(reasons, status.Reason)
		} else {
			reasons = append(reasons, string(corev1.PodFailed))
		}
	}
	for _, c := range status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason != "" {
			reasons = append(reasons, c.Reason)
		}
	}
	return reasons
}

func isAbnormalWaitingReason(reason string) bool {
	switch reason {
	case "ImagePullBackOff", "ErrImagePull", "CrashLoopBackOff",
		"CreateContainerConfigError", "CreateContainerError",
		"InvalidImageName", "RunContainerError":
		return true
	default:
		return false
	}
}

func groupPodsByJob(pods []corev1.Pod) map[string][]corev1.Pod {
	out := map[string][]corev1.Pod{}
	for _, p := range pods {
		if ownerUID, ok := findOwnerUID(&p.ObjectMeta, "Job"); ok {
			out[string(ownerUID)] = append(out[string(ownerUID)], p)
		}
		if jn := p.Labels["batch.kubernetes.io/job-name"]; jn != "" {
			out[jn] = append(out[jn], p)
		}
	}
	return out
}

func countWorkers(workers []WorkerSummary) WorkerCounts {
	var c WorkerCounts
	c.Total = len(workers)
	for _, w := range workers {
		switch w.Job.Status {
		case jobStatusComplete:
			c.Succeeded++
		case jobStatusRunning:
			c.Running++
		case jobStatusFailed:
			c.Failed++
		case jobStatusSuspended:
			c.Suspended++
		default:
			c.Pending++
		}
	}
	return c
}
