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

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	"github.com/spf13/cobra"
)

func newVersionCmd(streams IOStreams) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print daemonjobctl version and Go runtime information (offline)",
		Long: `Print daemonjobctl build version and Go runtime version without connecting to a cluster.

Inputs:
  - Positional arguments: none.
  - Flags: none (help only).
  - Cluster connection: not required (kubeconfig is never loaded).

Processing:
  - Reads the build-time injected Version string (defaults to "dev" when uninjected)
    and the Go runtime version via runtime.Version().

Outputs:
  - stdout: One line formatted as: "daemonjobctl version <version> (<go-version>)".
  - stderr: Error message only if writing to stdout fails.

Exit Codes:
  0  Version string written successfully.
  1  Unexpected argument or I/O error.`,
		Example: `  # Print version information
  daemonjobctl version`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(streams.Out, daemonjobctl.GetVersion().String())
			return err
		},
	}
}
