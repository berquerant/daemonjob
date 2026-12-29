/*
Copyright 2026 berquerant.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/berquerant/daemonjob/test/utils"
)

var kustomizeRoot = filepath.Join(utils.Must(os.Getwd()), "kustomize")

const (
	namespace              = "daemonjob-system"
	serviceAccountName     = "daemonjob-controller-manager"
	metricsServiceName     = "daemonjob-controller-manager-metrics-service"
	metricsRoleBindingName = "daemonjob-metrics-binding"
	curlMetricsImage       = "curlimages/curl:8.24.0@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c"
)

var _ = Describe("Manager", Ordered, describeManagerSuite)

func describeManagerSuite() {
	var controllerPodName string

	SetDefaultEventuallyTimeout(2 * time.Minute)
	SetDefaultEventuallyPollingInterval(3 * time.Second)

	BeforeAll(func() {
		By("labeling the namespace to enforce the restricted security policy")
		cmd := utils.KubectlCmd("label", "--overwrite", "ns", namespace, "pod-security.kubernetes.io/enforce=restricted")
		_, err := utils.Run(cmd)
		Expect(err).NotTo(HaveOccurred(), "Failed to label namespace with restricted policy")
	})

	AfterAll(func() {
		By("cleaning up the curl pod for metrics")
		_, _ = utils.Run(utils.KubectlCmd("delete", "pod", "curl-metrics", "-n", namespace))
		By("removing manager namespace")
		_, _ = utils.Run(utils.KubectlCmd("delete", "ns", namespace))
	})

	AfterEach(func() {
		dumpDebugInfoOnFailure(controllerPodName)
	})

	Context("Manager", func() {
		It("should run successfully", func() {
			controllerPodName = waitForControllerPodRunning()
		})
		It("should ensure the metrics endpoint is serving metrics", func() {
			verifyMetricsEndpoint(controllerPodName)
		})
		Context("Main", func() {
			suite := &utils.Suite{
				Name: "Main", NamespacePrefix: "daemonjob-test", KustomizeRoot: kustomizeRoot,
			}
			suite.Testcases = append(suite.Testcases, daemonJobTestcases()...)
			suite.Run()
		})
	})
}

func dumpDebugInfoOnFailure(controllerPodName string) {
	if !CurrentSpecReport().Failed() {
		return
	}
	dumpCmd := func(title string, args ...string) {
		By(title)
		out, err := utils.Run(utils.KubectlCmd(args...))
		if err == nil {
			_, _ = fmt.Fprintf(GinkgoWriter, "%s:\n%s\n", title, out)
		} else {
			_, _ = fmt.Fprintf(GinkgoWriter, "Failed (%s): %s\n", title, err)
		}
	}
	dumpCmd("Fetching controller manager pod logs", "logs", controllerPodName, "-n", namespace)
	dumpCmd("Fetching Kubernetes events", "get", "events", "-n", namespace, "--sort-by=.lastTimestamp")
	dumpCmd("Fetching curl-metrics logs", "logs", "curl-metrics", "-n", namespace)
	dumpCmd("Fetching controller manager pod description", "describe", "pod", controllerPodName, "-n", namespace)
}

func waitForControllerPodRunning() string {
	var controllerPodName string
	By("validating that the controller-manager pod is running as expected")
	Eventually(func(g Gomega) {
		cmd := utils.KubectlCmd("get", "pods", "-l", "control-plane=controller-manager",
			"-o", "go-template={{ range .items }}{{ if not .metadata.deletionTimestamp }}{{ .metadata.name }}{{ \"\\n\" }}{{ end }}{{ end }}",
			"-n", namespace)
		podOutput, err := utils.Run(cmd)
		g.Expect(err).NotTo(HaveOccurred(), "Failed to retrieve controller-manager pod information")
		podNames := utils.GetNonEmptyLines(podOutput)
		g.Expect(podNames).To(HaveLen(1), "expected 1 controller pod running")
		controllerPodName = podNames[0]
		g.Expect(controllerPodName).To(ContainSubstring("controller-manager"))

		output, err := utils.Run(utils.KubectlCmd("get", "pods", controllerPodName, "-o", "jsonpath={.status.phase}", "-n", namespace))
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(output).To(Equal("Running"), "Incorrect controller-manager pod status")
	}).Should(Succeed())
	return controllerPodName
}

func verifyMetricsEndpoint(controllerPodName string) {
	By("creating a ClusterRoleBinding for the service account to allow access to metrics")
	_, err := utils.Run(utils.KubectlCmd("create", "clusterrolebinding", metricsRoleBindingName,
		"--clusterrole=daemonjob-metrics-reader", fmt.Sprintf("--serviceaccount=%s:%s", namespace, serviceAccountName)))
	Expect(err).NotTo(HaveOccurred(), "Failed to create ClusterRoleBinding")

	_, err = utils.Run(utils.KubectlCmd("get", "service", metricsServiceName, "-n", namespace))
	Expect(err).NotTo(HaveOccurred(), "Metrics service should exist")

	token, err := serviceAccountToken()
	Expect(err).NotTo(HaveOccurred())
	Expect(token).NotTo(BeEmpty())

	waitForMetricsReady(controllerPodName)
	runCurlMetricsPod(token)
	Eventually(func(g Gomega) {
		metricsOutput, err := getMetricsOutput()
		g.Expect(err).NotTo(HaveOccurred(), "Failed to retrieve logs from curl pod")
		g.Expect(metricsOutput).NotTo(BeEmpty())
		g.Expect(metricsOutput).To(ContainSubstring("< HTTP/1.1 200 OK"))
	}, 2*time.Minute).Should(Succeed())
}

func waitForMetricsReady(controllerPodName string) {
	Eventually(func(g Gomega) {
		output, err := utils.Run(utils.KubectlCmd("get", "pod", controllerPodName, "-n", namespace,
			"-o", "jsonpath={.status.conditions[?(@.type=='Ready')].status}"))
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(output).To(Equal("True"), "Controller pod not ready")
	}, 3*time.Minute, time.Second).Should(Succeed())

	Eventually(func(g Gomega) {
		output, err := utils.Run(utils.KubectlCmd("logs", controllerPodName, "-n", namespace))
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(output).To(ContainSubstring("Serving metrics server"), "Metrics server not yet started")
	}, 3*time.Minute, time.Second).Should(Succeed())
}

func runCurlMetricsPod(token string) {
	overrides := fmt.Sprintf(`{
		"spec": {
			"containers": [{
				"name": "curl",
				"image": "%s",
				"command": ["/bin/sh", "-c"],
				"args": [
					"for i in $(seq 1 30); do curl -v -k -H 'Authorization: Bearer %s' https://%s.%s.svc.cluster.local:8443/metrics && exit 0 || sleep 2; done; exit 1"
				],
				"securityContext": {
					"readOnlyRootFilesystem": true,
					"allowPrivilegeEscalation": false,
					"capabilities": {"drop": ["ALL"]},
					"runAsNonRoot": true,
					"runAsUser": 1000,
					"seccompProfile": {"type": "RuntimeDefault"}
				}
			}],
			"serviceAccountName": "%s"
		}
	}`, curlMetricsImage, token, metricsServiceName, namespace, serviceAccountName)
	_, err := utils.Run(utils.KubectlCmd("run", "curl-metrics", "--restart=Never", "--namespace", namespace,
		"--image="+curlMetricsImage, "--overrides", overrides))
	Expect(err).NotTo(HaveOccurred(), "Failed to create curl-metrics pod")

	Eventually(func(g Gomega) {
		output, err := utils.Run(utils.KubectlCmd("get", "pods", "curl-metrics", "-o", "jsonpath={.status.phase}", "-n", namespace))
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(output).To(Equal("Succeeded"), "curl pod in wrong status")
	}, 5*time.Minute).Should(Succeed())
}

func serviceAccountToken() (string, error) {
	const tokenRequestRawString = `{"apiVersion": "authentication.k8s.io/v1", "kind": "TokenRequest"}`
	tokenRequestFile := filepath.Join("/tmp", fmt.Sprintf("%s-token-request", serviceAccountName))
	if err := os.WriteFile(tokenRequestFile, []byte(tokenRequestRawString), os.FileMode(0o644)); err != nil {
		return "", err
	}
	var out string
	Eventually(func(g Gomega) {
		cmd := utils.KubectlCmd("create", "--raw", fmt.Sprintf("/api/v1/namespaces/%s/serviceaccounts/%s/token", namespace, serviceAccountName), "-f", tokenRequestFile)
		output, err := cmd.CombinedOutput()
		g.Expect(err).NotTo(HaveOccurred())
		var token tokenRequest
		g.Expect(json.Unmarshal(output, &token)).To(Succeed())
		out = token.Status.Token
	}).Should(Succeed())
	return out, nil
}

func getMetricsOutput() (string, error) {
	By("getting the curl-metrics logs")
	return utils.Run(utils.KubectlCmd("logs", "curl-metrics", "-n", namespace))
}

type tokenRequest struct {
	Status struct {
		Token string `json:"token"`
	} `json:"status"`
}
