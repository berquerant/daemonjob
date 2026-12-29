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
	"maps"
	"slices"
	"sort"

	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type summaryContext struct {
	podsByJob  map[string][]corev1.Pod
	nodeSet    map[string]struct{}
	nodeStatus AccessStatus
	warnings   *[]IntegrityWarning
	termLogs   *[]TerminationEntry
}

func splitJobsByRole(jobs []batchv1.Job, uids map[types.UID]string, warnings *[]IntegrityWarning) ([]batchv1.Job, []batchv1.Job) {
	var broadcastJobs, workerJobs []batchv1.Job
	for _, j := range jobs {
		uids[j.UID] = "Job/" + j.Name
		switch j.Labels[controller.DaemonJobLabelRole] {
		case controller.DaemonJobLabelRoleBroadcast:
			broadcastJobs = append(broadcastJobs, j)
		case controller.DaemonJobLabelRoleWorker:
			workerJobs = append(workerJobs, j)
		default:
			*warnings = append(*warnings, IntegrityWarning{
				Code:    "MissingRoleLabel",
				Object:  "Job/" + j.Name,
				Message: fmt.Sprintf("label %s is missing or unexpected (%q)", controller.DaemonJobLabelRole, j.Labels[controller.DaemonJobLabelRole]),
			})
			workerJobs = append(workerJobs, j)
		}
	}
	sortJobsNewestFirst(broadcastJobs)
	return broadcastJobs, workerJobs
}

func buildBroadcastRuns(
	broadcastJobs, workerJobs []batchv1.Job,
	podsByJob map[string][]corev1.Pod,
	nodeSet map[string]struct{},
	nodeStatus AccessStatus,
	warnings *[]IntegrityWarning,
	termLogs *[]TerminationEntry,
) []RunInspection {
	sc := summaryContext{podsByJob: podsByJob, nodeSet: nodeSet, nodeStatus: nodeStatus, warnings: warnings, termLogs: termLogs}
	if len(broadcastJobs) == 0 {
		if len(workerJobs) == 0 {
			return nil
		}
		workers := buildWorkerSummaries(workerJobs, sc)
		for _, w := range workers {
			*warnings = append(*warnings, IntegrityWarning{
				Code:    warningOrphanWorkerJob,
				Object:  "Job/" + w.Job.Name,
				Message: "worker Job has no matching broadcast Job",
			})
		}
		return []RunInspection{{ID: "orphans", Workers: workers, Counts: countWorkers(workers)}}
	}

	broadcastUIDs := make(map[types.UID]struct{}, len(broadcastJobs))
	workersByParent := map[types.UID][]batchv1.Job{}
	for _, bj := range broadcastJobs {
		broadcastUIDs[bj.UID] = struct{}{}
	}
	for _, wj := range workerJobs {
		parentUID, ok := findOwnerUID(&wj.ObjectMeta, "Job")
		if ok {
			if _, exists := broadcastUIDs[parentUID]; exists {
				workersByParent[parentUID] = append(workersByParent[parentUID], wj)
				continue
			}
		}
		*warnings = append(*warnings, IntegrityWarning{
			Code:    warningOrphanWorkerJob,
			Object:  "Job/" + wj.Name,
			Message: "worker Job does not reference any existing broadcast Job UID",
		})
	}

	runs := make([]RunInspection, 0, len(broadcastJobs))
	for _, bj := range broadcastJobs {
		bPods := summarizePods(podsByJob[string(bj.UID)], podsByJob[bj.Name], controller.DaemonJobLabelRoleBroadcast)
		for _, ps := range bPods {
			*termLogs = append(*termLogs, ps.TerminationLogs...)
		}
		bSummary := summarizeJob(&bj, controller.DaemonJobLabelRoleBroadcast)
		workers := buildWorkerSummaries(workersByParent[bj.UID], sc)
		runs = append(runs, RunInspection{
			ID:           bj.Name,
			Manual:       bSummary.Manual,
			ManualRunID:  bSummary.ManualRunID,
			CreationTime: bj.CreationTimestamp,
			BroadcastJob: &bSummary,
			BroadcastPod: bPods,
			Workers:      workers,
			Counts:       countWorkers(workers),
		})
	}
	return runs
}

