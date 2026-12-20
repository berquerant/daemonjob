/*
Copyright 2026 berquerant.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func TestParseFlagsAndValidate(t *testing.T) {
	baseEnv := map[string]string{
		"BROADCAST_IMAGE_REPOSITORY": "ghcr.io/berquerant/daemonjob/broadcast",
		"BROADCAST_IMAGE_TAG":        "0.0.9",
		"BROADCAST_ROLE":             "daemonjob-broadcast-role",
		"BROADCAST_NODE_ROLE":        "daemonjob-broadcast-node-role",
	}
	getenvFrom := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	t.Run("valid configuration from environment variables", func(t *testing.T) {
		fs := flag.NewFlagSet("controller", flag.ContinueOnError)
		cfg, _, err := parseFlags(fs, nil, getenvFrom(baseEnv))
		require.NoError(t, err)
		_, verr := cfg.validate()
		require.NoError(t, verr)
		assert.Equal(t, "ghcr.io/berquerant/daemonjob/broadcast:0.0.9", cfg.broadcastImage())
	})

	t.Run("CLI flags override environment variables", func(t *testing.T) {
		fs := flag.NewFlagSet("controller", flag.ContinueOnError)
		args := []string{
			"--broadcast-image-tag=1.0.0",
			"--broadcast-role=custom-role",
		}
		cfg, _, err := parseFlags(fs, args, getenvFrom(baseEnv))
		require.NoError(t, err)
		_, verr := cfg.validate()
		require.NoError(t, verr)
		assert.Equal(t, "ghcr.io/berquerant/daemonjob/broadcast:1.0.0", cfg.broadcastImage())
		assert.Equal(t, "custom-role", cfg.broadcastRole)
	})

	missingCases := []struct {
		name      string
		omitKey   string
		wantErr   error
		wantInMsg string
	}{
		{
			name:      "missing broadcast image repository",
			omitKey:   "BROADCAST_IMAGE_REPOSITORY",
			wantErr:   errInvalidBroadcastImage,
			wantInMsg: "broadcast-image-repository",
		},
		{
			name:      "missing broadcast image tag",
			omitKey:   "BROADCAST_IMAGE_TAG",
			wantErr:   errInvalidBroadcastImage,
			wantInMsg: "broadcast-image-tag",
		},
		{
			name:      "missing broadcast role",
			omitKey:   "BROADCAST_ROLE",
			wantErr:   errInvalidBroadcastRole,
			wantInMsg: "broadcast-role",
		},
		{
			name:      "missing broadcast node role",
			omitKey:   "BROADCAST_NODE_ROLE",
			wantErr:   errInvalidBroadcastRole,
			wantInMsg: "broadcast-node-role",
		},
	}

	for _, tc := range missingCases {
		t.Run(tc.name, func(t *testing.T) {
			env := make(map[string]string, len(baseEnv))
			for k, v := range baseEnv {
				if k != tc.omitKey {
					env[k] = v
				}
			}
			fs := flag.NewFlagSet("controller", flag.ContinueOnError)
			cfg, _, err := parseFlags(fs, nil, getenvFrom(env))
			require.NoError(t, err)
			msg, verr := cfg.validate()
			require.ErrorIs(t, verr, tc.wantErr)
			assert.Contains(t, msg, tc.wantInMsg)
		})
	}
}

func TestNodeMetadataTransform(t *testing.T) {
	node := &corev1.Node{
		Kind:       "Node",
		APIVersion: "v1",
		Name:       "worker-1",
		Labels:     map[string]string{"role": "worker"},
		Spec: corev1.NodeSpec{
			PodCIDR: "10.244.0.0/24",
		},
		Status: corev1.NodeStatus{
			Phase: corev1.NodeRunning,
		},
	}

	got, err := nodeMetadataTransform(node)
	require.NoError(t, err)
	transformed, ok := got.(*corev1.Node)
	require.True(t, ok)
	assert.Equal(t, "worker-1", transformed.Name)
	assert.Equal(t, map[string]string{"role": "worker"}, transformed.Labels)
	assert.Empty(t, transformed.Spec.PodCIDR)
	assert.Empty(t, transformed.Status.Phase)

	other := "not-a-node"
	passthrough, err := nodeMetadataTransform(other)
	require.NoError(t, err)
	assert.Equal(t, other, passthrough)
}
