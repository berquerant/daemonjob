# daemonjob

Provides Job CRDs for managing cluster-wide node-local workloads.

## Description

The daemonjob repository provides advanced workload management capabilities that combine the node-targeting behavior of a DaemonSet with the run-to-completion semantics of a Job.

### [DaemonJob](api/v1/daemonjob_types.go)

Executes a task once on every node by dispatching a single broadcast Job that manages per-node worker Jobs.

### [DaemonCronJob](api/v1/daemoncronjob_types.go)

Extends the DaemonJob with scheduling, periodically triggering cluster-wide executions via a dedicated CronJob controller.

### [DaemonCronJobSet](api/v1/daemoncronjobset_types.go)

A high-granularity scheduler that deploys individual CronJobs to each node, allowing for node-specific periodic tasks while maintaining standard DaemonSet-like tolerations.

## Getting Started

### Prerequisites

- direnv 2.37.1
- go version v1.27.2+
- docker version 29.4.2+
- Access to a Kubernetes v1.35.3+ cluster.

### Deploy to the cluster

#### [Using the installer](manifests/install.yaml)

```sh
kubectl apply -n daemonjob-system --server-side=true -f https://raw.githubusercontent.com/berquerant/daemonjob/refs/tags/<tag>/manifests/install.yaml
```

#### [Using Helm](charts/daemonjob)

``` sh
helm install -n daemonjob-system --create-namespace oci://ghcr.io/berquerant/daemonjob/charts/daemonjob/daemonjob
```

### Documentation

- [CRDs](docs)
- [Samples](config/samples)
- [daemonjobctl CLI](cmd/daemonjobctl/README.md)

## Development

First of all, you need to run `make init` to initialize the repository.

- `make` to genarate codes and build the manager binary.
- `make docker-build` to build the manager and broadcast images.
- `make test` to run unit tests.
- `make test-e2e` to run E2E tests.
- `make local` to create a local cluster, deploy the manager and [samples](config/samples).
- Every non-generated Go package directory must include a package-comment-only `doc.go` and a structured `README.md` explaining its contents (see [AGENTS.md](AGENTS.md)).

**NOTE:** Run `make help` for more information on all potential `make` targets

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

### Upgrade Kubernetes

The Kubernetes API libraries (`k8s.io/*`) and the Kubernetes used by tests must be upgraded together to the same version.
Renovate ignores these dependencies, so upgrade them manually.

| Target | Defined in | Rule (for Kubernetes `1.Y.Z`) |
|---|---|---|
| `k8s.io/*` modules | [go.mod](go.mod) | `v0.Y.Z` (all of them, including indirect ones such as `k8s.io/streaming`) |
| `controller-runtime` | [go.mod](go.mod) | The release line matching `k8s.io/*` `v0.Y` |
| `KUBECTL_VERSION` | [action.yml](.github/actions/setup-env/action.yml) | `v1.Y.Z` |
| `K0S_VERSION` (E2E cluster) | [action.yml](.github/actions/setup-env/action.yml) | `v1.Y.Z-k0s.N` (Docker tag; GitHub release is `v1.Y.Z+k0s.N`) |
| `CONTROLLER_GEN_VERSION` | [action.yml](.github/actions/setup-env/action.yml) | A `controller-tools` release compatible with `k8s.io/*` `v0.Y` |
| envtest (unit tests) | [hack/tool.sh](hack/tool.sh) | Derived from `k8s.io/api` as `1.Y` (patch is not pinned; the latest `1.Y.x` is used) |

1. Decide the versions: check [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime/releases), [controller-tools](https://github.com/kubernetes-sigs/controller-tools/releases) and [k0s](https://github.com/k0sproject/k0s/releases) releases, and make sure the k0s image exists (`docker manifest inspect docker.io/k0sproject/k0s:v1.Y.Z-k0s.N`).
2. Create a branch and run `./hack/update-k8s-deps.sh <k8s-version> <controller-runtime-version> [controller-tools-version] [k0s-version]`, e.g. `./hack/update-k8s-deps.sh 1.36.8 0.24.1 v0.21.0 v1.36.8-k0s.0`.
   It updates `go.mod`, `go.sum` and [action.yml](.github/actions/setup-env/action.yml).
3. Confirm that every `k8s.io/*` module in `go.mod` is `v0.Y.Z` (`go list -m all | grep -E '^k8s\.io/'`).
4. Refresh local tools: `make .env.github clean-binaries` (and reload direnv so the new `KUBECTL_VERSION` etc. are exported).
5. Regenerate assets: `make generate manifests build-installer chart docs NOTICE`.
6. Verify: `make fmt vet lint test test-e2e`.
7. Commit `go.mod`, `go.sum`, `NOTICE`, the action file and any regenerated assets.
8. If the minimum supported Kubernetes version changes, update the Prerequisites above.

### Release

1. Confirm that CI on the main branch is green.
2. Run [Create Update Version PR](https://github.com/berquerant/daemonjob/actions/workflows/update-version.yml).
3. Confirm the PR and merge it.
4. Update the local main branch to the latest.
5. `make release`.
