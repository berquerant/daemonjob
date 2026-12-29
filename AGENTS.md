# AGENTS.md - Antigravity Agent Guidelines for daemonjob

This file provides rules, architectural context, development workflows, and strict verification protocols for AI coding assistants working in the **daemonjob** repository.

---

## 1. Project Overview & Architecture

**daemonjob** is a Kubernetes Operator that combines the node-targeting capabilities of a DaemonSet with the run-to-completion batch semantics of a Job through Custom Resource Definitions (CRDs).

### Key Custom Resources (CRDs)
- **`DaemonJob`** (`api/v1/daemonjob_types.go`): Executes a batch job once per targeted node. Spawns a middleman broadcast Job.
- **`DaemonCronJob`** (`api/v1/daemoncronjob_types.go`): Adds cron-based scheduled executions for cluster-wide node batch jobs.
- **`DaemonCronJobSet`** (`api/v1/daemoncronjobset_types.go`): Deploys individual CronJobs directly to each targeted node.

### Architectural Pattern: Broadcast Execution
- The main controller manager (`cmd/controller/main.go`, `internal/controller/`) launches a `broadcast Job` running `cmd/broadcast/main.go`.
- The broadcast runner inspects nodes, constructs worker Job structs, validates them with `--dry-run=server`, and applies them to all targeted nodes atomically.

---

## 2. Directory Structure

```text
daemonjob/
├── api/v1/                 # CRD Go struct definitions (DaemonJob, DaemonCronJob, DaemonCronJobSet)
├── broadcast/              # Broadcast container Dockerfile
├── cmd/
│   ├── broadcast/          # Broadcast CLI entrypoint (main.go)
│   ├── controller/         # Controller Manager entrypoint (main.go)
│   └── daemonjobctl/       # daemonjobctl CLI entrypoint (main.go)
├── internal/
│   ├── broadcast/          # Broadcast runner logic & unit tests
│   ├── controller/         # Reconciler logic & unit tests
│   ├── daemonjobctl/       # daemonjobctl logic, golden tests, testdata/
│   └── util/               # Internal utilities
├── config/                 # Kustomize manifests (crd, default, manager, rbac, samples)
├── manifests/              # Consolidated installation manifest (install.yaml)
├── charts/daemonjob/       # Helm chart definitions
├── docs/                   # Auto-generated CRD documentation
├── hack/                   # Build, test, tool setup, and code generation scripts
├── mise.toml               # Development tools, environment variables, and tasks
└── PROJECT                 # Kubebuilder (v4) project metadata
```

---

## 3. Essential Development & Code Sync Workflows

### Code Generation & Manifest Synchronization
When modifying CRD structs, specifications, or manifests, you MUST run the corresponding generation commands:

1. **CRD Struct Changes (`api/v1/*.go`)**:
   - Run `mise run generate` (updates `zz_generated.deepcopy.go`)
   - Run `mise run manifests` (updates `config/crd/bases/`)
2. **Release Asset & Doc Sync**:
   - Run `mise run build-installer` (updates `manifests/install.yaml`)
   - Run `mise run chart` (updates `charts/daemonjob/`)
   - Run `mise run docs` (updates `docs/`)
3. **Golden Test Files**:
   - When modifying `daemonjobctl` output specifications or templates, update golden files via `mise run golden`.

### Go Package Documentation
Every non-generated Go package directory (under `api/`, `cmd/`, `internal/`, and `test/`) MUST contain both:

1. **`doc.go`**: Contains only the Apache 2.0 license header (`hack/boilerplate.go.txt`), a Go package doc comment (`// Package <name> ...` or `// Command <name> ...`), and the `package <name>` declaration. Keep package doc comments exclusively in `doc.go` rather than scattering them across other `.go` files.
2. **`README.md`**: Explains the package's purpose, architectural role, key responsibilities/concepts, and file/component structure in a clear, structured prose format (starting with a concise overview, followed by responsibilities, package structure, and usage/testing or cross-package relationships).

Whenever you add a new non-generated Go package or meaningfully change an existing package's responsibilities, create or update its `doc.go` and `README.md` accordingly.

---

## 4. Verification Protocols (Definition of Done)

Before declaring any task or PR complete, you MUST execute and pass all verification steps:

```bash
# 1. Code Quality & Linting
mise run fmt
mise run vet
mise run lint        # Runs vet, go-fix, golangci-lint, check-licenses, shellcheck, lizard, check-file-lines

# 2. Unit Tests
mise run test        # Runs controller & internal unit tests with envtest

# 3. End-to-End Tests (Mandatory for controller/broadcast changes)
mise run test-e2e    # Spawns local K0s cluster and executes full E2E suite
```

