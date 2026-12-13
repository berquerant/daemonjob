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

package broadcast_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/broadcast"
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestLoadConfigFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    *broadcast.Config
		wantErr bool
	}{
		{
			name: "valid env for daemonjob",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:          "broadcast-1",
				controller.DaemonJobEnvNamespace:         "test-ns",
				controller.DaemonJobEnvDaemonJobName:     "dj-sample",
				controller.DaemonJobEnvControllerUid:     "uid-111",
				controller.DaemonJobEnvDaemonCronJobName: "",
			},
			want: &broadcast.Config{
				SelfName:      "broadcast-1",
				Namespace:     "test-ns",
				DaemonJobName: "dj-sample",
				ControllerUID: types.UID("uid-111"),
			},
			wantErr: false,
		},
		{
			name: "valid env for daemoncronjob",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:          "broadcast-2",
				controller.DaemonJobEnvNamespace:         "test-ns",
				controller.DaemonJobEnvDaemonJobName:     "",
				controller.DaemonJobEnvDaemonCronJobName: "dcj-sample",
				controller.DaemonJobEnvControllerUid:     "uid-222",
			},
			want: &broadcast.Config{
				SelfName:          "broadcast-2",
				Namespace:         "test-ns",
				DaemonCronJobName: "dcj-sample",
				ControllerUID:     types.UID("uid-222"),
			},
			wantErr: false,
		},
		{
			name: "missing namespace",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:      "broadcast-1",
				controller.DaemonJobEnvNamespace:     "",
				controller.DaemonJobEnvDaemonJobName: "dj-sample",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "missing target job and cronjob names",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:          "broadcast-1",
				controller.DaemonJobEnvNamespace:         "test-ns",
				controller.DaemonJobEnvControllerUid:     "uid-111",
				controller.DaemonJobEnvDaemonJobName:     "",
				controller.DaemonJobEnvDaemonCronJobName: "",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "missing self name",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:      "",
				controller.DaemonJobEnvNamespace:     "test-ns",
				controller.DaemonJobEnvControllerUid: "uid-111",
				controller.DaemonJobEnvDaemonJobName: "dj-sample",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "missing controller uid",
			env: map[string]string{
				controller.DaemonJobEnvSelfName:      "broadcast-1",
				controller.DaemonJobEnvNamespace:     "test-ns",
				controller.DaemonJobEnvControllerUid: "",
				controller.DaemonJobEnvDaemonJobName: "dj-sample",
			},
			want:    nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := broadcast.LoadConfigFromEnv()
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, cfg)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, cfg)
			}
		})
	}
}

