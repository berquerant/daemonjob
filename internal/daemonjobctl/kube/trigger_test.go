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
	"errors"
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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestTriggerValidations(t *testing.T) {
	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).Build()

	t.Run("rejects DaemonJob", func(t *testing.T) {
		_, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "dj"}, "ops", kube.TriggerOptions{}, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
	})

	t.Run("rejects --node on DaemonCronJob", func(t *testing.T) {
		_, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "dcj"}, "ops", kube.TriggerOptions{Nodes: []string{"n1"}}, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
	})

	t.Run("rejects invalid run-id", func(t *testing.T) {
		_, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "dcj"}, "ops", kube.TriggerOptions{RunID: "INVALID_ID"}, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
	})
}

func TestTriggerDaemonCronJobAndSet(t *testing.T) {
	dcj := &daemonjobv1.DaemonCronJob{Name: "nightly", Namespace: "ops"}
	bcj := &batchv1.CronJob{
		Name:      "nightly-dcj",
		Namespace: "ops",
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobName: "nightly",
			controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleBroadcast,
		},
		Spec: batchv1.CronJobSpec{
			Schedule: "0 0 * * *",
			JobTemplate: batchv1.JobTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						controller.DaemonJobLabelDaemonCronJobName: "nightly",
						controller.DaemonJobLabelRole:              controller.DaemonJobLabelRoleBroadcast,
						"batch.kubernetes.io/controller-uid":       "strip-me",
					},
				},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							RestartPolicy: corev1.RestartPolicyNever,
							Containers:    []corev1.Container{{Name: "broadcast", Image: "img:1"}},
						},
					},
				},
			},
		},
	}

	t.Run("DaemonCronJob client dry-run omits OwnerReferences and sets manual metadata", func(t *testing.T) {
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcj, bcj).Build()
		var out bytes.Buffer
		res, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "nightly"}, "ops", kube.TriggerOptions{
			RunID:  "test-run-1",
			DryRun: "client",
		}, &out, &bytes.Buffer{})
		require.NoError(t, err)
		require.Len(t, res.Jobs, 1)
		j := res.Jobs[0]
		assert.Empty(t, j.OwnerReferences)
		assert.Equal(t, "test-run-1", j.Labels[daemonjobctl.LabelManualRun])
		assert.NotContains(t, j.Labels, "batch.kubernetes.io/controller-uid")
		assert.Equal(t, daemonjobctl.InstantiateManual, j.Annotations[daemonjobctl.AnnotationCronJobInstantiate])
		assert.Contains(t, out.String(), "kind: Job")
	})

	t.Run("DaemonCronJobSet two-stage dry-run creates zero jobs on failure", func(t *testing.T) {
		dcjs := &daemonjobv1.DaemonCronJobSet{Name: "hourly", Namespace: "ops"}
		cj1 := &batchv1.CronJob{
			Name: "hourly-n1-dcjs", Namespace: "ops",
			Labels: map[string]string{
				controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
				controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
				controller.DaemonJobLabelNode:                 "n1",
			},
			Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
		}
		cj2 := &batchv1.CronJob{
			Name: "hourly-n2-dcjs", Namespace: "ops",
			Labels: map[string]string{
				controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
				controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
				controller.DaemonJobLabelNode:                 "n2",
			},
			Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
		}
		realCreates := 0
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcjs, cj1, cj2).
			WithInterceptorFuncs(interceptor.Funcs{
				Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					var isDryRun bool
					for _, o := range opts {
						if o == client.DryRunAll {
							isDryRun = true
						}
					}
					if isDryRun && obj.GetName() == controller.BoundedResourceName(controller.MaxJobNameLength, "hourly-n2-dcjs", "manual", "r2") {
						return errors.New("admission rejected n2")
					}
					if !isDryRun {
						realCreates++
					}
					return cl.Create(ctx, obj, opts...)
				},
			}).Build()

		_, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJobSet, Name: "hourly"}, "ops", kube.TriggerOptions{
			RunID: "r2",
		}, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "admission rejected n2")
		assert.Zero(t, realCreates)
	})

	t.Run("DaemonCronJobSet create with --wait propagates manual-run label to pod template", func(t *testing.T) {
		dcjs := &daemonjobv1.DaemonCronJobSet{Name: "hourly", Namespace: "ops"}
		cj1 := &batchv1.CronJob{
			Name: "hourly-n1-dcjs", Namespace: "ops",
			Labels: map[string]string{
				controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
				controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
				controller.DaemonJobLabelNode:                 "n1",
			},
			Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
		}
		fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithStatusSubresource(&batchv1.Job{}).WithObjects(dcjs, cj1).Build()
		jobName := controller.BoundedResourceName(controller.MaxJobNameLength, "hourly-n1-dcjs", "manual", "r3")
		go func() {
			for range 50 {
				time.Sleep(15 * time.Millisecond)
				j := &batchv1.Job{}
				if err := fc.Get(context.Background(), client.ObjectKey{Namespace: "ops", Name: jobName}, j); err == nil {
					j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
					_ = fc.Status().Update(context.Background(), j)
					return
				}
			}
		}()

		var out bytes.Buffer
		res, err := kube.Trigger(context.Background(), fc, kube.ResourceRef{Kind: kube.KindDaemonCronJobSet, Name: "hourly"}, "ops", kube.TriggerOptions{
			RunID:        "r3",
			Wait:         true,
			Timeout:      2 * time.Second,
			PollInterval: 15 * time.Millisecond,
		}, &out, &bytes.Buffer{})
		require.NoError(t, err)
		require.Len(t, res.Jobs, 1)
		assert.Equal(t, "r3", res.Jobs[0].Spec.Template.Labels[daemonjobctl.LabelManualRun])
		assert.Contains(t, out.String(), "created (run-id=r3)")
	})
}