func buildWorkerSummaries(jobs []batchv1.Job, sc summaryContext) []WorkerSummary {
	out := make([]WorkerSummary, 0, len(jobs))
	for i := range jobs {
		j := &jobs[i]
		jSummary := summarizeJob(j, controller.DaemonJobLabelRoleWorker)
		pods := summarizePods(sc.podsByJob[string(j.UID)], sc.podsByJob[j.Name], controller.DaemonJobLabelRoleWorker)
		podNode := appendPodTermLogs(pods, sc.termLogs)
		resolvedNode := ResolveNodeName(j.Spec.Template.Spec.Affinity, j.Labels, podNode)
		if resolvedNode != "" && jSummary.Metadata.LabelNodeValue != "" && resolvedNode != jSummary.Metadata.LabelNodeValue {
			jSummary.Metadata.LabelNodeTruncated = true
		}
		if jSummary.Metadata.LabelNodeValue == "" && resolvedNode == "" {
			*sc.warnings = append(*sc.warnings, IntegrityWarning{
				Code:    "MissingNodeLabel",
				Object:  "Job/" + j.Name,
				Message: fmt.Sprintf("label %s is missing", controller.DaemonJobLabelNode),
			})
		}
		warnMissingNode(sc.warnings, sc.nodeSet, sc.nodeStatus, "Job/"+j.Name, resolvedNode)

		abnormal, reasons := classifyWorkerAbnormality(&jSummary, pods)
		out = append(out, WorkerSummary{
			NodeName: resolvedNode, Job: jSummary, Pods: pods,
			Abnormal: abnormal, AbnormalReasons: reasons,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NodeName != out[j].NodeName {
			return out[i].NodeName < out[j].NodeName
		}
		return out[i].Job.Name < out[j].Job.Name
	})
	return out
}

func appendPodTermLogs(pods []PodSummary, termLogs *[]TerminationEntry) string {
	var podNode string
	for _, p := range pods {
		if podNode == "" && p.NodeName != "" {
			podNode = p.NodeName
		}
		*termLogs = append(*termLogs, p.TerminationLogs...)
	}
	return podNode
}

func warnMissingNode(warnings *[]IntegrityWarning, nodeSet map[string]struct{}, nodeStatus AccessStatus, objectName, resolvedNode string) {
	if nodeStatus != AccessOK || resolvedNode == "" {
		return
	}
	if _, ok := nodeSet[resolvedNode]; !ok {
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "NodeNotFound",
			Object:  objectName,
			Message: fmt.Sprintf("target node %q no longer exists in cluster", resolvedNode),
		})
	}
}

func classifyWorkerAbnormality(jSummary *JobSummary, pods []PodSummary) (bool, []string) {
	var reasons []string
	if jSummary.Status == jobStatusFailed {
		if jSummary.Reason != "" {
			reasons = append(reasons, jSummary.Reason)
		} else {
			reasons = append(reasons, jobStatusFailed)
		}
	}
	for _, p := range pods {
		if p.Abnormal {
			reasons = append(reasons, p.AbnormalReasons...)
		}
	}
	reasons = dedupeStrings(reasons)
	return len(reasons) > 0, reasons
}

// ResolveNodeName determines the canonical node name using the priority order:
// podNodeName -> NodeAffinity MatchFields (metadata.name In [node]) -> label fallback.
func ResolveNodeName(affinity *corev1.Affinity, objLabels map[string]string, podNodeName string) string {
	if podNodeName != "" {
		return podNodeName
	}
	if pinned := extractNodeAffinityPin(affinity); pinned != "" {
		return pinned
	}
	return objLabels[controller.DaemonJobLabelNode]
}

