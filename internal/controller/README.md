# internal/controller

Package `controller` implements the Kubernetes reconciliation loops, child resource builders, and status computation for `DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet`.

## Overview

This package contains the core operator logic wired into `cmd/controller`. Each Custom Resource has a dedicated reconciler and a corresponding resource builder file, backed by shared Kubernetes client helpers and status condition utilities.

## Reconcilers & Managed Resources

| Reconciler | Execution Pattern | Managed Resources |
|---|---|---|
| `DaemonJobReconciler` | Broadcast one-shot execution | `ServiceAccount`, cluster-scoped `ClusterRoleBinding` (cleaned up via finalizer), broadcast `batch/v1.Job`, and observed worker `Job`s / `Pod`s. |
| `DaemonCronJobReconciler` | Broadcast scheduled execution | `ServiceAccount`, cluster-scoped `ClusterRoleBinding` (cleaned up via finalizer), and broadcast `batch/v1.CronJob`. |
| `DaemonCronJobSetReconciler` | Direct per-node scheduling | One `batch/v1.CronJob` per matching `Node`, reconciled dynamically as nodes join, leave, or change labels. |

## Package Structure

| File(s) | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `daemonjob_controller.go`, `daemonjob.go` | `DaemonJobReconciler`, finalizer management, RBAC markers, `DaemonJobBroadcastArgs`, and shared label/env constants. |
| `daemoncronjob_controller.go`, `daemoncronjob.go` | `DaemonCronJobReconciler`, finalizer management, RBAC markers, and broadcast `CronJob` resource builders. |
| `daemoncronjobset_controller.go`, `daemoncronjobset.go` | `DaemonCronJobSetReconciler`, node-watch mapping, and per-node `CronJob` resource builders. |
| `api.go` | Generic `Get` / `List` helpers, label-scoped resource queries, and create/update/delete utilities. |
| `status.go` | `Status` helper for managing `Available`/`Complete`, `Progressing`, and `Degraded` `metav1.Condition` sets and deriving summary states. |
| `suite_test.go`, `helper_test.go`, `*_test.go` | `envtest`-based Ginkgo/Gomega reconciler and unit tests. |

## Key Design Notes

- **Finalizers for Cluster-Scoped RBAC**: Because `ClusterRoleBinding` objects cannot use namespace-scoped `OwnerReference`s for garbage collection, `DaemonJobReconciler` and `DaemonCronJobReconciler` attach finalizers to delete their `ClusterRoleBinding`s before the CR is removed.
- **Kubebuilder RBAC Markers**: `+kubebuilder:rbac` comments on each reconciler drive `make manifests` to generate `config/rbac/role.yaml`.

## Testing

```sh
make test   # Runs envtest-backed unit and reconciler tests
```