func TestBuildWorkerJob(t *testing.T) {
	tests := []struct {
		name       string
		cfg        *broadcast.Config
		nodeName   string
		spec       *daemonjobv1.DaemonJobSpec
		verifyFunc func(t *testing.T, job *batchv1.Job)
	}{
		{
			name: "DaemonJob worker build with label cleaning",
			cfg: &broadcast.Config{
				SelfName:      "broadcast-job-1",
				Namespace:     "default",
				DaemonJobName: "my-daemonjob",
				ControllerUID: types.UID("uid-1234"),
			},
			nodeName: "node-1",
			spec: &daemonjobv1.DaemonJobSpec{
				JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
					Metadata: daemonjobv1.DaemonJobTemplateMeta{
						Labels: map[string]string{
							"app":                                "test",
							"controller-uid":                     "parent-uid",
							"job-name":                           "parent-job",
							"batch.kubernetes.io/controller-uid": "parent-uid",
							"batch.kubernetes.io/job-name":       "parent-job",
						},
						Annotations: map[string]string{
							"note": "sample",
						},
					},
					Spec: batchv1.JobSpec{
						Selector: &metav1.LabelSelector{
							MatchLabels: map[string]string{"app": "test"},
						},
						Template: corev1.PodTemplateSpec{
							ObjectMeta: metav1.ObjectMeta{
								Labels: map[string]string{
									"controller-uid": "parent-uid",
								},
							},
							Spec: corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Name:  "worker",
										Image: "alpine",
									},
								},
								Tolerations: []corev1.Toleration{
									{
										Key:      "custom-key",
										Operator: corev1.TolerationOpExists,
									},
								},
							},
						},
					},
				},
			},
			verifyFunc: func(t *testing.T, job *batchv1.Job) {
				assert.Equal(t, "broadcast-job-1-node-1", job.Name)
				assert.Equal(t, "default", job.Namespace)
				assert.Nil(t, job.Spec.Selector) // Selector must be nil for k8s job controller
				assert.Equal(t, "node-1", job.Labels[controller.DaemonJobLabelNode])
				assert.Equal(t, controller.DaemonJobLabelRoleWorker, job.Labels[controller.DaemonJobLabelRole])
				assert.Equal(t, "my-daemonjob", job.Labels[controller.DaemonJobLabelDaemonJobName])
				assert.Equal(t, "test", job.Labels["app"])
				assert.Equal(t, "sample", job.Annotations["note"])

				// Ensure auto-generated job labels are removed from ObjectMeta and PodTemplate
				for _, l := range []string{"controller-uid", "job-name", "batch.kubernetes.io/controller-uid", "batch.kubernetes.io/job-name"} {
					assert.NotContains(t, job.Labels, l)
					assert.NotContains(t, job.Spec.Template.Labels, l)
				}

				// Check OwnerReferences
				assert.Len(t, job.OwnerReferences, 1)
				assert.Equal(t, "broadcast-job-1", job.OwnerReferences[0].Name)
				assert.Equal(t, types.UID("uid-1234"), job.OwnerReferences[0].UID)

				// Check NodeAffinity
				affinity := job.Spec.Template.Spec.Affinity
				require.NotNil(t, affinity)
				require.NotNil(t, affinity.NodeAffinity)
				terms := affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
				require.Len(t, terms, 1)
				assert.Equal(t, metav1.ObjectNameField, terms[0].MatchFields[0].Key)
				assert.Equal(t, []string{"node-1"}, terms[0].MatchFields[0].Values)

				// Check Tolerations (6 default + 1 custom)
				tolerations := job.Spec.Template.Spec.Tolerations
				assert.Len(t, tolerations, 7)
				assert.Equal(t, "custom-key", tolerations[6].Key)
			},
		},
		{
			name: "DaemonCronJob worker build",
			cfg: &broadcast.Config{
				SelfName:          "broadcast-cron-1",
				Namespace:         "prod",
				DaemonCronJobName: "my-cronjob",
				ControllerUID:     types.UID("uid-5678"),
			},
			nodeName: "node-2",
			spec: &daemonjobv1.DaemonJobSpec{
				JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{
							Spec: corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Name:  "cron-worker",
										Image: "busybox",
									},
								},
							},
						},
					},
				},
			},
			verifyFunc: func(t *testing.T, job *batchv1.Job) {
				assert.Equal(t, "broadcast-cron-1-node-2", job.Name)
				assert.Equal(t, "prod", job.Namespace)
				assert.Equal(t, "node-2", job.Labels[controller.DaemonJobLabelNode])
				assert.Equal(t, controller.DaemonJobLabelRoleWorker, job.Labels[controller.DaemonJobLabelRole])
				assert.Equal(t, "my-cronjob", job.Labels[controller.DaemonJobLabelDaemonCronJobName])
				assert.Empty(t, job.Labels[controller.DaemonJobLabelDaemonJobName])
			},
		},
		{
			name: "DaemonJob worker build ANDs node pin with existing NodeAffinity terms",
			cfg: &broadcast.Config{
				SelfName:      "broadcast-job-2",
				Namespace:     "default",
				DaemonJobName: "my-affinity-dj",
				ControllerUID: types.UID("uid-9999"),
			},
			nodeName: "node-3",
			spec: &daemonjobv1.DaemonJobSpec{
				JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{
							Spec: corev1.PodSpec{
								Affinity: &corev1.Affinity{
									PodAntiAffinity: &corev1.PodAntiAffinity{
										RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{
											{TopologyKey: "kubernetes.io/hostname"},
										},
									},
									NodeAffinity: &corev1.NodeAffinity{
										RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
											NodeSelectorTerms: []corev1.NodeSelectorTerm{
												{
													MatchExpressions: []corev1.NodeSelectorRequirement{
														{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"a"}},
													},
												},
												{
													MatchExpressions: []corev1.NodeSelectorRequirement{
														{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"b"}},
													},
												},
											},
										},
									},
								},
								Containers: []corev1.Container{{Name: "worker", Image: "busybox"}},
							},
						},
					},
				},
			},
			verifyFunc: func(t *testing.T, job *batchv1.Job) {
				aff := job.Spec.Template.Spec.Affinity
				require.NotNil(t, aff)
				require.NotNil(t, aff.PodAntiAffinity)
				terms := aff.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
				require.Len(t, terms, 2)
				for _, term := range terms {
					assert.Contains(t, term.MatchFields, corev1.NodeSelectorRequirement{
						Key:      metav1.ObjectNameField,
						Operator: corev1.NodeSelectorOpIn,
						Values:   []string{"node-3"},
					})
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &broadcast.Runner{
				Config: tt.cfg,
			}
			job := runner.BuildWorkerJob(tt.nodeName, tt.spec)
			tt.verifyFunc(t, job)
		})
	}
}

