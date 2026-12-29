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

package kube_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestInspectDaemonJobAndDescribeTwoTier(t *testing.T) {
	now := time.Now()
	longNode := "ip-10-200-300-400.ap-northeast-1.compute.internal.very-long-suffix.example.com"
	truncatedLabel := controller.BoundedLabelValue(longNode)

	dj := &daemonjobv1.DaemonJob{
		Name:              "sample",
		Namespace:         "ops",
		UID:               types.UID("dj-uid-1"),
		Generation:        2,
		CreationTimestamp: metav1.NewTime(now.Add(-5 * time.Minute)),
		Finalizers:        []string{"daemonjobs.daemonjob.berquerant.github.io/finalizer"},
		Labels:            map[string]string{"team": "infra"},
		Annotations:       map[string]string{"note": "hello"},
		Spec: daemonjobv1.DaemonJobSpec{
			NodeSelector: map[string]string{"role": "worker"},
			JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{{Name: "main", Image: "debian:trixie-slim"}},
						},
					},
				},
			},
		},
		Status: daemonjobv1.DaemonJobStatus{
			State: daemonjobv1.TypeDaemonJobDegraded,
			Conditions: []metav1.Condition{
				{Type: daemonjobv1.TypeDaemonJobDegraded, Status: metav1.ConditionTrue, ObservedGeneration: 2, Reason: "Failed", Message: "1 worker failed"},
			},
		},
	}

	sa := &corev1.ServiceAccount{
		Name:      "sample-dj",
		Namespace: "ops",
		UID:       types.UID("sa-uid"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleBroadcast,
		},
	}
	rb := &rbacv1.RoleBinding{
		Name:      "sample-dj",
		Namespace: "ops",
		UID:       types.UID("rb-uid"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleBroadcast,
		},
		RoleRef: rbacv1.RoleRef{Kind: "ClusterRole", Name: "daemonjob-broadcast-role", APIGroup: rbacv1.GroupName},
	}
	bJob := &batchv1.Job{
		Name:              "sample-dj",
		Namespace:         "ops",
		UID:               types.UID("bjob-uid"),
		CreationTimestamp: metav1.NewTime(now.Add(-4 * time.Minute)),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleBroadcast,
		},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}
	okJob := &batchv1.Job{
		Name:              "sample-dj-node-ok",
		Namespace:         "ops",
		UID:               types.UID("wjob-ok"),
		CreationTimestamp: metav1.NewTime(now.Add(-3 * time.Minute)),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          "node-ok",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "sample-dj", UID: types.UID("bjob-uid")}},
		Status: batchv1.JobStatus{
			Succeeded:  1,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}
	failJob := &batchv1.Job{
		Name:              "sample-dj-long",
		Namespace:         "ops",
		UID:               types.UID("wjob-fail"),
		CreationTimestamp: metav1.NewTime(now.Add(-3 * time.Minute)),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          truncatedLabel,
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "sample-dj", UID: types.UID("bjob-uid")}},
		Annotations:     map[string]string{"custom": "fail-meta"},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Affinity: controller.ApplyNodePinAffinity(nil, longNode),
				},
			},
		},
		Status: batchv1.JobStatus{
			Failed:     1,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded", Message: "Job reached limit"}},
		},
	}
	failPod := &corev1.Pod{
		Name:      "sample-dj-long-pod",
		Namespace: "ops",
		UID:       types.UID("pod-fail"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "sample",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          truncatedLabel,
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "sample-dj-long", UID: types.UID("wjob-fail")}},
		Spec: corev1.PodSpec{
			NodeName:   longNode,
			Containers: []corev1.Container{{Name: "main", Image: "debian:trixie-slim"}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodFailed,
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name: "main",
					State: corev1.ContainerState{
						Terminated: &corev1.ContainerStateTerminated{ExitCode: 2, Message: "disk full"},
					},
				},
			},
		},
	}
	ev := &corev1.Event{
		Name: "ev-1", Namespace: "ops",
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "sample-dj-long-pod", UID: types.UID("pod-fail")},
		Type:           "Warning",
		Reason:         "Failed",
		Message:        "container exited with code 2",
		LastTimestamp:  metav1.NewTime(now.Add(-1 * time.Minute)),
	}

	// Simulate 403 Forbidden on ClusterRoleBinding and Node list.
	fc := fake.NewClientBuilder().
		WithScheme(kube.NewScheme()).
		WithObjects(dj, sa, rb, bJob, okJob, failJob, failPod, ev).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				switch list.(type) {
				case *rbacv1.ClusterRoleBindingList:
					return apierrors.NewForbidden(schema.GroupResource{Group: "rbac.authorization.k8s.io", Resource: "clusterrolebindings"}, "", nil)
				case *corev1.NodeList:
					return apierrors.NewForbidden(schema.GroupResource{Resource: "nodes"}, "", nil)
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()

	item, err := kube.Inspect(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "sample"}, "ops", kube.CollectOptions{
		IncludeEvents: true,
		IncludeNodes:  true,
	})
	require.NoError(t, err)
	assert.Equal(t, kube.AccessForbidden, item.RBAC.ClusterRoleBindingAccess)
	assert.Equal(t, kube.AccessForbidden, item.NodesStatus)
	assert.Len(t, item.TerminationLogs, 1)
	assert.Equal(t, "disk full", item.TerminationLogs[0].Message)
	assert.Len(t, item.Events, 1)

	// Verify truncated >63-char node name was restored cleanly.
	var foundLong bool
	for _, w := range item.Runs[0].Workers {
		if w.NodeName == longNode {
			foundLong = true
			assert.True(t, w.Job.Metadata.LabelNodeTruncated)
			assert.True(t, w.Abnormal)
		}
	}
	assert.True(t, foundLong)

	// Tier 1 describe: failing worker expanded, healthy worker NOT expanded.
	var descBuf bytes.Buffer
	require.NoError(t, kube.RenderDescribe(&descBuf, item, kube.DescribeOptions{}, now))
	desc := descBuf.String()
	assert.Contains(t, desc, "unavailable (forbidden)")
	assert.Contains(t, desc, "custom=fail-meta")
	assert.Contains(t, desc, "disk full")
	assert.Contains(t, desc, "container exited with code 2")
	assert.Contains(t, desc, "NodeLabelTruncated: true")
	assert.NotContains(t, desc, "Job/sample-dj-node-ok (node: node-ok")

	// Tier 2 describe (--verbose): healthy worker expanded too.
	descBuf.Reset()
	require.NoError(t, kube.RenderDescribe(&descBuf, item, kube.DescribeOptions{Verbose: true}, now))
	assert.Contains(t, descBuf.String(), "Job/sample-dj-node-ok (node: node-ok")

	// Tree output with --show-rbac.
	var treeBuf bytes.Buffer
	require.NoError(t, kube.RenderTree(&treeBuf, []*kube.ResourceInspection{item}, kube.TreeOptions{ShowRBAC: true}, now))
	tree := treeBuf.String()
	assert.Contains(t, tree, "ClusterRoleBinding (unavailable: forbidden)")
	assert.Contains(t, tree, longNode)
	assert.Contains(t, tree, "label-truncated")

	// JSON output round-trips cleanly.
	var jsonBuf bytes.Buffer
	require.NoError(t, kube.RenderJSON(&jsonBuf, item))
	var decoded kube.ResourceInspection
	require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &decoded))
	assert.Equal(t, "sample", decoded.Name)
}

