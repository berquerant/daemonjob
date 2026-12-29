# daemonjob

Provides Job CRDs for managing cluster-wide node-local workloads.

## Description

The daemonjob repository provides advanced workload management capabilities that combine the node-targeting behavior of a DaemonSet with the run-to-completion semantics of a Job.

### [DaemonJob](api/v1/daemonjob_types.go) (`dj`)

Executes a task once on every node by dispatching a single broadcast Job that manages per-node worker Jobs.

### [DaemonCronJob](api/v1/daemoncronjob_types.go) (`dcj`)

Extends the DaemonJob with scheduling, periodically triggering cluster-wide executions via a dedicated CronJob controller.

### [DaemonCronJobSet](api/v1/daemoncronjobset_types.go) (`dcjs`)

A high-granularity scheduler that deploys individual CronJobs to each node, allowing for node-specific periodic tasks while maintaining standard DaemonSet-like tolerations.

## Getting Started

### Prerequisites

- [mise](https://mise.jdx.dev/) (installs Go and all development tools defined in [mise.toml](mise.toml))
- docker version 29.4.2+
- Access to a Kubernetes v1.35.3+ cluster.

### Deploy to the cluster

#### [Using the installer](manifests/install.yaml)

```sh
kubectl apply -n daemonjob-system --server-side=true -f https://raw.githubusercontent.com/berquerant/daemonjob/refs/tags/<tag>/manifests/install.yaml
```

#### [Using Helm](charts/daemonjob)

```sh
helm install -n daemonjob-system --create-namespace oci://ghcr.io/berquerant/daemonjob/charts/daemonjob/daemonjob
```

### Documentation

- [CRDs](docs)
- [Samples](config/samples)
- [daemonjobctl CLI](cmd/daemonjobctl/README.md)

## Development

First, trust and install all development tools managed by [mise.toml](mise.toml):

```sh
mise trust
mise install
```

To use the development version tag (`0.0.0`) for local builds and clusters, add a personal untracked `mise.local.toml`:

```toml
[env]
DEV = "true"
```

Common tasks:

- `mise run` (or `mise run build`) to generate code and build the manager, broadcast, and `daemonjobctl` binaries.
- `mise run docker-build` to build the manager and broadcast images.
- `mise run test` to run unit tests.
- `mise run test-e2e` to run E2E tests.
- `mise run local` to create a local cluster, deploy the manager and [samples](config/samples).
- Every non-generated Go package directory must include a package-comment-only `doc.go` and a structured `README.md` explaining its contents (see [AGENTS.md](AGENTS.md)).

**NOTE:** Run `mise tasks` for more information on all available tasks.

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

### Upgrade Kubernetes

The Kubernetes API libraries (`k8s.io/*`) and the Kubernetes used by tests must be upgraded together to the same version.
Renovate ignores these dependencies, so upgrade them manually.

| Target | Defined in | Rule (for Kubernetes `1.Y.Z`) |
|---|---|---|
| `k8s.io/*` modules | [go.mod](go.mod) | `v0.Y.Z` (all of them, including indirect ones such as `k8s.io/streaming`) |
| `controller-runtime` | [go.mod](go.mod) | The release line matching `k8s.io/*` `v0.Y` |
| `kubectl` | [mise.toml](mise.toml) | `1.Y.Z` |
| `K0S_VERSION` (E2E cluster) | [mise.toml](mise.toml) | `v1.Y.Z-k0s.N@sha256:<digest>` (Docker tag + multi-arch index digest; GitHub release is `v1.Y.Z+k0s.N`) |
| `controller-gen` | [mise.toml](mise.toml) | A `controller-tools` release compatible with `k8s.io/*` `v0.Y` |
| `setup-envtest` & envtest assets | [mise.toml](mise.toml) | `setup-envtest` pinned to `release-0.Y`; envtest assets derived from `k8s.io/api` as `1.Y` (latest `1.Y.x`) |

1. Decide the versions: check [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime/releases), [controller-tools](https://github.com/kubernetes-sigs/controller-tools/releases) and [k0s](https://github.com/k0sproject/k0s/releases) releases, confirm the k0s image exists, and resolve its multi-arch index digest (`docker buildx imagetools inspect docker.io/k0sproject/k0s:v1.Y.Z-k0s.N`).
2. Create a branch and run `./hack/update-k8s-deps.sh <k8s-version> <controller-runtime-version> [controller-tools-version] [k0s-version]`, e.g. `./hack/update-k8s-deps.sh 1.36.8 0.24.1 v0.21.0 v1.36.8-k0s.0@sha256:<digest>`.
   It updates `go.mod`, `go.sum`, and [mise.toml](mise.toml).
3. Confirm that every `k8s.io/*` module in `go.mod` is `v0.Y.Z` (`go list -m all | grep -E '^k8s\.io/'`).
4. Refresh local tools: `mise install && mise run clean`.
5. Regenerate assets: `mise run generate`, `mise run manifests`, `mise run build-installer`, `mise run chart`, `mise run docs`, `mise run notice`.
6. Verify: `mise run fmt`, `mise run vet`, `mise run lint`, `mise run test`, `mise run test-e2e`.
7. Commit `go.mod`, `go.sum`, `NOTICE`, `mise.toml`, and any regenerated assets.
8. If the minimum supported Kubernetes version changes, update the Prerequisites above.

### Release

1. Confirm that CI on the main branch is green.
2. Run [Create Update Version PR](https://github.com/berquerant/daemonjob/actions/workflows/update-version.yml).
3. Confirm the PR and merge it.
4. Update the local main branch to the latest.
5. `mise run release`.
