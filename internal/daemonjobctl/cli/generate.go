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

package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/spf13/cobra"
)

func newGenerateCmd(streams IOStreams) *cobra.Command {
	var (
		file     string
		nodes    string
		image    string
		role     string
		nodeRole string
	)

	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Simulate Kubernetes manifests created by daemonjob for a given node list (offline)",
		Long: `Decode single- or multi-document YAML/JSON manifests and preview the Kubernetes resources
that daemonjob controllers and the broadcast container would create for the supplied node names.

This output is for preview and simulation purposes only (e.g. CI review, static analysis, dry-run).
It does not guarantee runtime cluster behavior, and runtime-assigned fields such as controller UID
use placeholder values.

Inputs:
  - Positional arguments: none.
  - Manifest input source:
      -f, --file <path>   Read YAML/JSON stream from file; reads from stdin when omitted.
  - Required flag:
      --nodes <list>      Comma-separated target node names (at least one non-empty name).
  - Optional broadcast configuration flags (used for DaemonJob and DaemonCronJob only):
      --broadcast-image <image>    Broadcast container image.
      --broadcast-role <name>      ClusterRole bound via namespace-scoped RoleBinding.
      --broadcast-node-role <name> ClusterRole bound via ClusterRoleBinding for node reads.
  - Cluster connection: not required (kubeconfig is never loaded).

Processing:
  - Splits and decodes each YAML/JSON document in the input stream (empty documents skipped).
  - Defaults missing metadata.namespace on daemonjob CRs to "default".
  - DaemonJob / DaemonCronJob: reuses internal/controller and internal/broadcast builders to emit
    the source CR, ServiceAccount, RoleBinding, ClusterRoleBinding, and broadcast Job/CronJob as
    direct documents, plus per-node worker Jobs (with placeholder ownerReference.uid) as simulated.
  - DaemonCronJobSet: emits the source CR and all per-node CronJobs directly (no broadcast layer).
  - Non-daemonjob Kubernetes objects (e.g. ConfigMap, Secret): passed through unchanged.

Outputs:
  - stdout: Valid multi-document YAML stream prefixed with a simulation disclaimer header:
      - Direct resources are separated by "---" with a short descriptive comment.
      - Simulated worker Jobs (DaemonJob/DaemonCronJob) are emitted as "# "-prefixed YAML comments.
  - stderr: Error message for missing/empty --nodes, unreadable input, decode errors, or I/O errors.

Exit Codes:
  0  Manifest stream written successfully.
  1  Invalid flags, input read/parse error, or I/O error.`,
		Example: `  # Preview resources from a file for three nodes
  daemonjobctl generate -f config/samples/daemonjob_v1_daemonjob.yaml --nodes node-1,node-2,node-3

  # Pipe directly from skeleton
  daemonjobctl skeleton daemonjob | daemonjobctl generate --nodes worker-1,worker-2

  # Override broadcast image and role names
  daemonjobctl generate -f dj.yaml --nodes n1,n2 --broadcast-image example.com/broadcast:v1 --broadcast-role custom-role`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			nodeList := splitCommaValues(nodes)
			if len(nodeList) == 0 {
				return fmt.Errorf("--nodes is required and must contain at least one non-empty node name")
			}

			var (
				raw []byte
				err error
			)
			if file != "" {
				raw, err = os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("read input file %q: %w", file, err)
				}
			} else {
				raw, err = io.ReadAll(streams.In)
				if err != nil {
					return fmt.Errorf("read stdin: %w", err)
				}
			}

			result, err := daemonjobctl.Generate(raw, nodeList, image, role, nodeRole)
			if err != nil {
				return fmt.Errorf("generate manifests: %w", err)
			}
			return daemonjobctl.WriteYAML(streams.Out, result)
		},
	}

	fs := cmd.Flags()
	fs.StringVarP(&file, "file", "f", "", "Input manifest YAML/JSON file path (reads from stdin if omitted)")
	fs.StringVar(&nodes, "nodes", "", "Comma-separated list of target node names (required)")
	fs.StringVar(&image, "broadcast-image", defaultBroadcastImage, "Broadcast container image for DaemonJob/DaemonCronJob")
	fs.StringVar(&role, "broadcast-role", defaultClusterRole, "ClusterRole name bound via RoleBinding for DaemonJob/DaemonCronJob")
	fs.StringVar(&nodeRole, "broadcast-node-role", defaultNodeClusterRole, "ClusterRole name bound via ClusterRoleBinding for node read access")

	return cmd
}

func splitCommaValues(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