func TestInspectDaemonCronJobOwnerRefCorrelation(t *testing.T) {
	now := time.Now()
	dcj := &daemonjobv1.DaemonCronJob{
		Name: "nightly", Namespace: "ops", UID: types.UID("dcj-uid"),
		Spec: daemonjobv1.DaemonCronJobSpec{
			CronJobTemplate: daemonjobv1.DaemonCronJobTemplateSpec{
				Spec: batchv1.CronJobSpec{Schedule: "0 0 * * *"},
			},
		},
	}
	bRun1 := &batchv1.Job{
		Name:              "nightly-run-old",
		Namespace:         "ops",
		UID:               types.UID("b-old"),
		CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Hour)),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleBroadcast,
		},
	}
	bRun2 := &batchv1.Job{
		Name:              "nightly-run-new",
		Namespace:         "ops",
		UID:               types.UID("b-new"),
		CreationTimestamp: metav1.NewTime(now.Add(-10 * time.Minute)),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleBroadcast,
		},
	}
	wOld := &batchv1.Job{
		Name:      "w-old",
		Namespace: "ops",
		UID:       types.UID("w-old"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:              "n1",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "nightly-run-old", UID: types.UID("b-old")}},
	}
	wNew := &batchv1.Job{
		Name:      "w-new",
		Namespace: "ops",
		UID:       types.UID("w-new"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:              "n1",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "nightly-run-new", UID: types.UID("b-new")}},
	}
	wOrphan := &batchv1.Job{
		Name:      "w-orphan",
		Namespace: "ops",
		UID:       types.UID("w-orphan"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:              "n2",
		},
	}

	fc := fake.NewClientBuilder().
		WithScheme(kube.NewScheme()).
		WithObjects(dcj, bRun1, bRun2, wOld, wNew, wOrphan).
		Build()

	item, err := kube.Inspect(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "nightly"}, "ops", kube.CollectOptions{})
	require.NoError(t, err)
	require.Len(t, item.Runs, 2)
	assert.Equal(t, "nightly-run-new", item.Runs[0].ID)
	require.Len(t, item.Runs[0].Workers, 1)
	assert.Equal(t, "w-new", item.Runs[0].Workers[0].Job.Name)
	assert.Equal(t, "nightly-run-old", item.Runs[1].ID)
	require.Len(t, item.Runs[1].Workers, 1)
	assert.Equal(t, "w-old", item.Runs[1].Workers[0].Job.Name)

	var foundOrphan bool
	for _, wr := range item.Warnings {
		if wr.Code == "OrphanWorkerJob" && strings.Contains(wr.Object, "w-orphan") {
			foundOrphan = true
		}
	}
	assert.True(t, foundOrphan)
}