### Strict Quality Rules
- **No Swallowing Errors**: Never delete test assertions or ignore failing linters to pass CI. Investigate root causes and fix them cleanly.
- **License Headers**: All new Go files must include the license header specified in `hack/boilerplate.go.txt`.
- **Package Documentation**: Every non-generated Go package directory must maintain a package-comment-only `doc.go` and a structured `README.md` explaining its contents.
- **ShellCheck**: All shell script changes (`*.sh`) must pass `shellcheck` with zero warnings.
- **File Length Limit**: Every non-generated `.go` file MUST NOT exceed **400 lines** (enforced by `mise run check-file-lines`). Split oversized files into cohesive, single-responsibility files (e.g. grouping types, collection, rendering, or test suites).
- **Function Complexity Limits**: Keep Cyclomatic Complexity (CCN) **<= 15** and function length **<= 100 lines** per function, including test functions (enforced by `mise run lizard`).
- **Signature Clarity**: When a function or method has many parameters (guideline: **>= 5**) or return values (guideline: **>= 4**), or consecutive same-typed primitives that are ambiguous at call sites, refactor them using dedicated options/result `struct` types or document their semantics clearly in Go doc comments.
- **Table-Driven Tests**: Prefer declarative, table-driven unit tests (`tests := []struct{ ... }`) covering happy paths, boundaries, and error cases unless a table would obscure a single stateful lifecycle or concurrency invariant.
- **Unit-Explicit & Documented Constants**: Encode physical or logical units in constant identifiers (e.g. `...Bytes`, `...Chars`, `...Lines`, `...Sec`) or use `time.Duration`. Document constants concisely with their meaning and rationale, and justify intentionally hardcoded invariants (e.g. Kubernetes API limits) inline.
- **Comments for Non-Obvious Identifiers & Logic**: Add concise **Why-first** comments for non-obvious branches, ordering constraints, guards, or invariants, and doc comments for non-obvious struct fields, interfaces, functions, and methods. Avoid trivial comments that restate identifiers.
- **Least-Privilege & Namespace-Scoped RBAC**: Never bind a `ClusterRole` granting namespace-scoped write permissions (e.g. `batch/v1.jobs`) via `ClusterRoleBinding`. Separate cluster-scoped read-only permissions (e.g. `nodes`) into a dedicated `ClusterRoleBinding`, and bind namespace-scoped permissions via a `RoleBinding` with an `OwnerReference` in the CR's namespace.
- **Collision-Free Cluster-Scoped Naming**: Never derive cluster-scoped resource names (such as `ClusterRoleBinding`) by naively concatenating `<namespace>-<name>` with `-`, because both segments can contain hyphens and collide across namespaces. Always include a deterministic hash of `(namespace, name, ...)` and bound total length.
- **Safe `CreateOrUpdate` Mutation**: Always apply desired mutable fields (`Spec`, `Labels`, `Annotations`, `Subjects`) inside the `controllerutil.CreateOrUpdate` `MutateFn` callback rather than pre-populating `obj` beforehand, because `Get` overwrites `obj` on existing resources; guard immutable fields (e.g. `RoleRef`, `Job.Spec`) with `CreationTimestamp.IsZero()`.
- **Defensive Map Cloning**: Never write into maps referenced from a CR's `Spec`/`Metadata` directly. Always `maps.Clone` and initialize `nil` maps before calling `maps.Copy`.
- **AND-Composed `NodeAffinity` Pinning**: Because Kubernetes evaluates `NodeSelectorTerms` with OR semantics, node pinning (`metadata.name In [node]`) must be appended to `MatchFields` of every existing term (via `ApplyNodePinAffinity`) while preserving `PodAffinity` and `PodAntiAffinity`.
- **Kubernetes Name Length Bounds**: Enforce the 52-character limit for `batch/v1.CronJob` names and 63-character limit for `batch/v1.Job` / DNS-1123 label values via `BoundedResourceName` so real cloud node names never fail resource creation.
- **Complete Condition Lifecycle**: Always populate `ObservedGeneration` on `metav1.Condition`, return immediately after recording `NotFound` precondition failures, and transition `Progressing` to `False` when terminal (`Complete`/`Degraded`) states are reached.
- **Fail-Fast Startup & Graceful Runner Execution**: Validate all required runtime flags and environment variables (`BROADCAST_IMAGE_*`, `BROADCAST_ROLE`, `BROADCAST_NODE_ROLE`, `CONTROLLER_UID`) at startup before launching control loops, wire OS signal handling with bounded context timeouts in runners, and mount both `go.mod` and `go.sum` during Docker `go mod download`.
- **Minimal Dependencies & Portable Scripts**: Never import `k8s.io/kubernetes` directly (use `k8s.io/api`, `k8s.io/apimachinery`, `k8s.io/client-go`, and `sigs.k8s.io/controller-runtime` only), keep `hack/*.sh` portable across macOS and Linux (avoid `sed -i ''`), and ensure license checks cover all binaries (`./cmd/...`).
- **Digest-Pinned External Container Images**: Pin external container images used in Dockerfiles (`Dockerfile`, `broadcast/Dockerfile`, specifying full Go patch version matching `mise.toml`), sample manifests (`config/samples/*.yaml`), E2E tests (`test/e2e/`), and E2E cluster provisioning (`K0S_VERSION` in `mise.toml`) to their multi-arch OCI index / manifest list `@sha256:<digest>`.