func extractNodeAffinityPin(affinity *corev1.Affinity) string {
	if affinity == nil || affinity.NodeAffinity == nil || affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return ""
	}
	for _, term := range affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms {
		for _, f := range term.MatchFields {
			if f.Key == metav1.ObjectNameField && f.Operator == corev1.NodeSelectorOpIn && len(f.Values) == 1 {
				return f.Values[0]
			}
		}
	}
	return ""
}

func extractObjectMeta(meta *metav1.ObjectMeta, affinity *corev1.Affinity, podNodeName string) ObjectRelationshipMeta {
	pin := extractNodeAffinityPin(affinity)
	labelNode := meta.Labels[controller.DaemonJobLabelNode]
	resolved := ResolveNodeName(affinity, meta.Labels, podNodeName)
	owners := make([]OwnerRefSummary, 0, len(meta.OwnerReferences))
	for _, o := range meta.OwnerReferences {
		owners = append(owners, OwnerRefSummary{
			APIVersion: o.APIVersion, Kind: o.Kind, Name: o.Name, UID: o.UID,
			Controller: o.Controller != nil && *o.Controller,
		})
	}
	return ObjectRelationshipMeta{
		Labels: maps.Clone(meta.Labels), Annotations: maps.Clone(meta.Annotations),
		Finalizers: slices.Clone(meta.Finalizers), OwnerReferences: owners,
		NodeAffinityPin: pin, LabelNodeValue: labelNode,
		LabelNodeTruncated: resolved != "" && labelNode != "" && resolved != labelNode,
		ControllerUID:      meta.Labels["batch.kubernetes.io/controller-uid"],
	}
}

func summarizeJob(j *batchv1.Job, fallbackRole string) JobSummary {
	role := j.Labels[controller.DaemonJobLabelRole]
	if role == "" {
		role = fallbackRole
	}
	st := controller.CheckJobStatus(j.Status.Conditions)
	statusText := jobStatusPending
	switch {
	case st.Type == controller.JobStatusComplete:
		statusText = jobStatusComplete
	case st.Type == controller.JobStatusFailed:
		statusText = jobStatusFailed
	case j.Spec.Suspend != nil && *j.Spec.Suspend:
		statusText = jobStatusSuspended
	case j.Status.Active > 0:
		statusText = jobStatusRunning
	}
	manualRunID := j.Labels[daemonjobctl.LabelManualRun]
	manual := manualRunID != "" || j.Annotations[daemonjobctl.AnnotationCronJobInstantiate] == daemonjobctl.InstantiateManual
	return JobSummary{
		Name: j.Name, Namespace: j.Namespace, UID: j.UID, Role: role,
		Status: statusText, Reason: st.Reason, Message: st.Message,
		Active: j.Status.Active, Succeeded: j.Status.Succeeded, Failed: j.Status.Failed,
		Suspended: j.Spec.Suspend != nil && *j.Spec.Suspend,
		Manual:    manual, ManualRunID: manualRunID,
		CreationTime: j.CreationTimestamp, StartTime: j.Status.StartTime, CompletionTime: j.Status.CompletionTime,
		Metadata: extractObjectMeta(&j.ObjectMeta, j.Spec.Template.Spec.Affinity, ""),
	}
}

func summarizeCronJob(cj *batchv1.CronJob) CronJobNode {
	return CronJobNode{
		Name: cj.Name, Namespace: cj.Namespace, UID: cj.UID,
		Schedule: cj.Spec.Schedule, TimeZone: ptrString(cj.Spec.TimeZone),
		Suspend: cj.Spec.Suspend != nil && *cj.Spec.Suspend, ActiveJobs: len(cj.Status.Active),
		LastScheduleTime: cj.Status.LastScheduleTime, LastSuccessTime: cj.Status.LastSuccessfulTime,
		CreationTime: cj.CreationTimestamp,
		Metadata:     extractObjectMeta(&cj.ObjectMeta, cj.Spec.JobTemplate.Spec.Template.Spec.Affinity, ""),
	}
}
