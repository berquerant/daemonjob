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
	"testing"

	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseKind(t *testing.T) {
	tests := []struct {
		input string
		want  kube.ResourceKind
		ok    bool
	}{
		{"daemonjob", kube.KindDaemonJob, true},
		{"DaemonJobs", kube.KindDaemonJob, true},
		{"dj", kube.KindDaemonJob, true},
		{"DJ", kube.KindDaemonJob, true},
		{"daemoncronjob", kube.KindDaemonCronJob, true},
		{"daemoncronjobs", kube.KindDaemonCronJob, true},
		{"dcj", kube.KindDaemonCronJob, true},
		{"daemoncronjobset", kube.KindDaemonCronJobSet, true},
		{"daemoncronjobsets", kube.KindDaemonCronJobSet, true},
		{"dcjs", kube.KindDaemonCronJobSet, true},
		{"unknown", "", false},
		{"", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := kube.ParseKind(tt.input)
			if tt.ok {
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestParseResourceArgs(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		requireName bool
		want        kube.ResourceRef
		wantErr     bool
	}{
		{
			name:        "slash form",
			args:        []string{"dj/sample"},
			requireName: true,
			want:        kube.ResourceRef{Kind: kube.KindDaemonJob, Name: "sample"},
		},
		{
			name:        "two arg form",
			args:        []string{"dcj", "nightly"},
			requireName: true,
			want:        kube.ResourceRef{Kind: kube.KindDaemonCronJob, Name: "nightly"},
		},
		{
			name:        "kind only allowed",
			args:        []string{"dcjs"},
			requireName: false,
			want:        kube.ResourceRef{Kind: kube.KindDaemonCronJobSet, Name: ""},
		},
		{
			name:        "kind only rejected when name required",
			args:        []string{"dj"},
			requireName: true,
			wantErr:     true,
		},
		{
			name:        "empty name in slash form",
			args:        []string{"dj/"},
			requireName: false,
			wantErr:     true,
		},
		{
			name:        "extra arg with slash form",
			args:        []string{"dj/foo", "bar"},
			requireName: true,
			wantErr:     true,
		},
		{
			name:        "too many args",
			args:        []string{"dj", "foo", "bar"},
			requireName: false,
			wantErr:     true,
		},
		{
			name:        "empty args",
			args:        nil,
			requireName: false,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := kube.ParseResourceArgs(tt.args, tt.requireName)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
