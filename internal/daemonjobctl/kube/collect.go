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
	"fmt"
	"maps"
	"slices"
	"sort"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	jobStatusComplete  = "Complete"
	jobStatusRunning   = "Running"
	jobStatusPending   = "Pending"
	jobStatusFailed    = "Failed"
	jobStatusSuspended = "Suspended"
)

// CollectOptions controls optional auxiliary queries during inspection.
type CollectOptions struct {
	IncludeEvents bool
	IncludeNodes  bool
}

// Inspect gathers the full resource relationship graph for a single named CR.
func Inspect(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts CollectOptions) (*ResourceInspection, error) {
	if ref.Name == "" {
		return nil, fmt.Errorf("resource name is required for %s", ref.Kind)
	}
	key := client.ObjectKey{Namespace: namespace, Name: ref.Name}

	var (
		res *ResourceInspection
		err error
	)
	switch ref.Kind {
	case KindDaemonJob:
		dj := &daemonjobv1.DaemonJob{}
		if err = c.Get(ctx, key, dj); err != nil {
			return nil, fmt.Errorf("get DaemonJob %s/%s: %w", namespace, ref.Name, err)
		}
		res, err = inspectDaemonJob(ctx, c, dj, opts)
	case KindDaemonCronJob:
		dcj := &daemonjobv1.DaemonCronJob{}
		if err = c.Get(ctx, key, dcj); err != nil {
			return nil, fmt.Errorf("get DaemonCronJob %s/%s: %w", namespace, ref.Name, err)
		}
		res, err = inspectDaemonCronJob(ctx, c, dcj, opts)
	case KindDaemonCronJobSet:
		dcjs := &daemonjobv1.DaemonCronJobSet{}
		if err = c.Get(ctx, key, dcjs); err != nil {
			return nil, fmt.Errorf("get DaemonCronJobSet %s/%s: %w", namespace, ref.Name, err)
		}
		res, err = inspectDaemonCronJobSet(ctx, c, dcjs, opts)
	default:
		return nil, fmt.Errorf("unsupported resource kind %q", ref.Kind)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// InspectList gathers inspections for all CRs of the given kind matching namespace and label selector.
func InspectList(ctx context.Context, c client.Client, kind ResourceKind, namespace string, allNamespaces bool, labelSelector string, opts CollectOptions) ([]*ResourceInspection, error) {
	listOpts := []client.ListOption{}
	if !allNamespaces {
		listOpts = append(listOpts, client.InNamespace(namespace))
	}
	if labelSelector != "" {
		sel, err := labels.Parse(labelSelector)
		if err != nil {
			return nil, fmt.Errorf("parse label selector %q: %w", labelSelector, err)
		}
		listOpts = append(listOpts, client.MatchingLabelsSelector{Selector: sel})
	}

	switch kind {
	case KindDaemonJob:
		list := &daemonjobv1.DaemonJobList{}
		if err := c.List(ctx, list, listOpts...); err != nil {
			return nil, fmt.Errorf("list DaemonJobs: %w", err)
		}
		sort.Slice(list.Items, func(i, j int) bool {
			if list.Items[i].Namespace != list.Items[j].Namespace {
				return list.Items[i].Namespace < list.Items[j].Namespace
			}
			return list.Items[i].Name < list.Items[j].Name
		})
		out := make([]*ResourceInspection, 0, len(list.Items))
		for i := range list.Items {
			item, err := inspectDaemonJob(ctx, c, &list.Items[i], opts)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil

	case KindDaemonCronJob:
		list := &daemonjobv1.DaemonCronJobList{}
		if err := c.List(ctx, list, listOpts...); err != nil {
			return nil, fmt.Errorf("list DaemonCronJobs: %w", err)
		}
		sort.Slice(list.Items, func(i, j int) bool {
			if list.Items[i].Namespace != list.Items[j].Namespace {
				return list.Items[i].Namespace < list.Items[j].Namespace
			}
			return list.Items[i].Name < list.Items[j].Name
		})
		out := make([]*ResourceInspection, 0, len(list.Items))
		for i := range list.Items {
			item, err := inspectDaemonCronJob(ctx, c, &list.Items[i], opts)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil

	case KindDaemonCronJobSet:
		list := &daemonjobv1.DaemonCronJobSetList{}
		if err := c.List(ctx, list, listOpts...); err != nil {
			return nil, fmt.Errorf("list DaemonCronJobSets: %w", err)
		}
		sort.Slice(list.Items, func(i, j int) bool {
			if list.Items[i].Namespace != list.Items[j].Namespace {
				return list.Items[i].Namespace < list.Items[j].Namespace
			}
			return list.Items[i].Name < list.Items[j].Name
		})
		out := make([]*ResourceInspection, 0, len(list.Items))
		for i := range list.Items {
			item, err := inspectDaemonCronJobSet(ctx, c, &list.Items[i], opts)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported resource kind %q", kind)
	}
}

func inspectDaemonJob(ctx context.Context, c client.Client, dj *daemonjobv1.DaemonJob, opts CollectOptions) (*ResourceInspection, error) {
	containers, images := extractContainersAndImages(dj.Spec.JobTemplate.Spec.Template.Spec)
	res := &ResourceInspection{
		Kind:         KindDaemonJob,
		Namespace:    dj.Namespace,
		Name:         dj.Name,
		UID:          dj.UID,
		Generation:   dj.Generation,
		CreationTime: dj.CreationTimestamp,
		Metadata:     extractObjectMeta(&dj.ObjectMeta, nil, ""),
		SpecSummary: SpecSummary{
			NodeSelector: maps.Clone(dj.Spec.NodeSelector),
			Suspend:      dj.Spec.JobTemplate.Spec.Suspend,
			Containers:   containers,
			Images:       images,
		},
		StatusSummary: StatusSummary{
			State:      dj.Status.State,
			Conditions: convertConditions(dj.Status.Conditions),
		},
	}

	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonJobName: dj.Name,
	})
	nsOpts := &client.ListOptions{Namespace: dj.Namespace, LabelSelector: sel}

	rbac, uids, err := collectRBAC(ctx, c, dj.Namespace, dj.Name, controller.DaemonJobLabelDaemonJobName, nsOpts)
	if err != nil {
		return nil, err
	}
	res.RBAC = rbac
	uids[dj.UID] = "DaemonJob/" + dj.Name

	if rbac.ServiceAccount == nil {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingServiceAccount",
			Object:  "DaemonJob/" + dj.Name,
			Message: "broadcast ServiceAccount not found",
		})
	}
	if rbac.RoleBinding == nil {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingRoleBinding",
			Object:  "DaemonJob/" + dj.Name,
			Message: "broadcast RoleBinding not found",
		})
	}
	if rbac.ClusterRoleBindingAccess == AccessNotFound {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingClusterRoleBinding",
			Object:  "DaemonJob/" + dj.Name,
			Message: "broadcast ClusterRoleBinding not found",
		})
	}

	jobList := &batchv1.JobList{}
	if err := c.List(ctx, jobList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Jobs for DaemonJob %s/%s: %w", dj.Namespace, dj.Name, err)
	}
	podList := &corev1.PodList{}
	if err := c.List(ctx, podList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Pods for DaemonJob %s/%s: %w", dj.Namespace, dj.Name, err)
	}

	podsByJob := groupPodsByJob(podList.Items)
	nodeSet, nodeStatus := listExistingNodes(ctx, c, opts.IncludeNodes)
	res.NodesStatus = nodeStatus

	var broadcastJobs, workerJobs []batchv1.Job
	for _, j := range jobList.Items {
		uids[j.UID] = "Job/" + j.Name
		switch j.Labels[controller.DaemonJobLabelRole] {
		case controller.DaemonJobLabelRoleBroadcast:
			broadcastJobs = append(broadcastJobs, j)
		case controller.DaemonJobLabelRoleWorker:
			workerJobs = append(workerJobs, j)
		default:
			res.Warnings = append(res.Warnings, IntegrityWarning{
				Code:    "MissingRoleLabel",
				Object:  "Job/" + j.Name,
				Message: fmt.Sprintf("label %s is missing or unexpected (%q)", controller.DaemonJobLabelRole, j.Labels[controller.DaemonJobLabelRole]),
			})
			workerJobs = append(workerJobs, j)
		}
	}
	sortJobsNewestFirst(broadcastJobs)

	// Record pod UIDs and collect termination logs across all pods.
	podNodeByUID := map[types.UID]string{}
	for _, p := range podList.Items {
		uids[p.UID] = "Pod/" + p.Name
		podNodeByUID[p.UID] = p.Spec.NodeName
	}

	if len(broadcastJobs) > 0 {
		for _, bj := range broadcastJobs {
			bPods := summarizePods(podsByJob[string(bj.UID)], podsByJob[bj.Name], controller.DaemonJobLabelRoleBroadcast)
			bSummary := summarizeJob(&bj, controller.DaemonJobLabelRoleBroadcast)
			run := RunInspection{
				ID:           bj.Name,
				Manual:       bSummary.Manual,
				ManualRunID:  bSummary.ManualRunID,
				CreationTime: bj.CreationTimestamp,
				BroadcastJob: &bSummary,
				BroadcastPod: bPods,
			}
			for _, ps := range bPods {
				res.TerminationLogs = append(res.TerminationLogs, ps.TerminationLogs...)
			}
			var matchedWorkers []batchv1.Job
			for _, wj := range workerJobs {
				if ownedByUID(&wj.ObjectMeta, "Job", bj.UID) {
					matchedWorkers = append(matchedWorkers, wj)
				}
			}
			workers := buildWorkerSummaries(matchedWorkers, podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
			run.Workers = workers
			run.Counts = countWorkers(workers)
			res.Runs = append(res.Runs, run)
		}
		checkOrphanWorkers(broadcastJobs, workerJobs, &res.Warnings)
	} else if len(workerJobs) > 0 {
		workers := buildWorkerSummaries(workerJobs, podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
		res.Runs = append(res.Runs, RunInspection{
			ID:      "orphans",
			Workers: workers,
			Counts:  countWorkers(workers),
		})
		for _, w := range workers {
			res.Warnings = append(res.Warnings, IntegrityWarning{
				Code:    warningOrphanWorkerJob,
				Object:  "Job/" + w.Job.Name,
				Message: "worker Job has no matching broadcast Job",
			})
		}
	}

	if opts.IncludeEvents {
		events, status := collectEvents(ctx, c, dj.Namespace, uids, podNodeByUID)
		res.Events = events
		res.EventsStatus = status
	}
	return res, nil
}

func inspectDaemonCronJob(ctx context.Context, c client.Client, dcj *daemonjobv1.DaemonCronJob, opts CollectOptions) (*ResourceInspection, error) {
	containers, images := extractContainersAndImages(dcj.Spec.CronJobTemplate.Spec.JobTemplate.Spec.Template.Spec)
	availCond := findCondition(dcj.Status.Conditions, daemonjobv1.TypeDaemonCronJobAvailable)
	var avail *bool
	if availCond != nil {
		v := availCond.Status == metav1.ConditionTrue
		avail = &v
	}

	res := &ResourceInspection{
		Kind:         KindDaemonCronJob,
		Namespace:    dcj.Namespace,
		Name:         dcj.Name,
		UID:          dcj.UID,
		Generation:   dcj.Generation,
		CreationTime: dcj.CreationTimestamp,
		Metadata:     extractObjectMeta(&dcj.ObjectMeta, nil, ""),
		SpecSummary: SpecSummary{
			NodeSelector: maps.Clone(dcj.Spec.NodeSelector),
			Schedule:     dcj.Spec.CronJobTemplate.Spec.Schedule,
			TimeZone:     ptrString(dcj.Spec.CronJobTemplate.Spec.TimeZone),
			Suspend:      dcj.Spec.CronJobTemplate.Spec.Suspend,
			Containers:   containers,
			Images:       images,
		},
		StatusSummary: StatusSummary{
			Available:  avail,
			Conditions: convertConditions(dcj.Status.Conditions),
		},
	}

	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonCronJobName: dcj.Name,
	})
	nsOpts := &client.ListOptions{Namespace: dcj.Namespace, LabelSelector: sel}

	rbac, uids, err := collectRBAC(ctx, c, dcj.Namespace, dcj.Name, controller.DaemonJobLabelDaemonCronJobName, nsOpts)
	if err != nil {
		return nil, err
	}
	res.RBAC = rbac
	uids[dcj.UID] = "DaemonCronJob/" + dcj.Name

	if rbac.ServiceAccount == nil {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingServiceAccount",
			Object:  "DaemonCronJob/" + dcj.Name,
			Message: "broadcast ServiceAccount not found",
		})
	}
	if rbac.RoleBinding == nil {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingRoleBinding",
			Object:  "DaemonCronJob/" + dcj.Name,
			Message: "broadcast RoleBinding not found",
		})
	}
	if rbac.ClusterRoleBindingAccess == AccessNotFound {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingClusterRoleBinding",
			Object:  "DaemonCronJob/" + dcj.Name,
			Message: "broadcast ClusterRoleBinding not found",
		})
	}

	cjList := &batchv1.CronJobList{}
	if err := c.List(ctx, cjList, nsOpts); err != nil {
		return nil, fmt.Errorf("list CronJobs for DaemonCronJob %s/%s: %w", dcj.Namespace, dcj.Name, err)
	}
	if len(cjList.Items) > 0 {
		sort.Slice(cjList.Items, func(i, j int) bool {
			return cjList.Items[i].Name < cjList.Items[j].Name
		})
		bcj := summarizeCronJob(&cjList.Items[0])
		res.BroadcastCron = &bcj
		for _, cj := range cjList.Items {
			uids[cj.UID] = "CronJob/" + cj.Name
		}
	} else {
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "MissingBroadcastCronJob",
			Object:  "DaemonCronJob/" + dcj.Name,
			Message: "broadcast CronJob not found",
		})
	}

	jobList := &batchv1.JobList{}
	if err := c.List(ctx, jobList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Jobs for DaemonCronJob %s/%s: %w", dcj.Namespace, dcj.Name, err)
	}
	podList := &corev1.PodList{}
	if err := c.List(ctx, podList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Pods for DaemonCronJob %s/%s: %w", dcj.Namespace, dcj.Name, err)
	}

	podsByJob := groupPodsByJob(podList.Items)
	nodeSet, nodeStatus := listExistingNodes(ctx, c, opts.IncludeNodes)
	res.NodesStatus = nodeStatus

	podNodeByUID := map[types.UID]string{}
	for _, p := range podList.Items {
		uids[p.UID] = "Pod/" + p.Name
		podNodeByUID[p.UID] = p.Spec.NodeName
	}

	var broadcastJobs, workerJobs []batchv1.Job
	for _, j := range jobList.Items {
		uids[j.UID] = "Job/" + j.Name
		switch j.Labels[controller.DaemonJobLabelRole] {
		case controller.DaemonJobLabelRoleBroadcast:
			broadcastJobs = append(broadcastJobs, j)
		case controller.DaemonJobLabelRoleWorker:
			workerJobs = append(workerJobs, j)
		default:
			res.Warnings = append(res.Warnings, IntegrityWarning{
				Code:    "MissingRoleLabel",
				Object:  "Job/" + j.Name,
				Message: fmt.Sprintf("label %s is missing or unexpected (%q)", controller.DaemonJobLabelRole, j.Labels[controller.DaemonJobLabelRole]),
			})
			workerJobs = append(workerJobs, j)
		}
	}
	sortJobsNewestFirst(broadcastJobs)

	// Correlate worker Jobs strictly by OwnerReferences UID == broadcastJob.UID.
	workersByParent := map[types.UID][]batchv1.Job{}
	broadcastUIDs := map[types.UID]struct{}{}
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
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    warningOrphanWorkerJob,
			Object:  "Job/" + wj.Name,
			Message: "worker Job does not reference any existing broadcast Job UID",
		})
	}

	for _, bj := range broadcastJobs {
		bPods := summarizePods(podsByJob[string(bj.UID)], podsByJob[bj.Name], controller.DaemonJobLabelRoleBroadcast)
		bSummary := summarizeJob(&bj, controller.DaemonJobLabelRoleBroadcast)
		for _, ps := range bPods {
			res.TerminationLogs = append(res.TerminationLogs, ps.TerminationLogs...)
		}
		workers := buildWorkerSummaries(workersByParent[bj.UID], podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
		res.Runs = append(res.Runs, RunInspection{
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

	if opts.IncludeEvents {
		events, status := collectEvents(ctx, c, dcj.Namespace, uids, podNodeByUID)
		res.Events = events
		res.EventsStatus = status
	}
	return res, nil
}

func inspectDaemonCronJobSet(ctx context.Context, c client.Client, dcjs *daemonjobv1.DaemonCronJobSet, opts CollectOptions) (*ResourceInspection, error) {
	containers, images := extractContainersAndImages(dcjs.Spec.CronJobTemplate.Spec.JobTemplate.Spec.Template.Spec)
	availCond := findCondition(dcjs.Status.Conditions, daemonjobv1.TypeDaemonCronJobSetAvailable)
	var avail *bool
	if availCond != nil {
		v := availCond.Status == metav1.ConditionTrue
		avail = &v
	}
	desired := dcjs.Status.Desired
	current := dcjs.Status.Available

	res := &ResourceInspection{
		Kind:         KindDaemonCronJobSet,
		Namespace:    dcjs.Namespace,
		Name:         dcjs.Name,
		UID:          dcjs.UID,
		Generation:   dcjs.Generation,
		CreationTime: dcjs.CreationTimestamp,
		Metadata:     extractObjectMeta(&dcjs.ObjectMeta, nil, ""),
		SpecSummary: SpecSummary{
			NodeSelector: maps.Clone(dcjs.Spec.NodeSelector),
			Schedule:     dcjs.Spec.CronJobTemplate.Spec.Schedule,
			TimeZone:     ptrString(dcjs.Spec.CronJobTemplate.Spec.TimeZone),
			Suspend:      dcjs.Spec.CronJobTemplate.Spec.Suspend,
			Containers:   containers,
			Images:       images,
		},
		StatusSummary: StatusSummary{
			Available:  avail,
			Desired:    &desired,
			Current:    &current,
			Conditions: convertConditions(dcjs.Status.Conditions),
		},
	}

	sel := labels.SelectorFromSet(map[string]string{
		controller.DaemonJobLabelDaemonCronJobSetName: dcjs.Name,
	})
	nsOpts := &client.ListOptions{Namespace: dcjs.Namespace, LabelSelector: sel}

	cjList := &batchv1.CronJobList{}
	if err := c.List(ctx, cjList, nsOpts); err != nil {
		return nil, fmt.Errorf("list CronJobs for DaemonCronJobSet %s/%s: %w", dcjs.Namespace, dcjs.Name, err)
	}
	jobList := &batchv1.JobList{}
	if err := c.List(ctx, jobList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Jobs for DaemonCronJobSet %s/%s: %w", dcjs.Namespace, dcjs.Name, err)
	}
	podList := &corev1.PodList{}
	if err := c.List(ctx, podList, nsOpts); err != nil {
		return nil, fmt.Errorf("list Pods for DaemonCronJobSet %s/%s: %w", dcjs.Namespace, dcjs.Name, err)
	}

	podsByJob := groupPodsByJob(podList.Items)
	nodeSet, nodeStatus := listExistingNodes(ctx, c, opts.IncludeNodes)
	res.NodesStatus = nodeStatus

	uids := map[types.UID]string{
		dcjs.UID: "DaemonCronJobSet/" + dcjs.Name,
	}
	podNodeByUID := map[types.UID]string{}
	for _, p := range podList.Items {
		uids[p.UID] = "Pod/" + p.Name
		podNodeByUID[p.UID] = p.Spec.NodeName
	}

	cjByUID := map[types.UID]batchv1.CronJob{}
	for _, cj := range cjList.Items {
		uids[cj.UID] = "CronJob/" + cj.Name
		cjByUID[cj.UID] = cj
	}

	jobsByCJ := map[types.UID][]batchv1.Job{}
	manualJobsByRun := map[string][]batchv1.Job{}
	for _, j := range jobList.Items {
		uids[j.UID] = "Job/" + j.Name
		if runID := j.Labels[daemonjobctl.LabelManualRun]; runID != "" && len(j.OwnerReferences) == 0 {
			manualJobsByRun[runID] = append(manualJobsByRun[runID], j)
			continue
		}
		if ownerUID, ok := findOwnerUID(&j.ObjectMeta, "CronJob"); ok {
			if _, exists := cjByUID[ownerUID]; exists {
				jobsByCJ[ownerUID] = append(jobsByCJ[ownerUID], j)
				continue
			}
		}
		if runID := j.Labels[daemonjobctl.LabelManualRun]; runID != "" {
			manualJobsByRun[runID] = append(manualJobsByRun[runID], j)
			continue
		}
		res.Warnings = append(res.Warnings, IntegrityWarning{
			Code:    "OrphanJob",
			Object:  "Job/" + j.Name,
			Message: "Job has neither a matching CronJob ownerReference nor a manual-run label",
		})
	}

	// Build per-node CronJob summaries.
	for _, cj := range cjList.Items {
		cjNode := summarizeCronJob(&cj)
		cjJobs := jobsByCJ[cj.UID]
		sortJobsNewestFirst(cjJobs)

		workers := buildWorkerSummaries(cjJobs, podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
		resolvedNode := ResolveNodeName(cj.Spec.JobTemplate.Spec.Template.Spec.Affinity, cj.Labels, firstPodNode(workers))
		if resolvedNode != cjNode.Metadata.LabelNodeValue && cjNode.Metadata.LabelNodeValue != "" {
			cjNode.Metadata.LabelNodeTruncated = true
		}
		if nodeStatus == AccessOK && resolvedNode != "" {
			if _, ok := nodeSet[resolvedNode]; !ok {
				res.Warnings = append(res.Warnings, IntegrityWarning{
					Code:    "NodeNotFound",
					Object:  "CronJob/" + cj.Name,
					Message: fmt.Sprintf("target node %q no longer exists in cluster", resolvedNode),
				})
			}
		}

		abnormal := false
		var reasons []string
		if len(workers) > 0 && workers[0].Abnormal {
			abnormal = true
			reasons = append(reasons, workers[0].AbnormalReasons...)
		}
		res.NodeCronJobs = append(res.NodeCronJobs, NodeCronJobSummary{
			NodeName:        resolvedNode,
			CronJob:         cjNode,
			Jobs:            workers,
			Abnormal:        abnormal,
			AbnormalReasons: reasons,
		})
	}
	sort.Slice(res.NodeCronJobs, func(i, j int) bool {
		if res.NodeCronJobs[i].NodeName != res.NodeCronJobs[j].NodeName {
			return res.NodeCronJobs[i].NodeName < res.NodeCronJobs[j].NodeName
		}
		return res.NodeCronJobs[i].CronJob.Name < res.NodeCronJobs[j].CronJob.Name
	})

	// Build manual-run groups sorted newest first.
	for runID, mJobs := range manualJobsByRun {
		sortJobsNewestFirst(mJobs)
		workers := buildWorkerSummaries(mJobs, podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
		var newest metav1.Time
		if len(mJobs) > 0 {
			newest = mJobs[0].CreationTimestamp
		}
		res.Runs = append(res.Runs, RunInspection{
			ID:           runID,
			Manual:       true,
			ManualRunID:  runID,
			CreationTime: newest,
			Workers:      workers,
			Counts:       countWorkers(workers),
		})
	}
	sort.Slice(res.Runs, func(i, j int) bool {
		if !res.Runs[i].CreationTime.Equal(&res.Runs[j].CreationTime) {
			return res.Runs[j].CreationTime.Before(&res.Runs[i].CreationTime)
		}
		return res.Runs[i].ID < res.Runs[j].ID
	})

	if opts.IncludeEvents {
		events, status := collectEvents(ctx, c, dcjs.Namespace, uids, podNodeByUID)
		res.Events = events
		res.EventsStatus = status
	}
	return res, nil
}

func collectRBAC(ctx context.Context, c client.Client, namespace, name, nameLabelKey string, nsOpts *client.ListOptions) (*RBACWiring, map[types.UID]string, error) {
	wiring := &RBACWiring{ClusterRoleBindingAccess: AccessNotFound}
	uids := map[types.UID]string{}

	saList := &corev1.ServiceAccountList{}
	if err := c.List(ctx, saList, nsOpts); err != nil {
		return nil, nil, fmt.Errorf("list ServiceAccounts for %s/%s: %w", namespace, name, err)
	}
	if len(saList.Items) > 0 {
		sa := &saList.Items[0]
		wiring.ServiceAccount = &ResourceMetaNode{
			Kind:      "ServiceAccount",
			Namespace: sa.Namespace,
			Name:      sa.Name,
			UID:       sa.UID,
			Metadata:  extractObjectMeta(&sa.ObjectMeta, nil, ""),
		}
		uids[sa.UID] = "ServiceAccount/" + sa.Name
	}

	rbList := &rbacv1.RoleBindingList{}
	if err := c.List(ctx, rbList, nsOpts); err != nil {
		return nil, nil, fmt.Errorf("list RoleBindings for %s/%s: %w", namespace, name, err)
	}
	if len(rbList.Items) > 0 {
		rb := &rbList.Items[0]
		wiring.RoleBinding = &RBACBindingNode{
			Kind:      "RoleBinding",
			Namespace: rb.Namespace,
			Name:      rb.Name,
			UID:       rb.UID,
			Metadata:  extractObjectMeta(&rb.ObjectMeta, nil, ""),
			RoleRef:   rb.RoleRef,
			Subjects:  slices.Clone(rb.Subjects),
		}
		uids[rb.UID] = "RoleBinding/" + rb.Name
	}

	crbList := &rbacv1.ClusterRoleBindingList{}
	crbSel := labels.SelectorFromSet(map[string]string{
		nameLabelKey:                       name,
		controller.DaemonJobLabelRole:      controller.DaemonJobLabelRoleBroadcast,
		controller.DaemonJobLabelNamespace: namespace,
	})
	err := c.List(ctx, crbList, &client.ListOptions{LabelSelector: crbSel})
	switch {
	case apierrors.IsForbidden(err):
		wiring.ClusterRoleBindingAccess = AccessForbidden
	case err != nil:
		return nil, nil, fmt.Errorf("list ClusterRoleBindings for %s/%s: %w", namespace, name, err)
	case len(crbList.Items) > 0:
		crb := &crbList.Items[0]
		wiring.ClusterRoleBindingAccess = AccessOK
		wiring.ClusterRoleBinding = &RBACBindingNode{
			Kind:     "ClusterRoleBinding",
			Name:     crb.Name,
			UID:      crb.UID,
			Metadata: extractObjectMeta(&crb.ObjectMeta, nil, ""),
			RoleRef:  crb.RoleRef,
			Subjects: slices.Clone(crb.Subjects),
		}
		uids[crb.UID] = "ClusterRoleBinding/" + crb.Name
	default:
		wiring.ClusterRoleBindingAccess = AccessNotFound
	}

	return wiring, uids, nil
}

func listExistingNodes(ctx context.Context, c client.Client, include bool) (map[string]struct{}, AccessStatus) {
	if !include {
		return nil, AccessSkipped
	}
	nodeList := &corev1.NodeList{}
	err := c.List(ctx, nodeList)
	if apierrors.IsForbidden(err) {
		return nil, AccessForbidden
	}
	if err != nil {
		return nil, AccessSkipped
	}
	set := make(map[string]struct{}, len(nodeList.Items))
	for _, n := range nodeList.Items {
		set[n.Name] = struct{}{}
	}
	return set, AccessOK
}

func collectEvents(ctx context.Context, c client.Client, namespace string, uids map[types.UID]string, podNodeByUID map[types.UID]string) ([]EventEntry, AccessStatus) {
	evList := &corev1.EventList{}
	err := c.List(ctx, evList, &client.ListOptions{Namespace: namespace})
	if apierrors.IsForbidden(err) {
		return nil, AccessForbidden
	}
	if err != nil {
		return nil, AccessSkipped
	}

	var out []EventEntry
	for _, ev := range evList.Items {
		if _, ok := uids[ev.InvolvedObject.UID]; !ok {
			continue
		}
		ts := ev.LastTimestamp
		if ts.IsZero() {
			if !ev.EventTime.IsZero() {
				ts = metav1.NewTime(ev.EventTime.Time)
			} else {
				ts = ev.CreationTimestamp
			}
		}
		nodeName := podNodeByUID[ev.InvolvedObject.UID]
		if nodeName == "" {
			nodeName = ev.Source.Host
		}
		out = append(out, EventEntry{
			LastTimestamp: ts,
			Type:          ev.Type,
			Reason:        ev.Reason,
			ObjectKind:    ev.InvolvedObject.Kind,
			ObjectName:    ev.InvolvedObject.Name,
			NodeName:      nodeName,
			Count:         ev.Count,
			Message:       ev.Message,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastTimestamp.Equal(&out[j].LastTimestamp) {
			return out[i].LastTimestamp.Before(&out[j].LastTimestamp)
		}
		if out[i].ObjectName != out[j].ObjectName {
			return out[i].ObjectName < out[j].ObjectName
		}
		return out[i].Reason < out[j].Reason
	})
	return out, AccessOK
}

func buildWorkerSummaries(
	jobs []batchv1.Job,
	podsByJob map[string][]corev1.Pod,
	nodeSet map[string]struct{},
	nodeStatus AccessStatus,
	warnings *[]IntegrityWarning,
	termLogs *[]TerminationEntry,
) []WorkerSummary {
	out := make([]WorkerSummary, 0, len(jobs))
	for i := range jobs {
		j := &jobs[i]
		jSummary := summarizeJob(j, controller.DaemonJobLabelRoleWorker)
		pods := summarizePods(podsByJob[string(j.UID)], podsByJob[j.Name], controller.DaemonJobLabelRoleWorker)
		var podNode string
		for _, p := range pods {
			if podNode == "" && p.NodeName != "" {
				podNode = p.NodeName
			}
			*termLogs = append(*termLogs, p.TerminationLogs...)
		}
		resolvedNode := ResolveNodeName(j.Spec.Template.Spec.Affinity, j.Labels, podNode)
		if resolvedNode != "" && jSummary.Metadata.LabelNodeValue != "" && resolvedNode != jSummary.Metadata.LabelNodeValue {
			jSummary.Metadata.LabelNodeTruncated = true
		}

		if jSummary.Metadata.LabelNodeValue == "" && resolvedNode == "" {
			*warnings = append(*warnings, IntegrityWarning{
				Code:    "MissingNodeLabel",
				Object:  "Job/" + j.Name,
				Message: fmt.Sprintf("label %s is missing", controller.DaemonJobLabelNode),
			})
		}
		if nodeStatus == AccessOK && resolvedNode != "" {
			if _, ok := nodeSet[resolvedNode]; !ok {
				*warnings = append(*warnings, IntegrityWarning{
					Code:    "NodeNotFound",
					Object:  "Job/" + j.Name,
					Message: fmt.Sprintf("target node %q no longer exists in cluster", resolvedNode),
				})
			}
		}

		abnormal := false
		var reasons []string
		if jSummary.Status == jobStatusFailed {
			abnormal = true
			if jSummary.Reason != "" {
				reasons = append(reasons, jSummary.Reason)
			} else {
				reasons = append(reasons, jobStatusFailed)
			}
		}
		for _, p := range pods {
			if p.Abnormal {
				abnormal = true
				reasons = append(reasons, p.AbnormalReasons...)
			}
		}
		reasons = dedupeStrings(reasons)

		out = append(out, WorkerSummary{
			NodeName:        resolvedNode,
			Job:             jSummary,
			Pods:            pods,
			Abnormal:        abnormal,
			AbnormalReasons: reasons,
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

func checkOrphanWorkers(broadcastJobs, workerJobs []batchv1.Job, warnings *[]IntegrityWarning) {
	bUIDs := make(map[types.UID]struct{}, len(broadcastJobs))
	for _, bj := range broadcastJobs {
		bUIDs[bj.UID] = struct{}{}
	}
	for _, wj := range workerJobs {
		ownerUID, ok := findOwnerUID(&wj.ObjectMeta, "Job")
		if ok {
			if _, exists := bUIDs[ownerUID]; exists {
				continue
			}
		}
		*warnings = append(*warnings, IntegrityWarning{
			Code:    warningOrphanWorkerJob,
			Object:  "Job/" + wj.Name,
			Message: "worker Job does not reference any existing broadcast Job UID",
		})
	}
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
			APIVersion: o.APIVersion,
			Kind:       o.Kind,
			Name:       o.Name,
			UID:        o.UID,
			Controller: o.Controller != nil && *o.Controller,
		})
	}
	return ObjectRelationshipMeta{
		Labels:             maps.Clone(meta.Labels),
		Annotations:        maps.Clone(meta.Annotations),
		Finalizers:         slices.Clone(meta.Finalizers),
		OwnerReferences:    owners,
		NodeAffinityPin:    pin,
		LabelNodeValue:     labelNode,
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
		Name:           j.Name,
		Namespace:      j.Namespace,
		UID:            j.UID,
		Role:           role,
		Status:         statusText,
		Reason:         st.Reason,
		Message:        st.Message,
		Active:         j.Status.Active,
		Succeeded:      j.Status.Succeeded,
		Failed:         j.Status.Failed,
		Suspended:      j.Spec.Suspend != nil && *j.Spec.Suspend,
		Manual:         manual,
		ManualRunID:    manualRunID,
		CreationTime:   j.CreationTimestamp,
		StartTime:      j.Status.StartTime,
		CompletionTime: j.Status.CompletionTime,
		Metadata:       extractObjectMeta(&j.ObjectMeta, j.Spec.Template.Spec.Affinity, ""),
	}
}

func summarizeCronJob(cj *batchv1.CronJob) CronJobNode {
	return CronJobNode{
		Name:             cj.Name,
		Namespace:        cj.Namespace,
		UID:              cj.UID,
		Schedule:         cj.Spec.Schedule,
		TimeZone:         ptrString(cj.Spec.TimeZone),
		Suspend:          cj.Spec.Suspend != nil && *cj.Spec.Suspend,
		ActiveJobs:       len(cj.Status.Active),
		LastScheduleTime: cj.Status.LastScheduleTime,
		LastSuccessTime:  cj.Status.LastSuccessfulTime,
		CreationTime:     cj.CreationTimestamp,
		Metadata:         extractObjectMeta(&cj.ObjectMeta, cj.Spec.JobTemplate.Spec.Template.Spec.Affinity, ""),
	}
}

func summarizePods(byUID, byName []corev1.Pod, fallbackRole string) []PodSummary {
	seen := map[types.UID]struct{}{}
	merged := make([]corev1.Pod, 0, len(byUID)+len(byName))
	for _, p := range byUID {
		if _, ok := seen[p.UID]; ok {
			continue
		}
		seen[p.UID] = struct{}{}
		merged = append(merged, p)
	}
	for _, p := range byName {
		if _, ok := seen[p.UID]; ok {
			continue
		}
		seen[p.UID] = struct{}{}
		merged = append(merged, p)
	}

	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Name < merged[j].Name
	})

	out := make([]PodSummary, 0, len(merged))
	for i := range merged {
		p := &merged[i]
		role := p.Labels[controller.DaemonJobLabelRole]
		if role == "" {
			role = fallbackRole
		}

		readyCount := 0
		var restarts int32
		var abnormalReasons []string
		for _, cs := range p.Status.ContainerStatuses {
			if cs.Ready {
				readyCount++
			}
			restarts += cs.RestartCount
			if cs.State.Waiting != nil && isAbnormalWaitingReason(cs.State.Waiting.Reason) {
				abnormalReasons = append(abnormalReasons, cs.State.Waiting.Reason)
			}
			if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
				abnormalReasons = append(abnormalReasons, fmt.Sprintf("Exit(%d)", cs.State.Terminated.ExitCode))
			}
		}
		for _, cs := range p.Status.InitContainerStatuses {
			restarts += cs.RestartCount
			if cs.State.Waiting != nil && isAbnormalWaitingReason(cs.State.Waiting.Reason) {
				abnormalReasons = append(abnormalReasons, cs.State.Waiting.Reason)
			}
			if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
				abnormalReasons = append(abnormalReasons, fmt.Sprintf("InitExit(%d)", cs.State.Terminated.ExitCode))
			}
		}
		if p.Status.Phase == corev1.PodFailed {
			if p.Status.Reason != "" {
				abnormalReasons = append(abnormalReasons, p.Status.Reason)
			} else {
				abnormalReasons = append(abnormalReasons, string(corev1.PodFailed))
			}
		}
		for _, c := range p.Status.Conditions {
			if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason != "" {
				abnormalReasons = append(abnormalReasons, c.Reason)
			}
		}
		abnormalReasons = dedupeStrings(abnormalReasons)

		rawTermLogs := controller.CollectTerminationLogs(&p.Status)
		termEntries := make([]TerminationEntry, 0, len(rawTermLogs))
		for _, tl := range rawTermLogs {
			termEntries = append(termEntries, TerminationEntry{
				PodName:       p.Name,
				NodeName:      p.Spec.NodeName,
				Role:          role,
				ContainerKind: tl.Kind,
				ContainerName: tl.Container,
				ExitCode:      tl.ExitCode,
				Message:       tl.Message,
			})
		}

		reason := p.Status.Reason
		if reason == "" && len(abnormalReasons) > 0 {
			reason = abnormalReasons[0]
		}
		out = append(out, PodSummary{
			Name:            p.Name,
			Namespace:       p.Namespace,
			UID:             p.UID,
			NodeName:        p.Spec.NodeName,
			Role:            role,
			Phase:           p.Status.Phase,
			Reason:          reason,
			Ready:           fmt.Sprintf("%d/%d", readyCount, len(p.Spec.Containers)),
			Restarts:        restarts,
			CreationTime:    p.CreationTimestamp,
			Abnormal:        len(abnormalReasons) > 0,
			AbnormalReasons: abnormalReasons,
			TerminationLogs: termEntries,
			Metadata:        extractObjectMeta(&p.ObjectMeta, p.Spec.Affinity, p.Spec.NodeName),
		})
	}
	return out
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

func sortJobsNewestFirst(jobs []batchv1.Job) {
	sort.Slice(jobs, func(i, j int) bool {
		if !jobs[i].CreationTimestamp.Equal(&jobs[j].CreationTimestamp) {
			return jobs[j].CreationTimestamp.Before(&jobs[i].CreationTimestamp)
		}
		return jobs[i].Name < jobs[j].Name
	})
}

func findOwnerUID(meta *metav1.ObjectMeta, kind string) (types.UID, bool) {
	for _, o := range meta.OwnerReferences {
		if o.Kind == kind {
			return o.UID, true
		}
	}
	return "", false
}

func ownedByUID(meta *metav1.ObjectMeta, kind string, uid types.UID) bool {
	for _, o := range meta.OwnerReferences {
		if o.Kind == kind && o.UID == uid {
			return true
		}
	}
	return false
}

func firstPodNode(workers []WorkerSummary) string {
	for _, w := range workers {
		for _, p := range w.Pods {
			if p.NodeName != "" {
				return p.NodeName
			}
		}
	}
	return ""
}

func extractContainersAndImages(spec corev1.PodSpec) ([]string, []string) {
	names := make([]string, 0, len(spec.Containers))
	images := make([]string, 0, len(spec.Containers))
	for _, c := range spec.Containers {
		names = append(names, c.Name)
		images = append(images, c.Image)
	}
	return names, images
}

func convertConditions(conds []metav1.Condition) []ConditionSummary {
	out := make([]ConditionSummary, 0, len(conds))
	for _, c := range conds {
		out = append(out, ConditionSummary{
			Type:               c.Type,
			Status:             string(c.Status),
			ObservedGeneration: c.ObservedGeneration,
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: c.LastTransitionTime,
		})
	}
	return out
}

func findCondition(conds []metav1.Condition, condType string) *metav1.Condition {
	for i := range conds {
		if conds[i].Type == condType {
			return &conds[i]
		}
	}
	return nil
}

func ptrString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func dedupeStrings(in []string) []string {
	if len(in) <= 1 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
