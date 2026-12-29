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
	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/cli"
	"github.com/berquerant/daemonjob/internal/daemonjobctl/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestTriggerCLI(t *testing.T) {
	dcjs := &daemonjobv1.DaemonCronJobSet{Name: "hourly", Namespace: "ops"}
	cj := &batchv1.CronJob{
		Name: "hourly-n1-dcjs", Namespace: "ops",
		Labels: map[string]string{
			controller.DaemonJobLabelDaemonCronJobSetName: "hourly",
			controller.DaemonJobLabelRole:                 controller.DaemonJobLabelRoleWorker,
			controller.DaemonJobLabelNode:                 "n1",
		},
		Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
	}
	fc := fake.NewClientBuilder().WithScheme(kube.NewScheme()).WithObjects(dcjs, cj).Build()
	factory := func(conn kube.ConnectionOptions) (*kube.Clients, error) {
		return &kube.Clients{Client: fc, DefaultNamespace: conn.ResolveNamespace("ops")}, nil
	}

	var out bytes.Buffer
	cmd := cli.NewRootCmd(cli.Options{
		Streams:       cli.IOStreams{In: strings.NewReader(""), Out: &out, ErrOut: &bytes.Buffer{}},
		ClientFactory: factory,
	})
	cmd.SetArgs([]string{"trigger", "dcjs/hourly", "--run-id", "manual-cli-1", "--dry-run", "client"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "daemonjob.berquerant.github.io/manual-run: manual-cli-1")
	assert.Contains(t, out.String(), "cronjob.kubernetes.io/instantiate: manual")
}
