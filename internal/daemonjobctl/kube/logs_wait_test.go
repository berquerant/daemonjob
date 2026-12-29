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
	"io"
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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type mapLogOpener struct {
	streams map[string]string
}

func (m *mapLogOpener) OpenLogStream(_ context.Context, _, podName string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	key := podName
	if opts != nil && opts.Container != "" {
		key = podName + "/" + opts.Container
	}
	content, ok := m.streams[key]
	if !ok {
		content = m.streams[podName]
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func TestStreamLogsPrefixAndLongLine(t *testing.T) {
	dj := &daemonjobv1.DaemonJob{
		Name: "logjob", Namespace: "ops", UID: types.UID("dj-1"),
	}
	bj := &batchv1.Job{
		Name:      "logjob-dj",
		Namespace: "ops",
		UID:       types.UID("bj-1"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "logjob",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleBroadcast,
		},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}
	wj := &batchv1.Job{
		Name:      "logjob-dj-n1",
		Namespace: "ops",
		UID:       types.UID("wj-1"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "logjob",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          "n1",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "logjob-dj", UID: types.UID("bj-1")}},
	}
	pod := &corev1.Pod{
		Name:      "logjob-dj-n1-p1",
		Namespace: "ops",
		UID:       types.UID("p-1"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "logjob",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          "n1",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "logjob-dj-n1", UID: types.UID("wj-1")}},
		Spec:            corev1.PodSpec{NodeName: "n1", Containers: []corev1.Container{{Name: "main"}}},
		Status:          corev1.PodStatus{Phase: corev1.PodSucceeded},
	}
	pendingPod := &corev1.Pod{
		Name:      "logjob-dj-n1-p2",
		Namespace: "ops",
		UID:       types.UID("p-2"),
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonJobName: "logjob",
			controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:          "n1",
		},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "logjob-dj-n1", UID: types.UID("wj-1")}},
		Spec:            corev1.PodSpec{NodeName: "n1", Containers: []corev1.Container{{Name: "main"}}},
		Status:          corev1.PodStatus{Phase: corev1.PodPending},
	}

	longLine := strings.Repeat("a", 80*1024)
	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj, bj, wj, pod, pendingPod).Build()
	clients := &kube.Clients{
		Client: fc,
		Logs: &mapLogOpener{
			streams: map[string]string{"logjob-dj-n1-p1/main": "hello\n" + longLine + "\n"},
		},
	}

	var out, errOut bytes.Buffer
	err := kube.StreamLogs(context.Background(), clients, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "logjob"}, "ops", kube.LogOptions{
		Role:   "worker",
		Prefix: true,
	}, &out, &errOut)
	require.NoError(t, err)
	assert.Contains(t, out.String(), "[n1/logjob-dj-n1-p1] hello\n")
	assert.Contains(t, out.String(), longLine)
	assert.Contains(t, errOut.String(), "skipping pending pod ops/logjob-dj-n1-p2")
}

func TestStreamLogsFollowWaitsForPodAndAbortsOnBroadcastFailure(t *testing.T) {
	t.Run("waits until worker pod appears then exits on EOF", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{Name: "slow", Namespace: "ops", UID: types.UID("dj-s")}
		bj := &batchv1.Job{
			Name: "slow-dj", Namespace: "ops", UID: types.UID("bj-s"),
			Labels: map[string]string{controller.DaemonJobLabelDaemonJobName: "slow", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleBroadcast},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj, bj).Build()
		clients := &kube.Clients{
			Client: fc,
			Logs:   &mapLogOpener{streams: map[string]string{"slow-dj-n1-p1/main": "ready line\n"}},
		}

		go func() {
			time.Sleep(40 * time.Millisecond)
			_ = fc.Create(context.Background(), &batchv1.Job{
				Name: "slow-dj-n1", Namespace: "ops", UID: types.UID("wj-s"),
				Labels: map[string]string{
					controller.DaemonJobLabelDaemonJobName: "slow",
					controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
					controller.DaemonJobLabelNode:          "n1",
				},
				OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "slow-dj", UID: types.UID("bj-s")}},
			})
			_ = fc.Create(context.Background(), &corev1.Pod{
				Name: "slow-dj-n1-p1", Namespace: "ops", UID: types.UID("p-s"),
				Labels: map[string]string{
					controller.DaemonJobLabelDaemonJobName: "slow",
					controller.DaemonJobLabelRole:          controller.DaemonJobLabelRoleWorker,
					controller.DaemonJobLabelNode:          "n1",
				},
				OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "slow-dj-n1", UID: types.UID("wj-s")}},
				Spec:            corev1.PodSpec{NodeName: "n1", Containers: []corev1.Container{{Name: "main"}}},
				Status:          corev1.PodStatus{Phase: corev1.PodRunning},
			})
		}()

		var out, errOut bytes.Buffer
		err := kube.StreamLogs(context.Background(), clients, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "slow"}, "ops", kube.LogOptions{
			Follow:            true,
			Prefix:            true,
			PodRunningTimeout: 2 * time.Second,
			PollInterval:      15 * time.Millisecond,
		}, &out, &errOut)
		require.NoError(t, err)
		assert.Contains(t, out.String(), "[n1/slow-dj-n1-p1] ready line\n")
	})

	t.Run("aborts immediately when broadcast fails", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{
			Name: "bad", Namespace: "ops", UID: types.UID("dj-b"),
			Status: daemonjobv1.DaemonJobStatus{State: daemonjobv1.TypeDaemonJobDegraded},
		}
		bj := &batchv1.Job{
			Name: "bad-dj", Namespace: "ops", UID: types.UID("bj-b"),
			Labels: map[string]string{controller.DaemonJobLabelDaemonJobName: "bad", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleBroadcast},
			Status: batchv1.JobStatus{
				Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded", Message: "boom"}},
			},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj, bj).Build()
		clients := &kube.Clients{Client: fc, Logs: &mapLogOpener{}}

		err := kube.StreamLogs(context.Background(), clients, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "bad"}, "ops", kube.LogOptions{
			Follow:            true,
			PodRunningTimeout: 2 * time.Second,
			PollInterval:      15 * time.Millisecond,
		}, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "broadcast Job failed")
	})
}

