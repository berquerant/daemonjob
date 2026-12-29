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
	"sort"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func inspectDaemonCronJobList(ctx context.Context, c client.Client, listOpts []client.ListOption, opts CollectOptions) ([]*ResourceInspection, error) {
	list := &daemonjobv1.DaemonCronJobList{}
	if err := c.List(ctx, list, listOpts...); err != nil {
		return nil, fmt.Errorf("list DaemonCronJobs: %w", err)
	}
	ptrs := make([]*daemonjobv1.DaemonCronJob, len(list.Items))
	for i := range list.Items {
		ptrs[i] = &list.Items[i]
	}
	sortByNamespaceName(ptrs)
	out := make([]*ResourceInspection, 0, len(ptrs))
	for _, dcj := range ptrs {
		item, err := inspectDaemonCronJob(ctx, c, dcj, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func inspectDaemonCronJobSetList(ctx context.Context, c client.Client, listOpts []client.ListOption, opts CollectOptions) ([]*ResourceInspection, error) {
	list := &daemonjobv1.DaemonCronJobSetList{}
	if err := c.List(ctx, list, listOpts...); err != nil {
		return nil, fmt.Errorf("list DaemonCronJobSets: %w", err)
	}
	ptrs := make([]*daemonjobv1.DaemonCronJobSet, len(list.Items))
	for i := range list.Items {
		ptrs[i] = &list.Items[i]
	}
	sortByNamespaceName(ptrs)
	out := make([]*ResourceInspection, 0, len(ptrs))
	for _, dcjs := range ptrs {
		item, err := inspectDaemonCronJobSet(ctx, c, dcjs, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func inspectDaemonCronJob(ctx context.Context, c client.Client, dcj *daemonjobv1.DaemonCronJob, opts CollectOptions) (*ResourceInspection, error) {
	containers, images := extractContainersAndImages(dcj.Spec.CronJobTemplate.Spec.JobTemplate.Spec.Template.Spec)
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
			Available:  conditionBool(dcj.Status.Conditions, daemonjobv1.TypeDaemonCronJobAvailable),
			Conditions: convertConditions(dcj.Status.Conditions),
		},
	}

	sel := labels.SelectorFromSet(map[string]string{controller.DaemonJobLabelDaemonCronJobName: dcj.Name})
	nsOpts := &client.ListOptions{Namespace: dcj.Namespace, LabelSelector: sel}
	rbac, uids, err := collectRBAC(ctx, c, dcj.Namespace, dcj.Name, controller.DaemonJobLabelDaemonCronJobName, nsOpts)
	if err != nil {
		return nil, err
	}
	res.RBAC = rbac
	uids[dcj.UID] = "DaemonCronJob/" + dcj.Name
	appendRBACWarnings(&res.Warnings, "DaemonCronJob/"+dcj.Name, rbac)

	res.BroadcastCron, err = collectBroadcastCronJob(ctx, c, dcj.Namespace, dcj.Name, nsOpts, uids, &res.Warnings)
	if err != nil {
		return nil, err
	}

	jobList, podList, err := listJobsAndPods(ctx, c, nsOpts, "DaemonCronJob", dcj.Namespace, dcj.Name)
	if err != nil {
		return nil, err
	}
	nodeSet, nodeStatus := listExistingNodes(ctx, c, opts.IncludeNodes)
	res.NodesStatus = nodeStatus

	podsByJob := groupPodsByJob(podList.Items)
	podNodeByUID := recordPodUIDs(podList.Items, uids)
	broadcastJobs, workerJobs := splitJobsByRole(jobList.Items, uids, &res.Warnings)

	res.Runs = buildBroadcastRuns(broadcastJobs, workerJobs, podsByJob, nodeSet, nodeStatus, &res.Warnings, &res.TerminationLogs)
	if opts.IncludeEvents {
		res.Events, res.EventsStatus = collectEvents(ctx, c, dcj.Namespace, uids, podNodeByUID)
	}
	return res, nil
}

func collectBroadcastCronJob(
	ctx context.Context,
	c client.Client,
	namespace, name string,
	nsOpts *client.ListOptions,
	uids map[types.UID]string,
	warnings *[]IntegrityWarning,
) (*CronJobNode, error) {
	cjList := &batchv1.CronJobList{}
	if err := c.List(ctx, cjList, nsOpts); err != nil {
		return nil, fmt.Errorf("list CronJobs for DaemonCronJob %s/%s: %w", namespace, name, err)
	}
	if len(cjList.Items) == 0 {
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "MissingBroadcastCronJob",
			Object:  "DaemonCronJob/" + name,
			Message: "broadcast CronJob not found",
		})
		return nil, nil
	}
	sort.Slice(cjList.Items, func(i, j int) bool {
		return cjList.Items[i].Name < cjList.Items[j].Name
	})
	for _, cj := range cjList.Items {
		uids[cj.UID] = "CronJob/" + cj.Name
	}
	bcj := summarizeCronJob(&cjList.Items[0])
	return &bcj, nil
}

func inspectDaemonCronJobSet(ctx context.Context, c client.Client, dcjs *daemonjobv1.DaemonCronJobSet, opts CollectOptions) (*ResourceInspection, error) {
	containers, images := extractContainersAndImages(dcjs.Spec.CronJobTemplate.Spec.JobTemplate.Spec.Template.Spec)
	desired, current := dcjs.Status.Desired, dcjs.Status.Available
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
			Available:  conditionBool(dcjs.Status.Conditions, daemonjobv1.TypeDaemonCronJobSetAvailable),
			Desired:    &desired,
			Current:    &current,
			Conditions: convertConditions(dcjs.Status.Conditions),
		},
	}

	sel := labels.SelectorFromSet(map[string]string{controller.DaemonJobLabelDaemonCronJobSetName: dcjs.Name})
	nsOpts := &client.ListOptions{Namespace: dcjs.Namespace, LabelSelector: sel}
	cjList := &batchv1.CronJobList{}
	if err := c.List(ctx, cjList, nsOpts); err != nil {
		return nil, fmt.Errorf("list CronJobs for DaemonCronJobSet %s/%s: %w", dcjs.Namespace, dcjs.Name, err)
	}
	jobList, podList, err := listJobsAndPods(ctx, c, nsOpts, "DaemonCronJobSet", dcjs.Namespace, dcjs.Name)
	if err != nil {
		return nil, err
	}

	nodeSet, nodeStatus := listExistingNodes(ctx, c, opts.IncludeNodes)
	res.NodesStatus = nodeStatus

	uids := map[types.UID]string{dcjs.UID: "DaemonCronJobSet/" + dcjs.Name}
	podNodeByUID := recordPodUIDs(podList.Items, uids)
	podsByJob := groupPodsByJob(podList.Items)

	cjByUID := map[types.UID]batchv1.CronJob{}
	for _, cj := range cjList.Items {
		uids[cj.UID] = "CronJob/" + cj.Name
		cjByUID[cj.UID] = cj
	}
	jobsByCJ, manualByRun := partitionCronJobSetJobs(jobList.Items, cjByUID, uids, &res.Warnings)

	sc := summaryContext{podsByJob: podsByJob, nodeSet: nodeSet, nodeStatus: nodeStatus, warnings: &res.Warnings, termLogs: &res.TerminationLogs}
	res.NodeCronJobs = buildNodeCronJobSummaries(cjList.Items, jobsByCJ, sc)
	res.Runs = buildManualRuns(manualByRun, sc)
	if opts.IncludeEvents {
		res.Events, res.EventsStatus = collectEvents(ctx, c, dcjs.Namespace, uids, podNodeByUID)
	}
	return res, nil
}

