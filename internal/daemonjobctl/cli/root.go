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
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	defaultBroadcastImage  = "ghcr.io/berquerant/daemonjob/broadcast:latest"
	defaultClusterRole     = "daemonjob-broadcast-role"
	defaultNodeClusterRole = "daemonjob-broadcast-node-role"
	formatJSON             = "json"
	formatYAML             = "yaml"
)

// IOStreams abstracts standard streams for command execution and testing.
type IOStreams struct {
	In     io.Reader
	Out    io.Writer
	ErrOut io.Writer
}

// DefaultIOStreams returns streams bound to os.Stdin, os.Stdout, and os.Stderr.
func DefaultIOStreams() IOStreams {
	return IOStreams{
		In:     os.Stdin,
		Out:    os.Stdout,
		ErrOut: os.Stderr,
	}
}

// Options configures the root daemonjobctl command tree.
type Options struct {
	Streams       IOStreams
	ClientFactory kube.ClientFactory
}

// Execute runs the daemonjobctl CLI with OS signal handling and returns the process exit code.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	streams := DefaultIOStreams()
	cmd := NewRootCmd(Options{
		Streams:       streams,
		ClientFactory: kube.NewClients,
	})
	cmd.SetContext(ctx)
	if err := cmd.Execute(); err != nil {
		_, _ = fmt.Fprintf(streams.ErrOut, "Error: %v\n", err)
		return 1
	}
	return 0
}

// NewRootCmd constructs the complete daemonjobctl Cobra command tree.
func NewRootCmd(opts Options) *cobra.Command {
	streams := opts.Streams
	if streams.In == nil {
		streams.In = os.Stdin
	}
	if streams.Out == nil {
		streams.Out = os.Stdout
	}
	if streams.ErrOut == nil {
		streams.ErrOut = os.Stderr
	}
	if opts.ClientFactory == nil {
		opts.ClientFactory = kube.NewClients
	}

	root := &cobra.Command{
		Use:   "daemonjobctl",
		Short: "CLI helper for inspecting, scaffolding, simulating, and operating daemonjob resources",
		Long: `daemonjobctl is a CLI helper for daemonjob Custom Resources (DaemonJob, DaemonCronJob, DaemonCronJobSet).

This help output and each subcommand's help output (daemonjobctl help <command>) are
the single source of truth for all inputs, processing semantics, outputs, and exit codes.

Design Principles:
  - Custom Resources are strictly read-only: daemonjobctl never creates, updates,
    patches (including suspend), or deletes DaemonJob, DaemonCronJob, or DaemonCronJobSet objects.
  - Offline commands (version, skeleton, generate) never load kubeconfig or contact a cluster.
  - The only cluster write operation is manual Job creation via 'trigger' (no OwnerReferences attached).

Resource Kinds and Positional Syntax (for cluster-connected commands):
  - DaemonJob        aliases: daemonjob, daemonjobs, dj
  - DaemonCronJob    aliases: daemoncronjob, daemoncronjobs, dcj
  - DaemonCronJobSet aliases: daemoncronjobset, daemoncronjobsets, dcjs
  - Accepted forms (case-insensitive): <kind> <name> or <kind>/<name>

Shared Cluster Connection Flags (cluster-connected commands only):
  --kubeconfig string   Path to kubeconfig file (default: KUBECONFIG env or ~/.kube/config)
  --context string      Kubeconfig context name to use (default: current-context)
  -n, --namespace string  Target namespace (default: context namespace or "default")

Exit Codes:
  0  Success (or requested wait condition satisfied).
  1  Validation, kubeconfig, API, RBAC, timeout, or runtime failure.

Run 'daemonjobctl help <command>' for the complete Inputs, Processing, Outputs, and Examples of any command.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.SetIn(streams.In)
	root.SetOut(streams.Out)
	root.SetErr(streams.ErrOut)
	root.CompletionOptions.DisableDefaultCmd = false

	// Offline commands (never invoke opts.ClientFactory).
	root.AddCommand(
		newVersionCmd(streams),
		newSkeletonCmd(streams),
		newGenerateCmd(streams),
	)

	// Cluster-connected commands (read-only inspection and manual Job trigger).
	root.AddCommand(
		newGetCmd(opts, streams),
		newDescribeCmd(opts, streams),
		newLogsCmd(opts, streams),
		newWaitCmd(opts, streams),
		newTriggerCmd(opts, streams),
	)

	return root
}

// addConnectionFlags registers shared kubeconfig/context/namespace flags on a cluster-connected command.
func addConnectionFlags(fs *pflag.FlagSet, conn *kube.ConnectionOptions) {
	fs.StringVar(&conn.Kubeconfig, "kubeconfig", "", "Path to kubeconfig file (default: KUBECONFIG env or ~/.kube/config)")
	fs.StringVar(&conn.Context, "context", "", "Kubeconfig context name to use (default: current-context)")
	fs.StringVarP(&conn.Namespace, "namespace", "n", "", "Target namespace (default: context namespace or \"default\")")
}
