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

package e2e

import (
	"os/exec"
	"path/filepath"

	"github.com/berquerant/daemonjob/test/utils"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func daemonjobctlCmd(args ...string) *exec.Cmd {
	dir, err := utils.GetProjectDir()
	Expect(err).To(Succeed())
	return exec.Command(filepath.Join(dir, "bin", "daemonjobctl"), args...)
}

func daemonjobctlSamplesBeforeAddNode() utils.Testcase {
	return utils.Testcase{
		Name:         "DaemonJobCtl/ClusterCommands",
		KustomizeDir: "samples",
		BeforeAddNode: func(a *utils.TestcaseArgs) {
			ns := a.Namespace

			It("Should inspect, stream logs, wait, and trigger resources via daemonjobctl", func() {
				By("Building daemonjobctl binary")
				_, err := utils.Run(exec.Command("go", "build", "-o", "bin/daemonjobctl", "cmd/daemonjobctl/main.go"))
				Expect(err).To(Succeed())

				By("Waiting for DaemonJob completion via daemonjobctl wait")
				out, err := utils.Run(daemonjobctlCmd("wait", "dj/daemonjob-sample", "-n", ns, "--timeout", "2m"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("condition complete met"))

				By("Inspecting DaemonJob via get table, get -o tree, describe, and logs")
				out, err = utils.Run(daemonjobctlCmd("get", "dj", "-n", ns))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("daemonjob-sample"))

				out, err = utils.Run(daemonjobctlCmd("get", "dj/daemonjob-sample", "-n", ns, "-o", "tree", "--show-rbac"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("DaemonJob/daemonjob-sample"))
				Expect(out).To(ContainSubstring("RBAC"))

				out, err = utils.Run(daemonjobctlCmd("describe", "dj/daemonjob-sample", "-n", ns, "--verbose"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("Relationship Metadata (CR):"))
				Expect(out).To(ContainSubstring("Events:"))

				_, err = utils.Run(daemonjobctlCmd("logs", "dj/daemonjob-sample", "-n", ns))
				Expect(err).To(Succeed())

				By("Waiting for DaemonCronJob availability and triggering a manual run")
				_, err = utils.Run(daemonjobctlCmd("wait", "dcj/daemoncronjob-sample", "-n", ns, "--timeout", "2m"))
				Expect(err).To(Succeed())

				out, err = utils.Run(daemonjobctlCmd("trigger", "dcj/daemoncronjob-sample", "-n", ns, "--run-id", "e2e-dcj-1", "--wait", "--timeout", "2m"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("run-id=e2e-dcj-1"))

				out, err = utils.Run(daemonjobctlCmd("get", "dcj/daemoncronjob-sample", "-n", ns, "-o", "tree", "--run", "all"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("manual-run=e2e-dcj-1"))

				By("Waiting for DaemonCronJobSet availability and triggering a manual run")
				_, err = utils.Run(daemonjobctlCmd("wait", "dcjs/daemoncronjobset-sample", "-n", ns, "--timeout", "2m"))
				Expect(err).To(Succeed())

				out, err = utils.Run(daemonjobctlCmd("trigger", "dcjs/daemoncronjobset-sample", "-n", ns, "--run-id", "e2e-dcjs-1", "--wait", "--timeout", "2m"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("run-id=e2e-dcjs-1"))

				out, err = utils.Run(daemonjobctlCmd("describe", "dcjs/daemoncronjobset-sample", "-n", ns, "--run", "e2e-dcjs-1"))
				Expect(err).To(Succeed())
				Expect(out).To(ContainSubstring("Manual Run: e2e-dcjs-1"))

				_, err = utils.Run(daemonjobctlCmd("logs", "dcjs/daemoncronjobset-sample", "-n", ns, "--run", "e2e-dcjs-1"))
				Expect(err).To(Succeed())
			})
		},
	}
}
