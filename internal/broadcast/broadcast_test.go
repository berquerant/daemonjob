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
	"k8s.io/apimachinery/pkg/types"
)

type envConfigTestCase struct {
	name    string
	env     map[string]string
	want    *broadcast.Config
	wantErr bool
}

func envConfigCases() []envConfigTestCase {
	return []envConfigTestCase{
		{
			name: "valid env for daemonjob",
			env: map[string]string{
				controller.DaemonJobEnvSelfName: "broadcast-1", controller.DaemonJobEnvNamespace: "test-ns",
				controller.DaemonJobEnvDaemonJobName: "dj-sample", controller.DaemonJobEnvControllerUid: "uid-111",
				controller.DaemonJobEnvDaemonCronJobName: "",
			},
			want: &broadcast.Config{SelfName: "broadcast-1", Namespace: "test-ns", DaemonJobName: "dj-sample", ControllerUID: types.UID("uid-111")},
		},
		{
			name: "valid env for daemoncronjob",
			env: map[string]string{
				controller.DaemonJobEnvSelfName: "broadcast-2", controller.DaemonJobEnvNamespace: "test-ns",
				controller.DaemonJobEnvDaemonJobName: "", controller.DaemonJobEnvDaemonCronJobName: "dcj-sample",
				controller.DaemonJobEnvControllerUid: "uid-222",
			},
			want: &broadcast.Config{SelfName: "broadcast-2", Namespace: "test-ns", DaemonCronJobName: "dcj-sample", ControllerUID: types.UID("uid-222")},
		},
		{
			name:    "missing namespace",
			env:     map[string]string{controller.DaemonJobEnvSelfName: "broadcast-1", controller.DaemonJobEnvNamespace: "", controller.DaemonJobEnvDaemonJobName: "dj-sample"},
			wantErr: true,
		},
		{
			name: "missing target job and cronjob names",
			env: map[string]string{
				controller.DaemonJobEnvSelfName: "broadcast-1", controller.DaemonJobEnvNamespace: "test-ns",
				controller.DaemonJobEnvControllerUid: "uid-111", controller.DaemonJobEnvDaemonJobName: "",
				controller.DaemonJobEnvDaemonCronJobName: "",
			},
			wantErr: true,
		},
		{
			name:    "missing self name",
			env:     map[string]string{controller.DaemonJobEnvSelfName: "", controller.DaemonJobEnvNamespace: "test-ns", controller.DaemonJobEnvControllerUid: "uid-111", controller.DaemonJobEnvDaemonJobName: "dj-sample"},
			wantErr: true,
		},
		{
			name:    "missing controller uid",
			env:     map[string]string{controller.DaemonJobEnvSelfName: "broadcast-1", controller.DaemonJobEnvNamespace: "test-ns", controller.DaemonJobEnvControllerUid: "", controller.DaemonJobEnvDaemonJobName: "dj-sample"},
			wantErr: true,
		},
	}
}

func TestLoadConfigFromEnv(t *testing.T) {
	for _, tt := range envConfigCases() {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg, err := broadcast.LoadConfigFromEnv()
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, cfg)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg)
		})
	}
}

func TestBuildWorkerJobDaemonJobLabelCleaning(t *testing.T) {
	cfg := &broadcast.Config{SelfName: "broadcast-job-1", Namespace: "default", DaemonJobName: "my-daemonjob", ControllerUID: types.UID("uid-1234")}
	spec := &daemonjobv1.DaemonJobSpec{
		JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
			Metadata: daemonjobv1.DaemonJobTemplateMeta{
				Labels: map[string]string{
					"app": "test", "controller-uid": "parent-uid", "job-name": "parent-job",
					"batch.kubernetes.io/controller-uid": "parent-uid", "batch.kubernetes.io/job-name": "parent-job",
				},
				Annotations: map[string]string{"note": "sample"},
			},
			Spec: batchv1.JobSpec{
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "test"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"controller-uid": "parent-uid"}},
					Spec: corev1.PodSpec{
						Containers:  []corev1.Container{{Name: "worker", Image: "alpine"}},
						Tolerations: []corev1.Toleration{{Key: "custom-key", Operator: corev1.TolerationOpExists}},
					},
				},
			},
		},
	}

	job := (&broadcast.Runner{Config: cfg}).BuildWorkerJob("node-1", spec)
	assert.Equal(t, "broadcast-job-1-node-1", job.Name)
	assert.Equal(t, "default", job.Namespace)
	assert.Nil(t, job.Spec.Selector)
	assert.Equal(t, "node-1", job.Labels[controller.DaemonJobLabelNode])
	assert.Equal(t, controller.DaemonJobLabelRoleWorker, job.Labels[controller.DaemonJobLabelRole])
	assert.Equal(t, "my-daemonjob", job.Labels[controller.DaemonJobLabelDaemonJobName])
	assert.Equal(t, "test", job.Labels["app"])
	assert.Equal(t, "sample", job.Annotations["note"])
	for _, l := range []string{"controller-uid", "job-name", "batch.kubernetes.io/controller-uid", "batch.kubernetes.io/job-name"} {
		assert.NotContains(t, job.Labels, l)
		assert.NotContains(t, job.Spec.Template.Labels, l)
	}
	assert.Len(t, job.OwnerReferences, 1)
	assert.Equal(t, "broadcast-job-1", job.OwnerReferences[0].Name)
	assert.Equal(t, types.UID("uid-1234"), job.OwnerReferences[0].UID)
	terms := job.Spec.Template.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	require.Len(t, terms, 1)
	assert.Equal(t, []string{"node-1"}, terms[0].MatchFields[0].Values)
	assert.Len(t, job.Spec.Template.Spec.Tolerations, 7)
	assert.Equal(t, "custom-key", job.Spec.Template.Spec.Tolerations[6].Key)
}

