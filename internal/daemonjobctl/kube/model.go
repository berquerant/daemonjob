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
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// AccessStatus describes whether a resource or auxiliary query succeeded or was degraded due to RBAC or absence.
type AccessStatus string

const (
	AccessOK        AccessStatus = "ok"
	AccessForbidden AccessStatus = "forbidden"
	AccessNotFound  AccessStatus = "notFound"
	AccessSkipped   AccessStatus = "skipped"

	runSelectorLatest      = "latest"
	runSelectorAll         = "all"
	runSelectorNext        = "next"
	stateUnknown           = "Unknown"
	warningOrphanWorkerJob = "OrphanWorkerJob"
)

// OwnerRefSummary captures owner reference links used to build resource relationships.
type OwnerRefSummary struct {
	APIVersion string    `json:"apiVersion"`
	Kind       string    `json:"kind"`
	Name       string    `json:"name"`
	UID        types.UID `json:"uid"`
	Controller bool      `json:"controller,omitempty"`
}

// ObjectRelationshipMeta captures all metadata relevant to tracing ownership, targeting, and propagation.
type ObjectRelationshipMeta struct {
	Labels             map[string]string `json:"labels,omitempty"`
	Annotations        map[string]string `json:"annotations,omitempty"`
	Finalizers         []string          `json:"finalizers,omitempty"`
	OwnerReferences    []OwnerRefSummary `json:"ownerReferences,omitempty"`
	NodeAffinityPin    string            `json:"nodeAffinityPin,omitempty"`
	LabelNodeValue     string            `json:"labelNodeValue,omitempty"`
	LabelNodeTruncated bool              `json:"labelNodeTruncated,omitempty"`
	ControllerUID      string            `json:"controllerUID,omitempty"`
}

// ResourceMetaNode represents a minimal named Kubernetes object with its relationship metadata.
type ResourceMetaNode struct {
	Kind      string                 `json:"kind"`
	Namespace string                 `json:"namespace,omitempty"`
	Name      string                 `json:"name"`
	UID       types.UID              `json:"uid,omitempty"`
	Metadata  ObjectRelationshipMeta `json:"metadata"`
}

// RBACBindingNode captures a RoleBinding or ClusterRoleBinding and its role/subject wiring.
type RBACBindingNode struct {
	ResourceMetaNode `json:",inline"`
	RoleRef          rbacv1.RoleRef   `json:"roleRef"`
	Subjects         []rbacv1.Subject `json:"subjects,omitempty"`
}

// RBACWiring summarizes the broadcast RBAC resources associated with DaemonJob or DaemonCronJob.
type RBACWiring struct {
	ServiceAccount           *ResourceMetaNode `json:"serviceAccount,omitempty"`
	RoleBinding              *RBACBindingNode  `json:"roleBinding,omitempty"`
	ClusterRoleBinding       *RBACBindingNode  `json:"clusterRoleBinding,omitempty"`
	ClusterRoleBindingAccess AccessStatus      `json:"clusterRoleBindingAccess"`
}

