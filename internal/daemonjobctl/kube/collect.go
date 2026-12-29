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

	switch ref.Kind {
	case KindDaemonJob:
		dj := &daemonjobv1.DaemonJob{}
		if err := c.Get(ctx, key, dj); err != nil {
			return nil, fmt.Errorf("get DaemonJob %s/%s: %w", namespace, ref.Name, err)
		}
		return inspectDaemonJob(ctx, c, dj, opts)
	case KindDaemonCronJob:
		dcj := &daemonjobv1.DaemonCronJob{}
		if err := c.Get(ctx, key, dcj); err != nil {
			return nil, fmt.Errorf("get DaemonCronJob %s/%s: %w", namespace, ref.Name, err)
		}
		return inspectDaemonCronJob(ctx, c, dcj, opts)
	case KindDaemonCronJobSet:
		dcjs := &daemonjobv1.DaemonCronJobSet{}
		if err := c.Get(ctx, key, dcjs); err != nil {
			return nil, fmt.Errorf("get DaemonCronJobSet %s/%s: %w", namespace, ref.Name, err)
		}
		return inspectDaemonCronJobSet(ctx, c, dcjs, opts)
	default:
		return nil, fmt.Errorf("unsupported resource kind %q", ref.Kind)
	}
}

// InspectListQuery bundles filtering inputs for InspectList.
type InspectListQuery struct {
	Kind          ResourceKind
	Namespace     string
	AllNamespaces bool
	LabelSelector string
	Options       CollectOptions
}

// InspectList gathers inspections for all CRs of the given kind matching namespace and label selector.
func InspectList(ctx context.Context, c client.Client, kind ResourceKind, namespace string, allNamespaces bool, labelSelector string, opts CollectOptions) ([]*ResourceInspection, error) {
	listOpts, err := buildCRListOptions(namespace, allNamespaces, labelSelector)
	if err != nil {
		return nil, err
	}
	switch kind {
	case KindDaemonJob:
		return inspectDaemonJobList(ctx, c, listOpts, opts)
	case KindDaemonCronJob:
		return inspectDaemonCronJobList(ctx, c, listOpts, opts)
	case KindDaemonCronJobSet:
		return inspectDaemonCronJobSetList(ctx, c, listOpts, opts)
	default:
		return nil, fmt.Errorf("unsupported resource kind %q", kind)
	}
}

func buildCRListOptions(namespace string, allNamespaces bool, labelSelector string) ([]client.ListOption, error) {
	var listOpts []client.ListOption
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
	return listOpts, nil
}

func sortByNamespaceName[T client.Object](items []T) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].GetNamespace() != items[j].GetNamespace() {
			return items[i].GetNamespace() < items[j].GetNamespace()
		}
		return items[i].GetName() < items[j].GetName()
	})
}

func inspectDaemonJobList(ctx context.Context, c client.Client, listOpts []client.ListOption, opts CollectOptions) ([]*ResourceInspection, error) {
	list := &daemonjobv1.DaemonJobList{}
	if err := c.List(ctx, list, listOpts...); err != nil {
		return nil, fmt.Errorf("list DaemonJobs: %w", err)
	}
	ptrs := make([]*daemonjobv1.DaemonJob, len(list.Items))
	for i := range list.Items {
		ptrs[i] = &list.Items[i]
	}
	sortByNamespaceName(ptrs)
	out := make([]*ResourceInspection, 0, len(ptrs))
	for _, dj := range ptrs {
		item, err := inspectDaemonJob(ctx, c, dj, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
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

	sel := labels.SelectorFromSet(map[string]string{controller.DaemonJobLabelDaemonJobName: dj.Name})
	nsOpts := &client.ListOptions{Namespace: dj.Namespace, LabelSelector: sel}
	rbac, uids, err := collectRBAC(ctx, c, dj.Namespace, dj.Name, controller.DaemonJobLabelDaemonJobName, nsOpts)
	if err != nil {
		return nil, err
	}
	res.RBAC = rbac
	uids[dj.UID] = "DaemonJob/" + dj.Name
	appendRBACWarnings(&res.Warnings, "DaemonJob/"+dj.Name, rbac)

	jobList, podList, err := listJobsAndPods(ctx, c, nsOpts, "DaemonJob", dj.Namespace, dj.Name)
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
		res.Events, res.EventsStatus = collectEvents(ctx, c, dj.Namespace, uids, podNodeByUID)
	}
	return res, nil
}

func appendRBACWarnings(warnings *[]IntegrityWarning, ownerObj string, rbac *RBACWiring) {
	if rbac.ServiceAccount == nil {
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "MissingServiceAccount",
			Object:  ownerObj,
			Message: "broadcast ServiceAccount not found",
		})
	}
	if rbac.RoleBinding == nil {
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "MissingRoleBinding",
			Object:  ownerObj,
			Message: "broadcast RoleBinding not found",
		})
	}
	if rbac.ClusterRoleBindingAccess == AccessNotFound {
		*warnings = append(*warnings, IntegrityWarning{
			Code:    "MissingClusterRoleBinding",
			Object:  ownerObj,
			Message: "broadcast ClusterRoleBinding not found",
		})
	}
}

