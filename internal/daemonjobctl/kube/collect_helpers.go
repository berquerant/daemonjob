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
	"sort"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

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
			Type: c.Type, Status: string(c.Status), ObservedGeneration: c.ObservedGeneration,
			Reason: c.Reason, Message: c.Message, LastTransitionTime: c.LastTransitionTime,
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