func TestBuildWorkerJobDaemonCronJob(t *testing.T) {
	cfg := &broadcast.Config{SelfName: "broadcast-cron-1", Namespace: "prod", DaemonCronJobName: "my-cronjob", ControllerUID: types.UID("uid-5678")}
	spec := &daemonjobv1.DaemonJobSpec{
		JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "cron-worker", Image: "busybox"}},
			}}},
		},
	}
	job := (&broadcast.Runner{Config: cfg}).BuildWorkerJob("node-2", spec)
	assert.Equal(t, "broadcast-cron-1-node-2", job.Name)
	assert.Equal(t, "prod", job.Namespace)
	assert.Equal(t, "node-2", job.Labels[controller.DaemonJobLabelNode])
	assert.Equal(t, controller.DaemonJobLabelRoleWorker, job.Labels[controller.DaemonJobLabelRole])
	assert.Equal(t, "my-cronjob", job.Labels[controller.DaemonJobLabelDaemonCronJobName])
	assert.Empty(t, job.Labels[controller.DaemonJobLabelDaemonJobName])
}

func TestBuildWorkerJobNodePinAffinityAND(t *testing.T) {
	cfg := &broadcast.Config{SelfName: "broadcast-job-2", Namespace: "default", DaemonJobName: "my-affinity-dj", ControllerUID: types.UID("uid-9999")}
	spec := &daemonjobv1.DaemonJobSpec{
		JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				Affinity: &corev1.Affinity{
					PodAntiAffinity: &corev1.PodAntiAffinity{
						RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{{TopologyKey: "kubernetes.io/hostname"}},
					},
					NodeAffinity: &corev1.NodeAffinity{
						RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
							NodeSelectorTerms: []corev1.NodeSelectorTerm{
								{MatchExpressions: []corev1.NodeSelectorRequirement{{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"a"}}}},
								{MatchExpressions: []corev1.NodeSelectorRequirement{{Key: "zone", Operator: corev1.NodeSelectorOpIn, Values: []string{"b"}}}},
							},
						},
					},
				},
				Containers: []corev1.Container{{Name: "worker", Image: "busybox"}},
			}}},
		},
	}
	job := (&broadcast.Runner{Config: cfg}).BuildWorkerJob("node-3", spec)
	aff := job.Spec.Template.Spec.Affinity
	require.NotNil(t, aff)
	require.NotNil(t, aff.PodAntiAffinity)
	terms := aff.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	require.Len(t, terms, 2)
	for _, term := range terms {
		assert.Contains(t, term.MatchFields, corev1.NodeSelectorRequirement{
			Key: metav1.ObjectNameField, Operator: corev1.NodeSelectorOpIn, Values: []string{"node-3"},
		})
	}
}

func TestWriteTerminationLog(t *testing.T) {
	assert.NotPanics(t, func() {
		broadcast.WriteTerminationLog("short failure message")
		broadcast.WriteTerminationLog(strings.Repeat("x", 5000))
	})
}

func TestTruncateUTF8(t *testing.T) {
	assert.Equal(t, "hello", broadcast.TruncateUTF8("hello", 10))
	got := broadcast.TruncateUTF8("あいう", 5)
	assert.Equal(t, "あ", got)
	assert.True(t, utf8.ValidString(got))
	assert.LessOrEqual(t, len(got), 5)
	got2 := broadcast.TruncateUTF8("ab🎉cd", 4)
	assert.Equal(t, "ab", got2)
	assert.True(t, utf8.ValidString(got2))
}
