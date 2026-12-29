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
	"strings"
	"time"

	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/spf13/cobra"
)

const describeLongHelp = `Connect to a Kubernetes cluster and print a comprehensive diagnostic report for a single
DaemonJob, DaemonCronJob, or DaemonCronJobSet (read-only).

Inputs:
  - Positional arguments (required): <kind> <name> or <kind>/<name>.
      Supported kinds: daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs.
  - Connection flags:
      --kubeconfig <path>, --context <name>, -n/--namespace <ns>
  - Detail & output flags:
      --verbose            Expand full relationship metadata for all workers/pods (Tier 2).
      --node <list>        Comma-separated node names whose worker details are expanded.
      --run <sel>          Run selection for DaemonCronJob / DaemonCronJobSet: latest (default) | all | <run-id>.
      --all-events         Show all Normal events (default shows all Warnings + latest 10 Normal events).
      -o, --output <fmt>   text (default) | json | yaml

Processing:
  - Collects the CR, RBAC wiring (SA/RB/CRB), broadcast layer, worker Jobs/CronJobs, Pods,
    termination logs (Container/InitContainer/EphemeralContainer), cluster Node list, and
    namespace Events matching collected object UIDs.
  - Computes integrity warnings (missing RBAC, missing labels, orphan worker Jobs, stale nodes).
  - Detects truncated (>63-char) node labels and resolves canonical node names from
    Pod.spec.nodeName -> NodeAffinity MatchFields -> node label fallback.
  - Uses two-tier expansion in text mode: default shows full CR/RBAC/broadcast metadata,
    a 1-line worker summary table, and auto-expands abnormal workers only; --verbose or
    --node expands full metadata for all selected workers.
  - Degrades gracefully on 403 Forbidden for ClusterRoleBindings, Nodes, or Events.
  - Never modifies any resource in the cluster.

Outputs:
  - stdout:
      text  Ordered sections: Overview, Relationship Metadata (CR), Conditions, RBAC Wiring,
            Broadcast Layer, Runs/Workers Summary + Expanded Details, Integrity Warnings,
            Termination Logs, and Events.
      json  Full ResourceInspection JSON view model.
      yaml  Full ResourceInspection YAML view model.
  - stderr: Error message for invalid arguments/flags, resource not found, or API/kubeconfig failure.

Exit Codes:
  0  Diagnostic output rendered successfully.
  1  Invalid arguments/flags, kubeconfig error, resource not found, or API failure.`

const describeExamples = `  # Default two-tier describe (auto-expands failing/abnormal workers only)
  daemonjobctl describe dj sample

  # Expand full metadata for specific nodes and show every event
  daemonjobctl describe dcj/nightly --node worker-1,worker-2 --all-events

  # Expand every worker and serialize as YAML
  daemonjobctl describe dcjs/hourly --verbose -o yaml`

func newDescribeCmd(opts Options, streams IOStreams) *cobra.Command {
	var (
		conn        kube.ConnectionOptions
		verbose     bool
		nodes       string
		runSelector string
		allEvents   bool
		output      string
	)
	cmd := &cobra.Command{
		Use:     "describe <kind> <name>",
		Short:   "Display detailed diagnostics, relationship metadata, termination logs, and events",
		Long:    describeLongHelp,
		Example: describeExamples,
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := kube.ParseResourceArgs(args, true)
			if err != nil {
				return err
			}
			format := strings.ToLower(strings.TrimSpace(output))
			switch format {
			case "text", formatJSON, formatYAML:
			default:
				return fmt.Errorf("unsupported output format %q (supported: text, json, yaml)", output)
			}
			clients, err := opts.ClientFactory(conn)
			if err != nil {
				return err
			}
			item, err := kube.Inspect(cmd.Context(), clients.Client, ref, clients.DefaultNamespace, kube.CollectOptions{
				IncludeEvents: true, IncludeNodes: true,
			})
			if err != nil {
				return err
			}
			switch format {
			case formatJSON:
				return kube.RenderJSON(streams.Out, item)
			case formatYAML:
				return kube.RenderYAML(streams.Out, item)
			default:
				return kube.RenderDescribe(streams.Out, item, kube.DescribeOptions{
					Verbose: verbose, Nodes: splitCommaValues(nodes), Run: runSelector, AllEvents: allEvents,
				}, time.Now())
			}
		},
	}

	fs := cmd.Flags()
	addConnectionFlags(fs, &conn)
	fs.BoolVar(&verbose, "verbose", false, "Expand full relationship metadata for all workers and pods")
	fs.StringVar(&nodes, "node", "", "Comma-separated node names whose worker metadata should be expanded")
	fs.StringVar(&runSelector, "run", "latest", "Run selection: latest | all | <run-id>")
	fs.BoolVar(&allEvents, "all-events", false, "Include all Normal events instead of only the latest 10")
	fs.StringVarP(&output, "output", "o", "text", "Output format: text | json | yaml")
	return cmd
}
