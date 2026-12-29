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

func newLogsCmd(opts Options, streams IOStreams) *cobra.Command {
	var (
		conn              kube.ConnectionOptions
		follow            bool
		role              string
		nodes             string
		runSelector       string
		allRuns           bool
		container         string
		allContainers     bool
		previous          bool
		tailLines         int64
		sinceStr          string
		timestamps        bool
		prefix            bool
		maxLogRequests    int
		podRunningTimeout time.Duration
	)

	cmd := &cobra.Command{
		Use:   "logs <kind> <name>",
		Short: "Fetch or follow aggregated logs from pods belonging to a daemonjob resource",
		Long: `Connect to a Kubernetes cluster and fetch or follow logs from worker and/or broadcast
Pods associated with a DaemonJob, DaemonCronJob, or DaemonCronJobSet (read-only).

Inputs:
  - Positional arguments (required): <kind> <name> or <kind>/<name>.
      Supported kinds: daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs.
  - Connection flags:
      --kubeconfig <path>, --context <name>, -n/--namespace <ns>
  - Selection & streaming flags:
      -f, --follow                 Stream logs until all matched containers reach EOF (kubectl logs -f semantics).
      --role <role>                Target pod role: worker (default) | broadcast | all.
      --node <list>                Comma-separated node names to include (worker pods only).
      --run <sel>                  Run selector for DaemonCronJob / DaemonCronJobSet: latest (default) | <run-id>.
      --all-runs                   Include logs from all historical runs (mutually exclusive with explicit --run).
      -c, --container <name>       Target a single container name.
      --all-containers             Include all init and app containers (mutually exclusive with --container).
      --previous                   Print logs from the previous terminated container instance.
      --tail <n>                   Lines from the end to display (-1 for all).
      --since <duration>           Only return logs newer than relative duration (e.g. 10m, 1h).
      --timestamps                 Include RFC3339 timestamps on each log line.
      --prefix                     Prepend [<node>/<pod>] (or [<node>/<pod>/<container>]) prefix (default true).
      --max-log-requests <n>       Maximum concurrent log streams (default 20).
      --pod-running-timeout <dur>  Under --follow, max time to wait for missing/pending pods to start (default 20s).

Processing:
  - Resolves target Pods via the same relationship graph as 'get'/'describe'
    (OwnerReferences UID matching for DaemonCronJob; manual-run labels for DaemonCronJobSet).
  - Under --follow, waits up to --pod-running-timeout if no pods exist yet (e.g. broadcast still running)
    or pods are Pending/ContainerCreating; aborts immediately if the broadcast Job fails.
  - Enforces --max-log-requests before opening streams.
  - Reads lines with bufio.Reader (no 64KB line limit) and synchronizes prefixed writes across goroutines.
  - Non-follow skips Pending pods with a warning to stderr.

Outputs:
  - stdout: Aggregated log lines (with [<node>/<pod>] or [broadcast/<pod>] prefixes unless --prefix=false).
  - stderr: Warnings for skipped pending pods, or error messages for timeouts/failures/invalid flags.

Exit Codes:
  0  All opened log streams finished cleanly (or zero runnable pods in non-follow mode).
  1  Invalid arguments/flags, exceeded --max-log-requests, --pod-running-timeout expired,
     broadcast Job failed during startup wait, or API/stream error.`,
		Example: `  # Fetch latest worker logs for a DaemonJob
  daemonjobctl logs dj sample

  # Follow worker logs immediately after creation (waits for broadcast -> worker pods)
  daemonjobctl logs dj/sample -f --pod-running-timeout 60s

  # Inspect both broadcast and worker logs for a specific DaemonCronJob run
  daemonjobctl logs dcj nightly --role all --run nightly-run-123

  # Filter to two nodes with last 50 lines and timestamps
  daemonjobctl logs dcjs/hourly --node node-1,node-2 --tail 50 --timestamps`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := kube.ParseResourceArgs(args, true)
			if err != nil {
				return err
			}
			var since time.Duration
			if strings.TrimSpace(sinceStr) != "" {
				since, err = time.ParseDuration(sinceStr)
				if err != nil {
					return fmt.Errorf("invalid --since duration %q: %w", sinceStr, err)
				}
			}

			clients, err := opts.ClientFactory(conn)
			if err != nil {
				return err
			}
			return kube.StreamLogs(cmd.Context(), clients, ref, clients.DefaultNamespace, kube.LogOptions{
				Role:              strings.ToLower(strings.TrimSpace(role)),
				Nodes:             splitCommaValues(nodes),
				Run:               strings.TrimSpace(runSelector),
				AllRuns:           allRuns,
				Container:         strings.TrimSpace(container),
				AllContainers:     allContainers,
				Follow:            follow,
				Previous:          previous,
				TailLines:         tailLines,
				Since:             since,
				Timestamps:        timestamps,
				Prefix:            prefix,
				MaxLogRequests:    maxLogRequests,
				PodRunningTimeout: podRunningTimeout,
			}, streams.Out, streams.ErrOut)
		},
	}

	fs := cmd.Flags()
	addConnectionFlags(fs, &conn)
	fs.BoolVarP(&follow, "follow", "f", false, "Follow log streams until EOF (kubectl logs -f semantics)")
	fs.StringVar(&role, "role", "worker", "Target pod role: worker | broadcast | all")
	fs.StringVar(&nodes, "node", "", "Comma-separated target node names")
	fs.StringVar(&runSelector, "run", "", "Run selector for DaemonCronJob / DaemonCronJobSet: latest | <run-id>")
	fs.BoolVar(&allRuns, "all-runs", false, "Include logs from all historical runs")
	fs.StringVarP(&container, "container", "c", "", "Target container name")
	fs.BoolVar(&allContainers, "all-containers", false, "Include all init and app containers")
	fs.BoolVar(&previous, "previous", false, "Print logs for the previous terminated container instance")
	fs.Int64Var(&tailLines, "tail", -1, "Number of lines from the end to display (-1 for all)")
	fs.StringVar(&sinceStr, "since", "", "Only return logs newer than a relative duration (e.g. 5m, 1h)")
	fs.BoolVar(&timestamps, "timestamps", false, "Include RFC3339 timestamps on each log line")
	fs.BoolVar(&prefix, "prefix", true, "Prepend [<node>/<pod>] prefix to each output line")
	fs.IntVar(&maxLogRequests, "max-log-requests", kube.DefaultMaxLogRequests, "Maximum concurrent pod log streams")
	fs.DurationVar(&podRunningTimeout, "pod-running-timeout", kube.DefaultPodRunningTimeout, "Max time to wait for missing/pending pods to start under --follow")
	return cmd
}
