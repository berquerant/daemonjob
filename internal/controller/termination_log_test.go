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

package controller_test

import (
	"testing"

	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
)

func TestCollectTerminationLogs(t *testing.T) {
	terminated := func(exitCode int32, msg string) []corev1.ContainerStatus {
		return []corev1.ContainerStatus{{
			Name:  "main",
			Image: "image",
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: exitCode, Message: msg}},
		}}
	}
	tests := []struct {
		name   string
		status *corev1.PodStatus
		want   controller.TerminationLogs
	}{
		{
			name:   "running",
			status: &corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "main", Image: "image", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}},
		},
		{
			name:   "waiting",
			status: &corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "main", Image: "image", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Message: "MESSAGE"}}}}},
		},
		{
			name:   "terminated but no message",
			status: &corev1.PodStatus{ContainerStatuses: terminated(0, "")},
			want:   controller.TerminationLogs{{Container: "main", ExitCode: 0, Kind: "Container"}},
		},
		{
			name:   "got log",
			status: &corev1.PodStatus{ContainerStatuses: terminated(1, "MESSAGE")},
			want:   controller.TerminationLogs{{Container: "main", Message: "MESSAGE", ExitCode: 1, Kind: "Container"}},
		},
		{
			name:   "got log from init container",
			status: &corev1.PodStatus{InitContainerStatuses: terminated(1, "MESSAGE")},
			want:   controller.TerminationLogs{{Container: "main", Message: "MESSAGE", ExitCode: 1, Kind: "InitContainer"}},
		},
		{
			name:   "got log from ephemeral container",
			status: &corev1.PodStatus{EphemeralContainerStatuses: terminated(1, "MESSAGE")},
			want:   controller.TerminationLogs{{Container: "main", Message: "MESSAGE", ExitCode: 1, Kind: "EphemeralContainer"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, controller.CollectTerminationLogs(tc.status))
		})
	}
}