func TestWaitScenarios(t *testing.T) {
	t.Run("DaemonJob fail-fast on Degraded", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{
			Name: "faildj", Namespace: "ops", Generation: 3,
			Status: daemonjobv1.DaemonJobStatus{
				Conditions: []metav1.Condition{
					{Type: daemonjobv1.TypeDaemonJobDegraded, Status: metav1.ConditionTrue, ObservedGeneration: 3, Reason: "Failed", Message: "node-1 failed"},
				},
			},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj).Build()
		err := kube.Wait(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "faildj"}, "ops", kube.WaitOptions{
			FailFast:     true,
			Timeout:      1 * time.Second,
			PollInterval: 10 * time.Millisecond,
		}, &bytes.Buffer{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Degraded")
	})

	t.Run("DaemonJob fail-fast=false waits for all workers", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{Name: "allw", Namespace: "ops", UID: types.UID("dj-a"), Generation: 1}
		bj := &batchv1.Job{
			Name: "allw-dj", Namespace: "ops", UID: types.UID("bj-a"),
			Labels: map[string]string{controller.DaemonJobLabelDaemonJobName: "allw", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleBroadcast},
			Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
		}
		w1 := &batchv1.Job{
			Name: "allw-dj-n1", Namespace: "ops", UID: types.UID("w1"),
			Labels:          map[string]string{controller.DaemonJobLabelDaemonJobName: "allw", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleWorker, controller.DaemonJobLabelNode: "n1"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "allw-dj", UID: types.UID("bj-a")}},
			Status:          batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "Failed", Message: "n1 err"}}},
		}
		w2 := &batchv1.Job{
			Name: "allw-dj-n2", Namespace: "ops", UID: types.UID("w2"),
			Labels:          map[string]string{controller.DaemonJobLabelDaemonJobName: "allw", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleWorker, controller.DaemonJobLabelNode: "n2"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "allw-dj", UID: types.UID("bj-a")}},
			Status:          batchv1.JobStatus{Active: 1},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithStatusSubresource(&batchv1.Job{}).WithObjects(dj, bj, w1, w2).Build()
		errCh := make(chan error, 1)
		go func() {
			time.Sleep(40 * time.Millisecond)
			updated := &batchv1.Job{}
			if err := fc.Get(context.Background(), types.NamespacedName{Namespace: "ops", Name: "allw-dj-n2"}, updated); err != nil {
				errCh <- err
				return
			}
			updated.Status.Active = 0
			updated.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			errCh <- fc.Status().Update(context.Background(), updated)
		}()

		start := time.Now()
		err := kube.Wait(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "allw"}, "ops", kube.WaitOptions{
			FailFast:     false,
			Timeout:      2 * time.Second,
			PollInterval: 15 * time.Millisecond,
		}, &bytes.Buffer{})
		require.NoError(t, <-errCh)
		require.Error(t, err)
		assert.GreaterOrEqual(t, time.Since(start), 35*time.Millisecond)
		assert.Contains(t, err.Error(), "allw-dj-n1")
	})

	t.Run("DaemonCronJob two-stage wait with 0 nodes succeeds", func(t *testing.T) {
		dcj := &daemonjobv1.DaemonCronJob{Name: "cron", Namespace: "ops", UID: types.UID("dcj-1")}
		bj := &batchv1.Job{
			Name: "cron-run-1", Namespace: "ops", UID: types.UID("bj-c1"),
			Labels: map[string]string{controller.DaemonJobLabelDaemonCronJobName: "cron", controller.DaemonJobLabelRole: controller.DaemonJobLabelRoleBroadcast},
			Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcj, bj).Build()
		err := kube.Wait(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "cron"}, "ops", kube.WaitOptions{
			For:          kube.WaitForComplete,
			Run:          "cron-run-1",
			FailFast:     true,
			Timeout:      1 * time.Second,
			PollInterval: 10 * time.Millisecond,
		}, &bytes.Buffer{})
		require.NoError(t, err)
	})

	t.Run("DaemonCronJobSet manual run completes", func(t *testing.T) {
		dcjs := &daemonjobv1.DaemonCronJobSet{Name: "dcjs", Namespace: "ops", UID: types.UID("dcjs-1")}
		mj := &batchv1.Job{
			Name: "dcjs-n1-manual-r1", Namespace: "ops", UID: types.UID("mj-1"),
			Labels: map[string]string{
				controller.DaemonJobLabelDaemonCronJobSetName: "dcjs",
				controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
				controller.DaemonJobLabelNode:                 "n1",
				daemonjobctl.LabelManualRun:                   "r1",
			},
			Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcjs, mj).Build()
		err := kube.Wait(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJobSet, Name: "dcjs"}, "ops", kube.WaitOptions{
			Run:          "r1",
			FailFast:     true,
			Timeout:      1 * time.Second,
			PollInterval: 10 * time.Millisecond,
		}, &bytes.Buffer{})
		require.NoError(t, err)
	})

	t.Run("DaemonCronJobSet rejects broadcast-complete", func(t *testing.T) {
		_, err := kube.ResolveWaitFor(kube.KindDaemonCronJobSet, kube.WaitOptions{For: kube.WaitForBroadcastComplete, Run: "latest"})
		require.Error(t, err)
	})
}
