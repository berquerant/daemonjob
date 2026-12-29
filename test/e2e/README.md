# test/e2e

Package `e2e` contains the end-to-end (E2E) test suite for the **daemonjob** operator, validating real cluster behavior using Ginkgo and Gomega against a local K0s cluster.

## Overview

The E2E suite verifies the full operator lifecycle—controller deployment, metrics endpoint protection, broadcast Job execution, worker Job creation, node addition/removal handling, node selectors, and failure propagation—across all three Custom Resources.

## Test Coverage

| File(s) | Scope |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `e2e_suite_test.go` | Ginkgo entrypoint (`TestE2E`), `kubectl` `kuberc` isolation, and optional CertManager setup/teardown. |
| `e2e_test.go` | Controller manager health, readiness, and authenticated metrics endpoint verification. |
| `e2e_daemonjob_test.go`, `e2e_daemonjob_sample_test.go`, `e2e_daemonjob_node_selector_test.go`, `e2e_daemonjob_failjob_test.go` | `DaemonJob` end-to-end execution, node selector filtering, and failed-job status propagation. |
| `e2e_daemoncronjob_sample_test.go`, `e2e_daemoncronjob_node_selector_test.go`, `e2e_daemoncronjob_failjob_test.go` | `DaemonCronJob` scheduled broadcast execution, node selector filtering, and failure scenarios. |
| `e2e_daemoncronjobset_sample_test.go`, `e2e_daemoncronjobset_node_selector_test.go` | `DaemonCronJobSet` per-node `CronJob` creation, dynamic node scaling, and node selector filtering. |
| `e2e_daemonjobctl_test.go` | `daemonjobctl` cluster-connected CLI flows (`get`, `-o tree`, `describe`, `logs`, `wait`, `trigger`) across all three CRDs. |
| `kustomize/` | Kustomize overlays (`samples`, `node_selector`, `failjob`) applied during E2E scenarios. |

## Environment Variables

| Variable | Default | Purpose |
|---|---|---|
| `KUBECTL_KUBERC` | `false` | Disables local `kubectl` `kuberc` files for consistent test execution; set `true` to opt in. |
| `ENABLE_CERT_MANAGER` | `false` | Set `true` to install CertManager in `BeforeSuite` and clean it up in `AfterSuite`. |

## Running E2E Tests

Unit tests (`mise run test`) explicitly exclude `./test/e2e`. Run the E2E suite via the mise tasks:

```sh
mise run test-e2e       # Spawns K0s cluster, builds/loads images, deploys via kustomize, and runs ./test/e2e
mise run test-manifest  # Runs E2E against manifests/install.yaml
mise run test-chart     # Runs E2E against charts/daemonjob
```

## Related Packages

- `test/utils`: Shared `Suite` runner, `kubectl`/cluster command wrappers, and Gomega `Eventually` assertions used by these specs.