func partitionCronJobSetJobs(
	jobs []batchv1.Job,
	cjByUID map[types.UID]batchv1.CronJob,
	uids map[types.UID]string,
	warnings *[]IntegrityWarning,
) (map[types.UID][]batchv1.Job, map[string][]batchv1.Job) {
	jobsByCJ := map[types.UID][]batchv1.Job{}
	manualByRun := map[string][]batchv1.Job{}
	for _, j := range jobs {
		uids[j.UID] = "Job/" + j.Name
		if runID := j.Labels[daemonjobctl.LabelManualRun]; runID != "" && len(j.OwnerReferences) == 0 {
			manualByRun[runID] = append(manualByRun[runID], j)
			continue
		}
		if ownerUID, ok := findOwnerUID(&j.ObjectMeta, "CronJob"); ok {
			if _, exists := cjByUID[ownerUID]; exists {
				jobsByCJ[ownerUID] = append(jobsByCJ[ownerUID], j)
				continue
			}
		}
		if runID := j.Labels[daemonjobctl.LabelManualRun]; runID != "" {
			manualByRun[runID] = append(manualByRun[runID], j)
			continue
		}
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "OrphanJob",
			Object:  "Job/" + j.Name,
			Message: "Job has neither a matching CronJob ownerReference nor a manual-run label",
		})
	}
	return jobsByCJ, manualByRun
}

