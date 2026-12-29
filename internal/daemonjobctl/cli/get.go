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

const getLongHelp = `Connect to a Kubernetes cluster and display summary tables or relationship trees
for DaemonJob, DaemonCronJob, or DaemonCronJobSet resources (read-only).

Inputs:
  - Positional arguments:
      <kind>          List all resources of the kind in the target namespace (or all with -A).
      <kind> <name>   Inspect a single named resource.
      <kind>/<name>   Slash-separated shorthand for a single named resource.
      Supported kinds (case-insensitive):
        daemonjob | daemonjobs | dj
        daemoncronjob | daemoncronjobs | dcj
        daemoncronjobset | daemoncronjobsets | dcjs
  - Connection flags:
      --kubeconfig <path>, --context <name>, -n/--namespace <ns>, -A/--all-namespaces
  - Filtering & output flags:
      -o, --output <fmt>   table (default) | wide | tree | json | yaml
      -l, --selector <s>   Kubernetes label selector applied to CR list queries (ignored when <name> is set).
      --run <sel>          Run expansion scope for -o tree: latest (default) | all | <run-id>.
      --show-rbac          Include ServiceAccount, RoleBinding, and ClusterRoleBinding in -o tree output.

Processing:
  - Fetches the target CR(s) and correlated child resources (RBAC, broadcast CronJob/Job,
    per-node CronJobs, worker Jobs, Pods) using daemonjob labels and OwnerReferences.
  - For DaemonCronJob, correlates worker Jobs to each broadcast Job run strictly by OwnerReference UID.
  - For DaemonCronJobSet, groups manual triggered Jobs by the daemonjob.berquerant.github.io/manual-run label.
  - Resolves canonical node names as Pod.spec.nodeName -> NodeAffinity MatchFields -> node label fallback.
  - If listing ClusterRoleBindings returns 403 Forbidden, degrades gracefully to "unavailable (forbidden)".
  - Never modifies any resource in the cluster.

Outputs:
  - stdout:
      table  Summary table with worker counts (S/R/F/T = Succeeded/Running+Pending/Failed/Total).
      wide   Summary table plus NODE-SELECTOR, CONTAINERS, and IMAGES columns.
      tree   Unicode hierarchy tree showing ownership, node names, run tags, and warnings.
      json   Structured daemonjobctl view model JSON (object when <name> is given, array when listing).
      yaml   Structured daemonjobctl view model YAML (object when <name> is given, array when listing).
  - stderr: Error message for invalid arguments, unsupported output format, or API/kubeconfig failure.

Exit Codes:
  0  Output rendered successfully (including empty list results).
  1  Invalid arguments/flags, kubeconfig error, resource not found, or API failure.`

const getExamples = `  # List DaemonJobs in the current namespace
  daemonjobctl get dj

  # List DaemonCronJobSets across all namespaces with wide columns
  daemonjobctl get dcjs -A -o wide

  # Render relationship tree for a single DaemonCronJob including RBAC and all runs
  daemonjobctl get dcj/nightly -o tree --show-rbac --run all

  # Export structured view model as JSON for jq
  daemonjobctl get dj/sample -o json`

func newGetCmd(opts Options, streams IOStreams) *cobra.Command {
	var (
		conn          kube.ConnectionOptions
		allNamespaces bool
		output        string
		selector      string
		runSelector   string
		showRBAC      bool
	)
	cmd := &cobra.Command{
		Use:     "get <kind> [name]",
		Short:   "List or inspect daemonjob Custom Resources and their child relationship tree",
		Long:    getLongHelp,
		Example: getExamples,
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := kube.ParseResourceArgs(args, false)
			if err != nil {
				return err
			}
			format := strings.ToLower(strings.TrimSpace(output))
			switch format {
			case "table", "wide", "tree", formatJSON, formatYAML:
			default:
				return fmt.Errorf("unsupported output format %q (supported: table, wide, tree, json, yaml)", output)
			}
			clients, err := opts.ClientFactory(conn)
			if err != nil {
				return err
			}
			collectOpts := kube.CollectOptions{}
			var items []*kube.ResourceInspection
			if ref.Name != "" {
				item, err := kube.Inspect(cmd.Context(), clients.Client, ref, clients.DefaultNamespace, collectOpts)
				if err != nil {
					return err
				}
				items = []*kube.ResourceInspection{item}
			} else {
				items, err = kube.InspectList(cmd.Context(), clients.Client, ref.Kind, clients.DefaultNamespace, allNamespaces, selector, collectOpts)
				if err != nil {
					return err
				}
			}
			return writeGetOutput(streams, ref, items, format, allNamespaces, kube.TreeOptions{Run: runSelector, ShowRBAC: showRBAC})
		},
	}

	fs := cmd.Flags()
	addConnectionFlags(fs, &conn)
	fs.BoolVarP(&allNamespaces, "all-namespaces", "A", false, "List resources across all namespaces (ignored when <name> is specified)")
	fs.StringVarP(&output, "output", "o", "table", "Output format: table | wide | tree | json | yaml")
	fs.StringVarP(&selector, "selector", "l", "", "Label selector for filtering CR list results")
	fs.StringVar(&runSelector, "run", "latest", "Run selection for -o tree: latest | all | <run-id>")
	fs.BoolVar(&showRBAC, "show-rbac", false, "Include SA, RoleBinding, and ClusterRoleBinding in -o tree output")
	return cmd
}

func writeGetOutput(streams IOStreams, ref kube.ResourceRef, items []*kube.ResourceInspection, format string, allNamespaces bool, treeOpts kube.TreeOptions) error {
	now := time.Now()
	switch format {
	case "table":
		return kube.RenderTable(streams.Out, ref.Kind, items, allNamespaces, false, now)
	case "wide":
		return kube.RenderTable(streams.Out, ref.Kind, items, allNamespaces, true, now)
	case "tree":
		return kube.RenderTree(streams.Out, items, treeOpts, now)
	case formatJSON:
		if ref.Name != "" {
			return kube.RenderJSON(streams.Out, items[0])
		}
		return kube.RenderJSON(streams.Out, items)
	case formatYAML:
		if ref.Name != "" {
			return kube.RenderYAML(streams.Out, items[0])
		}
		return kube.RenderYAML(streams.Out, items)
	default:
		return fmt.Errorf("unsupported output format %q", format)
	}
}
