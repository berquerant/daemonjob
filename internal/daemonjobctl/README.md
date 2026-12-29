# internal/daemonjobctl

Package `daemonjobctl` implements the core functionality behind the `cmd/daemonjobctl` CLI: version reporting, CRD skeleton generation, offline Kubernetes manifest simulation, and annotated YAML rendering.

## Overview

By reusing the exact resource builders from `internal/controller` and `internal/broadcast`, this package lets users preview the Kubernetes objects that **daemonjob** will create for a given CR manifest and node list without needing a live cluster.

## Core Capabilities

- **Skeleton Scaffolding (`skeleton.go`)**: Builds minimal, valid `DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet` objects populated with sensible defaults from `constants.go`.
- **Offline Manifest Generation (`generate.go`)**: Decodes single- or multi-document YAML/JSON input streams:
  - `DaemonJob` / `DaemonCronJob`: Emits the source CR, `ServiceAccount`, `RoleBinding`, `ClusterRoleBinding`, and broadcast `Job`/`CronJob` as `Direct` resources, and builds per-node worker `Job`s (with a placeholder `controller-uid`) as `Simulated` resources.
  - `DaemonCronJobSet`: Emits the source CR and all per-node `CronJob`s as `Direct` resources.
  - Other Kubernetes objects: Passes them through unchanged as `unstructured.Unstructured` `Direct` resources.
- **YAML Serialization (`output.go`)**: `WriteYAML` injects canonical `TypeMeta` (`apiVersion` / `kind`), writes `Direct` resources as standard `---`-delimited YAML documents, and renders `Simulated` worker Jobs as a `# `-prefixed comment block so the entire output stays valid YAML.
- **Build Version Info (`version.go`)**: Exposes `Version` (injected via `-ldflags` at build time) and `GetVersion()`.

## Package Structure

| File / Directory | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `constants.go` | Kind names and default values used in skeleton manifests. |
| `skeleton.go`, `skeleton_test.go` | Skeleton constructors (`DaemonJobSkeleton`, `DaemonCronJobSkeleton`, `DaemonCronJobSetSkeleton`) and golden tests. |
| `generate.go`, `generate_test.go` | Multi-document YAML parser, manifest simulator (`Generate`), and golden tests. |
| `output.go` | `AnnotatedResource`, `WriteResult`, `WriteYAML`, and `TypeMeta` injection. |
| `version.go`, `version_test.go` | Build-time `Version` variable, `VersionInfo`, and formatting. |
| `testdata/` | Golden `.golden.yaml` fixtures verifying deterministic CLI output. |

## Related Packages

- `internal/daemonjobctl/cli`: Cobra command tree, flags, and authoritative help text.
- `internal/daemonjobctl/kube`: Cluster-connected Kubernetes domain logic (`get`, `describe`, `logs`, `wait`, `trigger`).

## Golden Tests

When intentionally changing skeleton defaults or generated YAML formatting, refresh the golden fixtures from the repository root:

```sh
mise run golden
```
