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

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/spf13/cobra"
	"sigs.k8s.io/yaml"
)

func newSkeletonCmd(streams IOStreams) *cobra.Command {
	return &cobra.Command{
		Use:   "skeleton <kind>",
		Short: "Output a minimal skeleton YAML manifest for a daemonjob Custom Resource (offline)",
		Long: `Output a minimal, ready-to-edit YAML manifest for DaemonJob, DaemonCronJob, or DaemonCronJobSet.

Inputs:
  - Positional argument (required, exactly 1): <kind>
      Case-insensitive values:
        daemonjob        | dj
        daemoncronjob    | dcj
        daemoncronjobset | dcjs
  - Flags: none (help only).
  - Cluster connection: not required (kubeconfig is never loaded).

Processing:
  - Constructs a default typed CR struct with namespace "default", container "main",
    image "debian:trixie-slim", backoffLimit 0, restartPolicy Never, and (for cron kinds)
    schedule "*/5 * * * *".
  - Serializes the object to YAML via sigs.k8s.io/yaml.

Outputs:
  - stdout: Single Kubernetes Custom Resource YAML document.
  - stderr: Error message for unknown kind, invalid argument count, or marshal/write failure.

Exit Codes:
  0  Skeleton YAML written successfully.
  1  Invalid kind, wrong argument count, or I/O error.`,
		Example: `  # Generate a DaemonJob skeleton
  daemonjobctl skeleton daemonjob > my-daemonjob.yaml

  # Generate a DaemonCronJob skeleton using short alias
  daemonjobctl skeleton dcj > my-daemoncronjob.yaml

  # Generate a DaemonCronJobSet skeleton
  daemonjobctl skeleton dcjs > my-daemoncronjobset.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			kind := strings.ToLower(strings.TrimSpace(args[0]))
			var obj any
			switch kind {
			case "daemonjob", "dj":
				obj = daemonjobctl.DaemonJobSkeleton()
			case "daemoncronjob", "dcj":
				obj = daemonjobctl.DaemonCronJobSkeleton()
			case "daemoncronjobset", "dcjs":
				obj = daemonjobctl.DaemonCronJobSetSkeleton()
			default:
				return fmt.Errorf("unknown kind %q (supported: daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs)", kind)
			}

			b, err := yaml.Marshal(obj)
			if err != nil {
				return fmt.Errorf("marshal skeleton YAML: %w", err)
			}
			_, err = streams.Out.Write(b)
			return err
		},
	}
}