func listJobsAndPods(ctx context.Context, c client.Client, nsOpts *client.ListOptions, kind, namespace, name string) (*batchv1.JobList, *corev1.PodList, error) {
	jobList := &batchv1.JobList{}
	if err := c.List(ctx, jobList, nsOpts); err != nil {
		return nil, nil, fmt.Errorf("list Jobs for %s %s/%s: %w", kind, namespace, name, err)
	}
	podList := &corev1.PodList{}
	if err := c.List(ctx, podList, nsOpts); err != nil {
		return nil, nil, fmt.Errorf("list Pods for %s %s/%s: %w", kind, namespace, name, err)
	}
	return jobList, podList, nil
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
			Kind: "ServiceAccount", Namespace: sa.Namespace, Name: sa.Name, UID: sa.UID,
			Metadata: extractObjectMeta(&sa.ObjectMeta, nil, ""),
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
			Kind: "RoleBinding", Namespace: rb.Namespace, Name: rb.Name, UID: rb.UID,
			Metadata: extractObjectMeta(&rb.ObjectMeta, nil, ""),
			RoleRef:  rb.RoleRef, Subjects: slices.Clone(rb.Subjects),
		}
		uids[rb.UID] = "RoleBinding/" + rb.Name
	}

	if err := collectClusterRoleBinding(ctx, c, namespace, name, nameLabelKey, wiring, uids); err != nil {
		return nil, nil, err
	}
	return wiring, uids, nil
}

func collectClusterRoleBinding(ctx context.Context, c client.Client, namespace, name, nameLabelKey string, wiring *RBACWiring, uids map[types.UID]string) error {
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
		return fmt.Errorf("list ClusterRoleBindings for %s/%s: %w", namespace, name, err)
	case len(crbList.Items) > 0:
		crb := &crbList.Items[0]
		wiring.ClusterRoleBindingAccess = AccessOK
		wiring.ClusterRoleBinding = &RBACBindingNode{
			Kind: "ClusterRoleBinding", Name: crb.Name, UID: crb.UID,
			Metadata: extractObjectMeta(&crb.ObjectMeta, nil, ""),
			RoleRef:  crb.RoleRef, Subjects: slices.Clone(crb.Subjects),
		}
		uids[crb.UID] = "ClusterRoleBinding/" + crb.Name
	default:
		wiring.ClusterRoleBindingAccess = AccessNotFound
	}
	return nil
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
		out = append(out, toEventEntry(&ev, podNodeByUID[ev.InvolvedObject.UID]))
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

func toEventEntry(ev *corev1.Event, podNode string) EventEntry {
	ts := ev.LastTimestamp
	if ts.IsZero() {
		if !ev.EventTime.IsZero() {
			ts = metav1.NewTime(ev.EventTime.Time)
		} else {
			ts = ev.CreationTimestamp
		}
	}
	if podNode == "" {
		podNode = ev.Source.Host
	}
	return EventEntry{
		LastTimestamp: ts,
		Type:          ev.Type,
		Reason:        ev.Reason,
		ObjectKind:    ev.InvolvedObject.Kind,
		ObjectName:    ev.InvolvedObject.Name,
		NodeName:      podNode,
		Count:         ev.Count,
		Message:       ev.Message,
	}
}