func TestInspectDaemonCronJobSetManualRuns(t *testing.T) {
	dcjs := &daemonjobv1.DaemonCronJobSet{
		Name: "hourly", Namespace: "ops", UID: types.UID("dcjs-uid"),
		Spec: daemonjobv1.DaemonCronJobSetSpec{
			CronJobTemplate: daemonjobv1.DaemonCronJobSetTemplateSpec{
				Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
			},
		},
		Status: daemonjobv1.DaemonCronJobSetStatus{Desired: 1, Available: 1},
	}
	cj := &batchv1.CronJob{
		Name:      "hourly-n1-dcjs",
		Namespace: "ops",
		UID:       types.UID("cj-n1"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
			controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:                 "n1",
		},
		Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
	}
	manualJob := &batchv1.Job{
		Name:      "hourly-n1-dcjs-manual-r1",
		Namespace: "ops",
		UID:       types.UID("mj-1"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
			controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:                 "n1",
			daemonjobctl.LabelManualRun:                   "r1",
		},
		Annotations: map[string]string{
			daemonjobctl.AnnotationCronJobInstantiate: daemonjobctl.InstantiateManual,
		},
	}

	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcjs, cj, manualJob).Build()
	item, err := kube.Inspect(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJobSet, Name: "hourly"}, "ops", kube.CollectOptions{})
	require.NoError(t, err)
	require.Len(t, item.NodeCronJobs, 1)
	require.Len(t, item.Runs, 1)
	assert.True(t, item.Runs[0].Manual)
	assert.Equal(t, "r1", item.Runs[0].ManualRunID)
	require.Len(t, item.Runs[0].Workers, 1)

	var buf bytes.Buffer
	require.NoError(t, kube.RenderTable(&buf, kube.KindDaemonCronJobSet, []*kube.ResourceInspection{item}, false, true, time.Now()))
	assert.Contains(t, buf.String(), "hourly")
	assert.Contains(t, buf.String(), "1/1")
}
