# test/utils

Package `utils` provides shared test harnesses, Kubernetes CLI wrappers, and asynchronous Gomega assertions used by the `test/e2e` suite.

## Overview

This package encapsulates repetitive cluster operations—running `kubectl` and local cluster lifecycle scripts, managing optional CertManager installation, orchestrating multi-node scale-up/scale-down test phases, and polling Custom Resource statuses—so individual E2E specs remain declarative and concise.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `utils.go` | Command execution (`Run`, `KubectlCmd`, `ClusterCmd`), project/manifest helpers, and CertManager install/uninstall utilities. |
| `node_env.go` | Environment helpers (`IsEnvTrue`), node name queries (`NodeName`, `ListNodeNames`), and `GetJobState`. |
| `helper.go` | `Suite` and `Testcase` orchestration that applies kustomize manifests and runs ordered test phases across initial nodes, worker node addition (`AddNode`), and worker node removal (`RemoveNode`). |
| `assert.go` | Gomega `Eventually*` async assertions for `DaemonJob`, `DaemonCronJob`, `DaemonCronJobSet`, and underlying `Job` / node states. |

## Related Packages

- `test/e2e`: Consumes `Suite`, command helpers, and `Eventually*` assertions to test the operator end-to-end.
- `internal/controller`: Supplies label constants referenced by resource query helpers.
