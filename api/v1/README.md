# api/v1

Package `v1` defines the Kubernetes Custom Resource Definition (CRD) API schemas for the `daemonjob.berquerant.github.io/v1` API group.

## Overview

This package is the single source of truth for **daemonjob**'s three Custom Resources, combining DaemonSet-like node targeting with Job and CronJob run-to-completion semantics. All CRD manifests, DeepCopy implementations, and API reference docs are generated from the Go structs in this directory.

## Custom Resources

| Kind | Short Name | Execution Model | Status Tracking |
|---|---|---|---|
| `DaemonJob` | `dj` | Runs a one-shot batch workload across targeted nodes by launching a single broadcast `Job` that creates per-node worker `Job`s. | `Conditions` (`Complete`, `Progressing`, `Degraded`, `Unknown`) and `State` summary field. |
| `DaemonCronJob` | `dcj` | Runs a scheduled cluster-wide batch workload by creating a broadcast `CronJob` that periodically triggers per-node worker `Job`s. | `Conditions` (`Available`, `Degraded`, `Unknown`). |
| `DaemonCronJobSet` | `dcjs` | Deploys one dedicated `CronJob` per targeted node directly, without an intermediary broadcast `Job`. | `Conditions` (`Available`, `Degraded`, `Unknown`), `numberDesired`, and `numberAvailable`. |

## Key Concepts

- **Node Targeting (`spec.nodeSelector`)**: All three CRDs accept an optional label selector to restrict which cluster nodes receive worker Jobs or per-node CronJobs.
- **Broadcast Scheduling (`spec.broadcastJobSpec`)**: `DaemonJob` and `DaemonCronJob` share `DaemonJobBroadcastJobSpec` to customize scheduling, priority, tolerations, resources, and pull secrets for the intermediary broadcast Pod.
- **Standard Labels**: Managed resources carry `daemonjob.berquerant.github.io/*` labels (`daemonjob-name` / `daemoncronjob-name` / `daemoncronjobset-name`, `node`, `role`, and `namespace`) for ownership tracking and selector queries.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment rendered by `go doc` and `crd-ref-docs`. |
| `groupversion_info.go` | API group/version registration (`SchemeGroupVersion`, `SchemeBuilder`, `AddToScheme`) and package-level Kubebuilder markers. |
| `daemonjob_types.go` | `DaemonJob`, `DaemonJobSpec`, `DaemonJobBroadcastJobSpec`, `DaemonJobTemplateSpec`, `DaemonJobStatus`, and condition/reason constants. |
| `daemoncronjob_types.go` | `DaemonCronJob`, `DaemonCronJobSpec`, `DaemonCronJobTemplateSpec`, `DaemonCronJobStatus`, and condition constants. |
| `daemoncronjobset_types.go` | `DaemonCronJobSet`, `DaemonCronJobSetSpec`, `DaemonCronJobSetTemplateSpec`, `DaemonCronJobSetStatus`, and condition constants. |
| `zz_generated.deepcopy.go` | Auto-generated DeepCopy methods (do not edit manually). |

## Code Generation

Whenever types or Kubebuilder markers in this package change, regenerate all derived artifacts from the repository root:

```sh
mise run generate        # Updates zz_generated.deepcopy.go
mise run manifests       # Updates config/crd/bases/
mise run build-installer # Updates manifests/install.yaml
mise run chart           # Updates charts/daemonjob/
mise run docs            # Updates docs/daemonjob.berquerant.github.io.md
```
