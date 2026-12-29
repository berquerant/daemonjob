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

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
)

func TestConnectionOptionsResolveNamespace(t *testing.T) {
	tests := []struct {
		name     string
		opts     kube.ConnectionOptions
		ctxNS    string
		expected string
	}{
		{
			name:     "explicit flag overrides context",
			opts:     kube.ConnectionOptions{Namespace: "prod"},
			ctxNS:    "staging",
			expected: "prod",
		},
		{
			name:     "context namespace used when flag empty",
			opts:     kube.ConnectionOptions{},
			ctxNS:    "staging",
			expected: "staging",
		},
		{
			name:     "fallback to default when both empty",
			opts:     kube.ConnectionOptions{},
			ctxNS:    "",
			expected: daemonjobctl.DefaultNamespace,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.opts.ResolveNamespace(tt.ctxNS))
		})
	}
}
