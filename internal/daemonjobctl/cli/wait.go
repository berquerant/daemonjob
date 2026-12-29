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

const waitLongHelp = `Connect to a Kubernetes cluster and wait until a DaemonJob, DaemonCronJob, or
DaemonCronJobSet (or one of its runs) satisfies the requested condition (read-only).

Inputs:
  - Positional arguments (required): <kind> <name> or <kind>/<name>.
      Supported kinds: daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs.
  - Connection flags:
      --kubeconfig <path>, --context <name>, -n/--namespace <ns>
  - Condition flags:
      --for <cond>      complete | available | broadcast-complete
                        Defaults:
                          DaemonJob                        -> complete
                          DaemonCronJob / DaemonCronJobSet -> available (or complete when --run is set)
      --run <sel>       Target run for DaemonCronJob / DaemonCronJobSet: latest | next | <run-id>.
                        Required when --for=complete or --for=broadcast-complete on cron kinds.
                        Not supported for DaemonJob.
      --node <list>     Comma-separated node names to wait on (worker Job filtering).
      --fail-fast       Exit immediately when Degraded=True or any Job fails (default true).
                        When false, waits until all target Jobs reach a terminal state.
      --timeout <dur>   Maximum wait duration (default 5m; 0 disables timeout).

Processing:
  - Checks ObservedGeneration == metadata.generation before accepting CR conditions.
  - DaemonJob (--for=complete):
      Warns to stderr if spec.jobTemplate.spec.suspend is true.
      With --fail-fast=true and no --node filter, monitors CR Complete/Degraded conditions.
      With --fail-fast=false or --node, waits for broadcast completion then monitors worker Jobs directly.
  - DaemonCronJob (--for=complete):
      Two-stage wait: (1) broadcast Job completion -> (2) worker Jobs owned by that broadcast Job UID.
      Zero matching workers succeeds cleanly unless --node was explicitly specified.
  - DaemonCronJobSet (--for=complete):
      --run=<manual-run-id> tracks Jobs matching daemonjob.berquerant.github.io/manual-run.
      --run=latest tracks the latest Job on each target node CronJob.
      --run=next snapshots existing Job UIDs and waits for a new Job on each target node CronJob.
  - Never modifies any resource in the cluster.

Outputs:
  - stdout: Confirmation line when the wait condition is satisfied.
  - stderr: Suspend warnings, failure details (including Termination Logs), or timeout errors.

Exit Codes:
  0  Target condition satisfied with zero failed target Jobs.
  1  Invalid flags, resource failure (Degraded/JobFailed), no --node match, timeout, or API error.`

const waitExamples = `  # Wait for a DaemonJob to complete (fail-fast on Degraded)
  daemonjobctl wait dj sample

  # Wait until all worker Jobs finish even if one fails
  daemonjobctl wait dj/sample --fail-fast=false --timeout 10m

  # Wait for the next scheduled DaemonCronJob run to complete
  daemonjobctl wait dcj nightly --for complete --run next

  # Wait for a specific manual run of DaemonCronJobSet on one node
  daemonjobctl wait dcjs/hourly --run 20261229-120000-abcd --node node-1`

func newWaitCmd(opts Options, streams IOStreams) *cobra.Command {
	var (
		conn     kube.ConnectionOptions
		waitFor  string
		runSel   string
		nodes    string
		failFast bool
		timeout  time.Duration
	)
	cmd := &cobra.Command{
		Use:     "wait <kind> <name>",
		Short:   "Wait for a daemonjob resource or run to reach a target state",
		Long:    waitLongHelp,
		Example: waitExamples,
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
			waitOpts := kube.WaitOptions{
				For:      kube.WaitFor(strings.ToLower(strings.TrimSpace(waitFor))),
				Run:      strings.TrimSpace(runSel),
				Nodes:    splitCommaValues(nodes),
				FailFast: failFast,
				Timeout:  timeout,
			}
			effectiveFor, err := kube.ResolveWaitFor(ref.Kind, waitOpts)
			if err != nil {
				return err
			}
			if err := kube.Wait(cmd.Context(), clients.Client, ref, clients.DefaultNamespace, waitOpts, streams.ErrOut); err != nil {
				return err
			}
			_, err = fmt.Fprintf(streams.Out, "%s/%s condition %s met\n", ref.Kind, ref.Name, effectiveFor)
			return err
		},
	}

	fs := cmd.Flags()
	addConnectionFlags(fs, &conn)
	fs.StringVar(&waitFor, "for", "", "Condition to wait for: complete | available | broadcast-complete")
	fs.StringVar(&runSel, "run", "", "Run selector for DaemonCronJob / DaemonCronJobSet: latest | next | <run-id>")
	fs.StringVar(&nodes, "node", "", "Comma-separated target node names to wait on")
	fs.BoolVar(&failFast, "fail-fast", true, "Fail immediately on Degraded or Job failure instead of waiting for all workers")
	fs.DurationVar(&timeout, "timeout", kube.DefaultWaitTimeout, "Maximum wait duration (0 disables timeout)")
	return cmd
}
