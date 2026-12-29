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
	"strings"
	"time"

	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/spf13/cobra"
)

const triggerLongHelp = `Connect to a Kubernetes cluster and manually instantiate Jobs from the CronJob(s)
managed by a DaemonCronJob or DaemonCronJobSet.

This is the only daemonjobctl command that writes to the cluster. It never modifies
the parent Custom Resource and never attaches OwnerReferences to created Jobs
(matching 'kubectl create job --from=cronjob').

Inputs:
  - Positional arguments (required): <kind> <name> or <kind>/<name>.
      Supported kinds:
        daemoncronjob | dcj
        daemoncronjobset | dcjs
      (DaemonJob is rejected because it is already one-shot.)
  - Connection flags:
      --kubeconfig <path>, --context <name>, -n/--namespace <ns>
  - Trigger flags:
      --node <list>      Comma-separated node names (DaemonCronJobSet only; rejected on DaemonCronJob).
      --run-id <id>      DNS-1123 label grouping this trigger run (auto-generated YYYYMMDD-HHMMSS-<4hex>).
      --dry-run <mode>   none (default) | client | server.
      --wait             Wait for the triggered run to complete (uses --timeout and --fail-fast).
      --timeout <dur>    Maximum wait duration when --wait is set (default 5m; 0 disables timeout).
      --fail-fast        Under --wait, fail immediately on Job failure (default true).

Processing:
  - Builds Job manifests from each target CronJob's spec.jobTemplate:
      - Clears spec.selector and auto-generated job labels.
      - Leaves metadata.ownerReferences empty.
      - Sets annotation cronjob.kubernetes.io/instantiate=manual.
      - Sets label daemonjob.berquerant.github.io/manual-run=<run-id>
        (also propagated to spec.template.metadata.labels for DaemonCronJobSet).
      - Bounds Job names to 63 characters via controller.BoundedResourceName.
  - Under --dry-run=client: prints YAML manifests locally without contacting write endpoints.
  - Under --dry-run=server or none: validates every Job via server-side dry-run first;
    if any Job fails validation, creates zero Jobs and exits non-zero.
  - Under --dry-run=none: creates validated Jobs and, when --wait is set, delegates to wait logic
    using the generated/supplied run-id.

Outputs:
  - stdout:
      --dry-run=client  Multi-document YAML of the Jobs that would be created.
      --dry-run=server  Validation line per Job with run-id.
      --dry-run=none    Creation line per Job with run-id (plus wait completion output if --wait).
  - stderr: Error message for unsupported kind/--node, invalid --run-id, dry-run/create failure,
            or wait failure/timeout.

Exit Codes:
  0  Jobs validated/created successfully (and completed if --wait is set).
  1  Invalid arguments/flags, missing CronJobs, dry-run/API failure, or --wait failure/timeout.`

const triggerExamples = `  # Trigger a DaemonCronJob immediately and wait for all workers to finish
  daemonjobctl trigger dcj nightly --wait

  # Preview manual Jobs for specific nodes of a DaemonCronJobSet without creating them
  daemonjobctl trigger dcjs/hourly --node node-1,node-2 --dry-run client

  # Validate on the server using an explicit run ID
  daemonjobctl trigger dcjs hourly --run-id hotfix-01 --dry-run server`

func newTriggerCmd(opts Options, streams IOStreams) *cobra.Command {
	var (
		conn     kube.ConnectionOptions
		nodes    string
		runID    string
		dryRun   string
		waitFlag bool
		timeout  time.Duration
		failFast bool
	)
	cmd := &cobra.Command{
		Use:     "trigger <daemoncronjob|daemoncronjobset> <name>",
		Short:   "Manually create Jobs from a DaemonCronJob or DaemonCronJobSet CronJob template",
		Long:    triggerLongHelp,
		Example: triggerExamples,
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := kube.ParseResourceArgs(args, true)
			if err != nil {
				return err
			}
			clients, err := opts.ClientFactory(conn)
			if err != nil {
				return err
			}
			_, err = kube.Trigger(cmd.Context(), clients.Client, ref, clients.DefaultNamespace, kube.TriggerOptions{
				Nodes: splitCommaValues(nodes), RunID: strings.TrimSpace(runID),
				DryRun: dryRun, Wait: waitFlag, Timeout: timeout, FailFast: failFast,
			}, streams.Out, streams.ErrOut)
			return err
		},
	}

	fs := cmd.Flags()
	addConnectionFlags(fs, &conn)
	fs.StringVar(&nodes, "node", "", "Comma-separated target node names (DaemonCronJobSet only)")
	fs.StringVar(&runID, "run-id", "", "DNS-1123 manual run identifier (auto-generated when omitted)")
	fs.StringVar(&dryRun, "dry-run", "none", "Dry-run mode: none | client | server")
	fs.BoolVar(&waitFlag, "wait", false, "Wait for the triggered run to complete")
	fs.DurationVar(&timeout, "timeout", kube.DefaultWaitTimeout, "Maximum wait duration when --wait is set (0 disables timeout)")
	fs.BoolVar(&failFast, "fail-fast", true, "Under --wait, fail immediately on Job failure")
	return cmd
}
