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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestWaitAndLogsCLI(t *testing.T) {
	dj := &daemonjobv1.DaemonJob{
		Name: "done", Namespace: "ops", Generation: 1,
		Status: daemonjobv1.DaemonJobStatus{
			Conditions: []metav1.Condition{
				{Type: daemonjobv1.TypeDaemonJobComplete, Status: metav1.ConditionTrue, ObservedGeneration: 1},
			},
		},
	}
	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dj).Build()
	factory := func(conn kube.ConnectionOptions) (*kube.Clients, error) {
		return &kube.Clients{Client: fc, DefaultNamespace: conn.ResolveNamespace("ops")}, nil
	}

	t.Run("wait succeeds when complete", func(t *testing.T) {
		var out bytes.Buffer
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"wait", "dj/done", "--timeout", "1s"})
		require.NoError(t, cmd.Execute())
		assert.Contains(t, out.String(), "DaemonJob/done condition complete met")
	})

	t.Run("logs rejects invalid since duration", func(t *testing.T) {
		cmd := cli.NewRootCmd(cli.Options{
			Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &bytes.Buffer{}, ErrOut: &bytes.Buffer{}},
			ClientFactory: factory,
		})
		cmd.SetArgs([]string{"logs", "dj/done", "--since", "notaduration"})
		require.Error(t, cmd.Execute())
	})
}
