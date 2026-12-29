# internal/daemonjobctl/kube

Package `kube` implements the cluster-connected domain logic used by `daemonjobctl` to inspect, stream logs from, wait on, and manually trigger `DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet` resources.

## Overview

This package isolates all Kubernetes API interactions, relationship graph construction, and rendering behind CLI-independent functions and interfaces (`Clients`, `PodLogOpener`, `ClientFactory`) so every workflow can be unit-tested with fake clients without requiring a live cluster.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `client.go`, `client_test.go` | `ConnectionOptions`, `PodLogOpener`, `Clients`, `ClientFactory`, `NewClients`. |
| `kind.go`, `kind_test.go` | `ResourceKind`, `ResourceRef`, `ParseKind`, `ParseResourceArgs`. |
| `model.go` | Shared structured view models and access-status constants. |
| `collect.go` | `Inspect`, `InspectList`, `DaemonJob` collection, RBAC/Node/Event collectors. |
| `collect_cron.go` | `DaemonCronJob` and `DaemonCronJobSet` graph collectors. |
| `collect_summary.go` | Worker/Job/CronJob summarizers and node-name restoration. |
| `collect_pods.go` | Pod grouping, merging, abnormality detection, and worker count aggregation. |
| `collect_helpers.go` | Sorting, ownership lookup, condition conversion, and string helpers. |
| `render.go` | `RenderJSON`, `RenderYAML`, `RenderTable`, and shared formatting helpers. |
| `render_tree.go` | `RenderTree` and hierarchical tree builders. |
| `render_describe.go` | Two-tier `RenderDescribe` and event/metadata writers. |
| `logs.go` | `StreamLogs`, concurrency management, and prefixed line streaming. |
| `logs_targets.go` | Startup wait (`--pod-running-timeout`), broadcast abort checks, target resolution. |
| `wait.go` | `ResolveWaitFor`, `Wait`, and resource wait loops. |
| `wait_eval.go` | Condition and worker completion evaluators. |
| `trigger.go` | Manual Job trigger builder, validation, and two-stage dry-run apply. |
| `collect_render_test.go`, `logs_wait_test.go`, `trigger_test.go` | Fake-client unit tests for collection, rendering, logs, wait, and trigger. |

## Related Packages

- `internal/daemonjobctl`: Shared constants (`LabelManualRun`, `AnnotationCronJobInstantiate`, kind names).
- `internal/daemonjobctl/cli`: Cobra subcommands that bind flags and call into this package.
- `internal/controller`: Shared label, suffix, naming-bound, and termination-log helpers.
