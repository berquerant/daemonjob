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

package daemonjobctl_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

var updateGolden = flag.Bool("update", false, "update .golden.yaml files")

type generateTestCase struct {
	name              string
	inputRaw          []byte
	inputNodes        []string
	goldenFile        string
	expectedDirect    int
	expectedSimulated int
}

func loadGenerateTestCases(t *testing.T, nodes []string) []generateTestCase {
	t.Helper()
	rawDaemonJob, err := os.ReadFile("../../config/samples/daemonjob_v1_daemonjob.yaml")
	require.NoError(t, err)
	rawDaemonCronJob, err := os.ReadFile("../../config/samples/daemonjob_v1_daemoncronjob.yaml")
	require.NoError(t, err)
	rawDaemonCronJobSet, err := os.ReadFile("../../config/samples/daemonjob_v1_daemoncronjobset.yaml")
	require.NoError(t, err)

	skeletonDJ, err := yaml.Marshal(daemonjobctl.DaemonJobSkeleton())
	require.NoError(t, err)
	skeletonDCJ, err := yaml.Marshal(daemonjobctl.DaemonCronJobSkeleton())
	require.NoError(t, err)
	skeletonDCJS, err := yaml.Marshal(daemonjobctl.DaemonCronJobSetSkeleton())
	require.NoError(t, err)

	return []generateTestCase{
		{name: "DaemonJob", inputRaw: rawDaemonJob, inputNodes: nodes, goldenFile: "daemonjob.golden.yaml", expectedDirect: 5, expectedSimulated: 2},
		{name: "DaemonCronJob", inputRaw: rawDaemonCronJob, inputNodes: nodes, goldenFile: "daemoncronjob.golden.yaml", expectedDirect: 5, expectedSimulated: 2},
		{name: "DaemonCronJobSet", inputRaw: rawDaemonCronJobSet, inputNodes: nodes, goldenFile: "daemoncronjobset.golden.yaml", expectedDirect: 3, expectedSimulated: 0},
		{name: "Skeleton DaemonJob", inputRaw: skeletonDJ, inputNodes: nodes, goldenFile: "skeleton_daemonjob.golden.yaml", expectedDirect: 5, expectedSimulated: 2},
		{name: "Skeleton DaemonCronJob", inputRaw: skeletonDCJ, inputNodes: nodes, goldenFile: "skeleton_daemoncronjob.golden.yaml", expectedDirect: 5, expectedSimulated: 2},
		{name: "Skeleton DaemonCronJobSet", inputRaw: skeletonDCJS, inputNodes: nodes, goldenFile: "skeleton_daemoncronjobset.golden.yaml", expectedDirect: 3, expectedSimulated: 0},
		{
			name:              "PassThrough NonCustomResource",
			inputRaw:          []byte("\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: my-config\n  namespace: my-ns\ndata:\n  key: value\n"),
			inputNodes:        nodes,
			goldenFile:        "passthrough.golden.yaml",
			expectedDirect:    1,
			expectedSimulated: 0,
		},
		{
			name:              "MultiDocument With CustomResource And PassThrough",
			inputRaw:          []byte(string(rawDaemonJob) + "\n---\n" + "apiVersion: v1\nkind: Secret\nmetadata:\n  name: my-secret\n  namespace: default\ntype: Opaque\n"),
			inputNodes:        nodes,
			goldenFile:        "multidoc.golden.yaml",
			expectedDirect:    6,
			expectedSimulated: 2,
		},
	}
}

func TestGenerate(t *testing.T) {
	const (
		image    = "test-image:latest"
		role     = "test-role"
		nodeRole = "test-node-role"
	)
	for _, tt := range loadGenerateTestCases(t, []string{"node-1", "node-2"}) {
		t.Run(tt.name, func(t *testing.T) {
			res, err := daemonjobctl.Generate(tt.inputRaw, tt.inputNodes, image, role, nodeRole)
			require.NoError(t, err)
			assert.Len(t, res.Direct, tt.expectedDirect)
			assert.Len(t, res.Simulated, tt.expectedSimulated)

			var buf bytes.Buffer
			require.NoError(t, daemonjobctl.WriteYAML(&buf, res))

			goldenPath := filepath.Join("testdata", tt.goldenFile)
			if *updateGolden {
				require.NoError(t, os.WriteFile(goldenPath, buf.Bytes(), 0644))
			}
			expected, err := os.ReadFile(goldenPath)
			require.NoError(t, err, "golden file not found: %s. Run with -update to generate", goldenPath)
			assert.Equal(t, string(expected), buf.String())
		})
	}
}