func TestRunnerRun(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, daemonjobv1.AddToScheme(scheme))

	newBaseNodes := func() []client.Object {
		return []client.Object{
			&corev1.Node{
				Name:   "node-a",
				Labels: map[string]string{"pool": "workers"},
			},
			&corev1.Node{
				Name:   "node-b",
				Labels: map[string]string{"pool": "workers"},
			},
			&corev1.Node{
				Name:   "node-c",
				Labels: map[string]string{"pool": "other"},
			},
		}
	}

	t.Run("creates worker jobs for matching DaemonJob nodes and skips AlreadyExists", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{
			Name:      "dj-1",
			Namespace: "default",
			Spec: daemonjobv1.DaemonJobSpec{
				NodeSelector: map[string]string{"pool": "workers"},
				JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{
							Spec: corev1.PodSpec{
								RestartPolicy: corev1.RestartPolicyNever,
								Containers:    []corev1.Container{{Name: "main", Image: "busybox"}},
							},
						},
					},
				},
			},
		}
		preExisting := &batchv1.Job{
			Name:      "dj-1-dj-node-a",
			Namespace: "default",
		}
		objs := append(newBaseNodes(), dj, preExisting)
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()

		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{
				SelfName:      "dj-1-dj",
				Namespace:     "default",
				DaemonJobName: "dj-1",
				ControllerUID: types.UID("uid-1"),
			},
		}
		require.NoError(t, runner.Run(context.Background()))

		var jobs batchv1.JobList
		require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
		assert.Len(t, jobs.Items, 2)
	})

	t.Run("creates worker jobs for DaemonCronJob", func(t *testing.T) {
		dcj := &daemonjobv1.DaemonCronJob{
			Name:      "dcj-1",
			Namespace: "default",
			Spec: daemonjobv1.DaemonCronJobSpec{
				NodeSelector: map[string]string{"pool": "other"},
				CronJobTemplate: daemonjobv1.DaemonCronJobTemplateSpec{
					Spec: batchv1.CronJobSpec{
						Schedule: "* * * * *",
						JobTemplate: batchv1.JobTemplateSpec{
							Spec: batchv1.JobSpec{
								Template: corev1.PodTemplateSpec{
									Spec: corev1.PodSpec{
										RestartPolicy: corev1.RestartPolicyNever,
										Containers:    []corev1.Container{{Name: "main", Image: "busybox"}},
									},
								},
							},
						},
					},
				},
			},
		}
		objs := append(newBaseNodes(), dcj)
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()

		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{
				SelfName:          "dcj-1-dcj-12345",
				Namespace:         "default",
				DaemonCronJobName: "dcj-1",
				ControllerUID:     types.UID("uid-2"),
			},
		}
		require.NoError(t, runner.Run(context.Background()))

		var jobs batchv1.JobList
		require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
		require.Len(t, jobs.Items, 1)
		assert.Equal(t, "dcj-1-dcj-12345-node-c", jobs.Items[0].Name)
	})

	t.Run("succeeds with zero matching nodes", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{
			Name:      "dj-none",
			Namespace: "default",
			Spec: daemonjobv1.DaemonJobSpec{
				NodeSelector: map[string]string{"pool": "nonexistent"},
			},
		}
		objs := append(newBaseNodes(), dj)
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()

		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{
				SelfName:      "dj-none-dj",
				Namespace:     "default",
				DaemonJobName: "dj-none",
				ControllerUID: types.UID("uid-3"),
			},
		}
		require.NoError(t, runner.Run(context.Background()))

		var jobs batchv1.JobList
		require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
		assert.Empty(t, jobs.Items)
	})

	t.Run("returns error when DaemonJob is not found", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(scheme).Build()
		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{
				SelfName:      "dj-missing-dj",
				Namespace:     "default",
				DaemonJobName: "dj-missing",
				ControllerUID: types.UID("uid-4"),
			},
		}
		err := runner.Run(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get DaemonJob")
	})

	t.Run("returns error when DaemonCronJob is not found", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(scheme).Build()
		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{
				SelfName:          "dcj-missing-dcj",
				Namespace:         "default",
				DaemonCronJobName: "dcj-missing",
				ControllerUID:     types.UID("uid-5"),
			},
		}
		err := runner.Run(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get DaemonCronJob")
	})
}

func TestWriteTerminationLog(t *testing.T) {
	// Should not panic even when /dev/termination-log is unavailable or message exceeds 4KB.
	assert.NotPanics(t, func() {
		broadcast.WriteTerminationLog("short failure message")
		broadcast.WriteTerminationLog(strings.Repeat("x", 5000))
	})
}

func TestTruncateUTF8(t *testing.T) {
	assert.Equal(t, "hello", broadcast.TruncateUTF8("hello", 10))
	// Each Japanese rune is 3 bytes; 5 bytes must truncate cleanly to 1 rune (3 bytes).
	got := broadcast.TruncateUTF8("あいう", 5)
	assert.Equal(t, "あ", got)
	assert.True(t, utf8.ValidString(got))
	assert.LessOrEqual(t, len(got), 5)

	// Mixed ASCII + 4-byte emoji at boundary.
	got2 := broadcast.TruncateUTF8("ab🎉cd", 4)
	assert.Equal(t, "ab", got2)
	assert.True(t, utf8.ValidString(got2))
}