---

## 5. Kubernetes Dependency Upgrade Playbook

When asked to upgrade Kubernetes libraries (e.g. `k8s.io/*`, `sigs.k8s.io/controller-runtime`), AI agents MUST follow this playbook:

### Step 1: Version Selection Matrix
1. **Target Kubernetes Version**: Choose `v1.Y.Z` (e.g. `v1.31.2`).
2. **`k8s.io/*` Submodules**: Must match `v0.Y.Z` (e.g. `v0.31.2`).
   - Dynamically inspect `go.mod` (e.g. `go list -m all | grep -E '^k8s\.io/'`) at execution time to identify active `k8s.io/*` dependencies rather than relying on hardcoded module lists.
3. **`controller-runtime` (`CR`)**: Select matching version from [controller-runtime Releases](https://github.com/kubernetes-sigs/controller-runtime/releases).
4. **`controller-tools` (`CT`)**: Select matching version from [controller-tools Releases](https://github.com/kubernetes-sigs/controller-tools/releases).
5. **`k0s` (`K0S`)**: Select the same patch version as the target Kubernetes version from [k0s Releases](https://github.com/k0sproject/k0s/releases) (e.g. `v1.31.2-k0s.0`; the GitHub release is named `v1.31.2+k0s.0` but the Docker tag uses `-k0s.0`). Verify the image exists and resolve its multi-arch index digest with `docker buildx imagetools inspect docker.io/k0sproject/k0s:<tag>` so `K0S_VERSION` is pinned as `<tag>@sha256:<digest>`.
6. **`envtest`**: Do not pin a patch version for envtest assets; `mise.toml` (`[tasks.test]`) derives `1.Y` from `k8s.io/api`, while `setup-envtest` itself is pinned to the matching `controller-runtime` `release-0.Y` branch in `mise.toml`.
7. **`kubectl`**: `kubectl` in `mise.toml` must equal the target Kubernetes version.

### Step 2: Execute Update Helper Script
Run `./hack/update-k8s-deps.sh` to update `go.mod` and `mise.toml`:

```bash
# Usage: ./hack/update-k8s-deps.sh <k8s-version> <controller-runtime-version> [controller-tools-version] [k0s-version]
./hack/update-k8s-deps.sh 1.31.2 0.19.3 v0.16.5 v1.31.2-k0s.0@sha256:<digest>
```

### Step 3: Refresh Local Tools
Install the updated tool versions via `mise` and clean cached binaries:

```bash
mise install
mise run clean
```

After the update, confirm that all `k8s.io/*` modules in `go.mod` (including indirect ones such as `k8s.io/streaming`) share the same `v0.Y.Z`.

### Step 4: Full Manifest Re-generation & DoD Verification
After updating dependencies, execute the mandatory code generation, asset sync, and verification pipeline:

```bash
# 1. Code & Manifest Re-generation
mise run generate        # Updates zz_generated.deepcopy.go
mise run manifests       # Updates config/crd/bases/
mise run build-installer # Updates manifests/install.yaml
mise run chart           # Updates charts/daemonjob/
mise run docs            # Updates docs/
mise run notice          # Updates NOTICE (third-party license versions)

# 2. Quality & Verification
mise run fmt
mise run vet
mise run lint
mise run test
mise run test-e2e        # Must pass all E2E specs
```
