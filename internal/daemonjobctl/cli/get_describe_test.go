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

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/cli"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestGetAndDescribeCommands(t *testing.T) {
	dj := &daemonjobv1.DaemonJob{
		Name:      "demo",
		Namespace: "ops",
		Status: daemonjobv1.DaemonJobStatus{
			State: daemonjobv1.TypeDaemonJobComplete,
		},
	}
	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj).Build()
	factory := func(conn kube.ConnectionOptions) (*kube.Clients, error) {
		return &kube.Clients{
			Client:           fc,
			DefaultNamespace: conn.ResolveNamespace("ops"),
		}, nil
	}

	t.Run("get table", func(t *testing.T) {
		var out bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"get", "dj"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "demo")
		assert.Contains(t, out.String(), "Complete")
	})

	t.Run("get tree", func(t *testing.T) {
		var out bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"get", "dj/demo", "-o", "tree", "--show-rbac"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "DaemonJob/demo")
		assert.Contains(t, out.String(), "RBAC")
	})

	t.Run("describe text", func(t *testing.T) {
		var out bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"describe", "dj", "demo"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "Relationship Metadata (CR):")
		assert.Contains(t, out.String(), "Termination Logs:")
		assert.Contains(t, out.String(), "Events:")
	})

	t.Run("get invalid format", func(t *testing.T) {
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &bytes.Buffer{}, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"get", "dj", "-o", "xml"})
		require.Error(t, cmd.Execute())
	})
}