// SpecSummary holds key spec attributes displayed across table, wide, tree, and describe outputs.
type SpecSummary struct {
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`
	Schedule     string            `json:"schedule,omitempty"`
	TimeZone     string            `json:"timeZone,omitempty"`
	Suspend      *bool             `json:"suspend,omitempty"`
	Containers   []string          `json:"containers,omitempty"`
	Images       []string          `json:"images,omitempty"`
}

// ConditionSummary mirrors metav1.Condition in the view model.
type ConditionSummary struct {
	Type               string      `json:"type"`
	Status             string      `json:"status"`
	ObservedGeneration int64       `json:"observedGeneration,omitempty"`
	Reason             string      `json:"reason,omitempty"`
	Message            string      `json:"message,omitempty"`
	LastTransitionTime metav1.Time `json:"lastTransitionTime,omitempty"`
}

// StatusSummary captures high-level CR status across all three CRDs.
type StatusSummary struct {
	State      string             `json:"state,omitempty"`
	Available  *bool              `json:"available,omitempty"`
	Desired    *int32             `json:"desired,omitempty"`
	Current    *int32             `json:"current,omitempty"`
	Conditions []ConditionSummary `json:"conditions,omitempty"`
}

// TerminationEntry describes a terminated container's exit status and termination message.
type TerminationEntry struct {
	PodName       string `json:"podName"`
	NodeName      string `json:"nodeName,omitempty"`
	Role          string `json:"role,omitempty"`
	ContainerKind string `json:"containerKind"`
	ContainerName string `json:"containerName"`
	ExitCode      int32  `json:"exitCode"`
	Reason        string `json:"reason,omitempty"`
	Message       string `json:"message,omitempty"`
}

// PodSummary captures a Pod's health, node assignment, restart count, and relationship metadata.
type PodSummary struct {
	Name            string                 `json:"name"`
	Namespace       string                 `json:"namespace"`
	UID             types.UID              `json:"uid"`
	NodeName        string                 `json:"nodeName,omitempty"`
	Role            string                 `json:"role,omitempty"`
	Phase           corev1.PodPhase        `json:"phase"`
	Reason          string                 `json:"reason,omitempty"`
	Ready           string                 `json:"ready"`
	Restarts        int32                  `json:"restarts"`
	CreationTime    metav1.Time            `json:"creationTimestamp"`
	Abnormal        bool                   `json:"abnormal"`
	AbnormalReasons []string               `json:"abnormalReasons,omitempty"`
	TerminationLogs []TerminationEntry     `json:"terminationLogs,omitempty"`
	Metadata        ObjectRelationshipMeta `json:"metadata"`
}

// JobSummary captures a Job's execution state and relationship metadata.
type JobSummary struct {
	Name           string                 `json:"name"`
	Namespace      string                 `json:"namespace"`
	UID            types.UID              `json:"uid"`
	Role           string                 `json:"role,omitempty"`
	Status         string                 `json:"status"` // Complete | Running | Pending | Failed | Suspended
	Reason         string                 `json:"reason,omitempty"`
	Message        string                 `json:"message,omitempty"`
	Active         int32                  `json:"active"`
	Succeeded      int32                  `json:"succeeded"`
	Failed         int32                  `json:"failed"`
	Suspended      bool                   `json:"suspended,omitempty"`
	Manual         bool                   `json:"manual,omitempty"`
	ManualRunID    string                 `json:"manualRunID,omitempty"`
	CreationTime   metav1.Time            `json:"creationTimestamp"`
	StartTime      *metav1.Time           `json:"startTime,omitempty"`
	CompletionTime *metav1.Time           `json:"completionTime,omitempty"`
	Metadata       ObjectRelationshipMeta `json:"metadata"`
}

// CronJobNode captures a CronJob's schedule and relationship metadata.
type CronJobNode struct {
	Name             string                 `json:"name"`
	Namespace        string                 `json:"namespace"`
	UID              types.UID              `json:"uid"`
	Schedule         string                 `json:"schedule"`
	TimeZone         string                 `json:"timeZone,omitempty"`
	Suspend          bool                   `json:"suspend"`
	ActiveJobs       int                    `json:"activeJobs"`
	LastScheduleTime *metav1.Time           `json:"lastScheduleTime,omitempty"`
	LastSuccessTime  *metav1.Time           `json:"lastSuccessfulTime,omitempty"`
	CreationTime     metav1.Time            `json:"creationTimestamp"`
	Metadata         ObjectRelationshipMeta `json:"metadata"`
}

// WorkerCounts aggregates worker Job states for a run or resource.
type WorkerCounts struct {
	Succeeded int `json:"succeeded"`
	Running   int `json:"running"`
	Pending   int `json:"pending"`
	Failed    int `json:"failed"`
	Suspended int `json:"suspended"`
	Total     int `json:"total"`
}

// WorkerSummary pairs a worker Job with its resolved node name and Pods.
type WorkerSummary struct {
	NodeName        string       `json:"nodeName"`
	Job             JobSummary   `json:"job"`
	Pods            []PodSummary `json:"pods,omitempty"`
	Abnormal        bool         `json:"abnormal"`
	AbnormalReasons []string     `json:"abnormalReasons,omitempty"`
}

// RunInspection represents one execution round:
// - DaemonJob: the single broadcast Job and its worker Jobs
// - DaemonCronJob: a single broadcast Job (scheduled or manual) and its worker Jobs
// - DaemonCronJobSet: a manual-run group of Jobs created by `daemonjobctl trigger`
type RunInspection struct {
	ID           string          `json:"id"`
	Manual       bool            `json:"manual,omitempty"`
	ManualRunID  string          `json:"manualRunID,omitempty"`
	CreationTime metav1.Time     `json:"creationTimestamp"`
	BroadcastJob *JobSummary     `json:"broadcastJob,omitempty"`
	BroadcastPod []PodSummary    `json:"broadcastPods,omitempty"`
	Workers      []WorkerSummary `json:"workers,omitempty"`
	Counts       WorkerCounts    `json:"counts"`
}

// NodeCronJobSummary captures one per-node CronJob and its associated Jobs for DaemonCronJobSet.
type NodeCronJobSummary struct {
	NodeName        string          `json:"nodeName"`
	CronJob         CronJobNode     `json:"cronJob"`
	Jobs            []WorkerSummary `json:"jobs,omitempty"`
	Abnormal        bool            `json:"abnormal"`
	AbnormalReasons []string        `json:"abnormalReasons,omitempty"`
}

// IntegrityWarning reports anomalies such as missing labels, orphan Jobs, or stale nodes.
type IntegrityWarning struct {
	Code    string `json:"code"`
	Object  string `json:"object"`
	Message string `json:"message"`
}

// EventEntry captures a Kubernetes Event correlated to a CR or one of its descendants.
type EventEntry struct {
	LastTimestamp metav1.Time `json:"lastTimestamp"`
	Type          string      `json:"type"`
	Reason        string      `json:"reason"`
	ObjectKind    string      `json:"objectKind"`
	ObjectName    string      `json:"objectName"`
	NodeName      string      `json:"nodeName,omitempty"`
	Count         int32       `json:"count,omitempty"`
	Message       string      `json:"message"`
}

// ResourceInspection is the unified view model backing table, wide, tree, describe, json, and yaml outputs.
type ResourceInspection struct {
	Kind            ResourceKind           `json:"kind"`
	Namespace       string                 `json:"namespace"`
	Name            string                 `json:"name"`
	UID             types.UID              `json:"uid"`
	Generation      int64                  `json:"generation"`
	CreationTime    metav1.Time            `json:"creationTimestamp"`
	Metadata        ObjectRelationshipMeta `json:"metadata"`
	SpecSummary     SpecSummary            `json:"specSummary"`
	StatusSummary   StatusSummary          `json:"statusSummary"`
	RBAC            *RBACWiring            `json:"rbac,omitempty"`
	BroadcastCron   *CronJobNode           `json:"broadcastCronJob,omitempty"`
	Runs            []RunInspection        `json:"runs,omitempty"`
	NodeCronJobs    []NodeCronJobSummary   `json:"nodeCronJobs,omitempty"`
	Warnings        []IntegrityWarning     `json:"warnings,omitempty"`
	TerminationLogs []TerminationEntry     `json:"terminationLogs,omitempty"`
	Events          []EventEntry           `json:"events,omitempty"`
	EventsStatus    AccessStatus           `json:"eventsStatus,omitempty"`
	NodesStatus     AccessStatus           `json:"nodesStatus,omitempty"`
}