func buildNodeCronJobSummaries(cronJobs []batchv1.CronJob, jobsByCJ map[types.UID][]batchv1.Job, sc summaryContext) []NodeCronJobSummary {
	out := make([]NodeCronJobSummary, 0, len(cronJobs))
	for _, cj := range cronJobs {
		cjNode := summarizeCronJob(&cj)
		cjJobs := jobsByCJ[cj.UID]
		sortJobsNewestFirst(cjJobs)

		workers := buildWorkerSummaries(cjJobs, sc)
		resolvedNode := ResolveNodeName(cj.Spec.JobTemplate.Spec.Template.Spec.Affinity, cj.Labels, firstPodNode(workers))
		if resolvedNode != cjNode.Metadata.LabelNodeValue && cjNode.Metadata.LabelNodeValue != "" {
			cjNode.Metadata.LabelNodeTruncated = true
		}
		warnMissingNode(sc.warnings, sc.nodeSet, sc.nodeStatus, "CronJob/"+cj.Name, resolvedNode)

		var abnormal bool
		var reasons []string
		if len(workers) > 0 && workers[0].Abnormal {
			abnormal = true
			reasons = append(reasons, workers[0].AbnormalReasons...)
		}
		out = append(out, NodeCronJobSummary{
			NodeName:        resolvedNode,
			CronJob:         cjNode,
			Jobs:            workers,
			Abnormal:        abnormal,
			AbnormalReasons: reasons,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NodeName != out[j].NodeName {
			return out[i].NodeName < out[j].NodeName
		}
		return out[i].CronJob.Name < out[j].CronJob.Name
	})
	return out
}

func buildManualRuns(manualByRun map[string][]batchv1.Job, sc summaryContext) []RunInspection {
	out := make([]RunInspection, 0, len(manualByRun))
	for runID, mJobs := range manualByRun {
		sortJobsNewestFirst(mJobs)
		workers := buildWorkerSummaries(mJobs, sc)
		var newest metav1.Time
		if len(mJobs) > 0 {
			newest = mJobs[0].CreationTimestamp
		}
		out = append(out, RunInspection{
			ID:           runID,
			Manual:       true,
			ManualRunID:  runID,
			CreationTime: newest,
			Workers:      workers,
			Counts:       countWorkers(workers),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreationTime.Equal(&out[j].CreationTime) {
			return out[j].CreationTime.Before(&out[i].CreationTime)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func conditionBool(conds []metav1.Condition, condType string) *bool {
	cond := findCondition(conds, condType)
	if cond == nil {
		return nil
	}
	v := cond.Status == metav1.ConditionTrue
	return &v
}

func recordPodUIDs(pods []corev1.Pod, uids map[types.UID]string) map[types.UID]string {
	podNodeByUID := make(map[types.UID]string, len(pods))
	for _, p := range pods {
		uids[p.UID] = "Pod/" + p.Name
		podNodeByUID[p.UID] = p.Spec.NodeName
	}
	return podNodeByUID
}
