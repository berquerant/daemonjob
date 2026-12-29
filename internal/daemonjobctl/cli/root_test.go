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

package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/berquerant/daemonjob/internal/daemonjobctl/cli"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOfflineCommandsNeverCallClientFactory(t *testing.T) {
	failFactory := func(_ kube.ConnectionOptions) (*kube.Clients, error) {
		t.Fatal("offline command must not invoke ClientFactory")
		return nil, nil
	}

	t.Run("version", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &errOut},
			ClientFactory: failFactory,
		})
		cmd.SetArgs([]string{"version"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "daemonjobctl version ")
	})

	t.Run("skeleton alias", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &errOut},
			ClientFactory: failFactory,
		})
		cmd.SetArgs([]string{"skeleton", "dj"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "kind: DaemonJob")
	})

	t.Run("generate from stdin", func(t *testing.T) {
		var skel bytes.Buffer
		skelCmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &skel, ErrOut: &bytes.Buffer{}},
			ClientFactory: failFactory,
		})
		skelCmd.SetArgs([]string{"skeleton", "daemonjob"})
		require.NoError(t, skelCmd.Execute())

		var out, errOut bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: &skel, Out: &out, ErrOut: &errOut},
			ClientFactory: failFactory,
		})
		cmd.SetArgs([]string{"generate", "--nodes", "node-1,node-2"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "kind: ServiceAccount")
		assert.Contains(t, out.String(), "# node: node-1")
	})

	t.Run("generate requires nodes", func(t *testing.T) {
		var out, errOut bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &errOut},
			ClientFactory: failFactory,
		})
		cmd.SetArgs([]string{"generate"})
		require.Error(t, cmd.Execute())
	})
}

func TestHelpContractCompleteness(t *testing.T) {
	cmd := cli.NewRootCmd(cli.Options{
		Streams: cli.IOStreams{In: strings.NewReader(""), Out: &bytes.Buffer{}, ErrOut: &bytes.Buffer{}},
	})

	requiredSections := []string{"Inputs:", "Processing:", "Outputs:", "Exit Codes:"}
	for _, sub := range cmd.Commands() {
		if sub.Name() == "help" || sub.Name() == "completion" {
			continue
		}
		t.Run(sub.Name(), func(t *testing.T) {
			for _, section := range requiredSections {
				assert.Contains(t, sub.Long, section, "command %q help must document %q", sub.Name(), section)
			}
			assert.NotEmpty(t, sub.Example, "command %q help must include usage examples", sub.Name())
		})
	}
}
