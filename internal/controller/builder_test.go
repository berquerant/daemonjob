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

package controller

import (
	"testing"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDaemonCronJobBroadcastArgsNilAndImmutableLabels(t *testing.T) {
	t.Run("nil metadata labels does not panic", func(t *testing.T) {
		dcj := &daemonjobv1.DaemonCronJob{
			Name:      "no-labels",
			Namespace: "default",
			Spec: daemonjobv1.DaemonCronJobSpec{
				CronJobTemplate: daemonjobv1.DaemonCronJobTemplateSpec{
					Spec: batchv1.CronJobSpec{
						Schedule: "*/5 * * * *",
					},
				},
			},
		}
		args := NewDaemonCronJobBroadcastArgs(dcj, "broadcast-role", "broadcast-node-role", "img:v1")
		cj := args.CronJob()
		assert.Equal(t, "no-labels", cj.Labels[DaemonJobLabelDaemonCronJobName])
		assert.Equal(t, DaemonJobLabelRoleBroadcast, cj.Labels[DaemonJobLabelRole])
		assert.Nil(t, dcj.Spec.CronJobTemplate.Metadata.Labels)
	})

	t.Run("non-nil metadata labels are not mutated on source CR", func(t *testing.T) {
		origLabels := map[string]string{"custom": "val"}
		dcj := &daemonjobv1.DaemonCronJob{
			Name:      "with-labels",
			Namespace: "default",
			Spec: daemonjobv1.DaemonCronJobSpec{
				CronJobTemplate: daemonjobv1.DaemonCronJobTemplateSpec{
					Metadata: daemonjobv1.DaemonCronJobTemplateMeta{
						Labels: origLabels,
					},
					Spec: batchv1.CronJobSpec{
						Schedule: "*/5 * * * *",
					},
				},
			},
		}
		args := NewDaemonCronJobBroadcastArgs(dcj, "broadcast-role", "broadcast-node-role", "img:v1")
		cj := args.CronJob()
		assert.Equal(t, "val", cj.Labels["custom"])
		assert.Equal(t, map[string]string{"custom": "val"}, origLabels)
	})
}

func TestApplyNodePinAffinity(t *testing.T) {
	t.Run("nil affinity creates single node pin term", func(t *testing.T) {
		got := ApplyNodePinAffinity(nil, "node-1")
		require.NotNil(t, got.NodeAffinity)
		require.NotNil(t, got.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution)
		terms := got.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
		require.Len(t, terms, 1)
		assert.Equal(t, []corev1.NodeSelectorRequirement{
			{
				Key:      metav1.ObjectNameField,
				Operator: corev1.NodeSelectorOpIn,
				Values:   []string{"node-1"},
			},
		}, terms[0].MatchFields)
	})

	t.Run("preserves pod anti-affinity and ANDs node pin into every existing term", func(t *testing.T) {
		orig := &corev1.Affinity{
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
		}

		got := ApplyNodePinAffinity(orig, "node-2")
		require.NotNil(t, got.PodAntiAffinity)
		require.Len(t, got.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution, 1)

		terms := got.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
		require.Len(t, terms, 2)
		for _, term := range terms {
			assert.Contains(t, term.MatchFields, corev1.NodeSelectorRequirement{
				Key:      metav1.ObjectNameField,
				Operator: corev1.NodeSelectorOpIn,
				Values:   []string{"node-2"},
			})
		}
		// Original affinity must not be mutated.
		assert.Empty(t, orig.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0].MatchFields)
	})
}
