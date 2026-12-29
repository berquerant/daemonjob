# internal/daemonjobctl/kube

Package `kube` implements the cluster-connected domain logic used by `daemonjobctl` to inspect, stream logs from, wait on, and manually trigger `DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet` resources.

## Overview

This package isolates all Kubernetes API interactions, relationship graph construction, and rendering behind CLI-independent functions and interfaces (`Clients`, `PodLogOpener`, `ClientFactory`) so every workflow can be unit-tested with fake clients without requiring a live cluster.

## Responsibilities

- **Client Resolution (`client.go`)**: Resolves kubeconfig, context, and default namespace via `k8s.io/client-go/tools/clientcmd` and constructs both a `sigs.k8s.io/controller-runtime/pkg/client.WithWatch` client and a `PodLogOpener` backed by `kubernetes.Clientset`.
- **Resource Parsing (`kind.go`)**: Normalizes kind names/aliases (`dj`, `dcj`, `dcjs`) and parses `<kind> <name>` or `<kind>/<name>` positional arguments.
- **View Models (`model.go`)**: Defines shared JSON/YAML-serializable data structures (`ResourceInspection`, `RunInspection`, `WorkerSummary`, `RBACWiring`, `ObjectRelationshipMeta`, `EventEntry`, `TerminationEntry`, `IntegrityWarning`).
- **Graph Collection (`collect.go`)**: Gathers CRs and child resources, correlates `DaemonJob` / `DaemonCronJob` worker Jobs via `OwnerReferences` UID, groups `DaemonCronJobSet` manual runs via `manual-run` labels, restores truncated (>63-char) node names, collects termination logs and events, checks integrity, and degrades gracefully on `403 Forbidden`.
- **Rendering (`render.go`)**: Formats `table`, `wide`, `tree` (`--run`, `--show-rbac`), two-tier `describe` (abnormal auto-expand, `--verbose`, `--node`, `--all-events`), `json`, and `yaml`.
- **Log Streaming (`logs.go`)**: Streams multi-pod logs with prefixes, `bufio.Reader` for >64KB lines, `--max-log-requests`, and `--follow` + `--pod-running-timeout` startup waiting with broadcast fail-fast.
- **Waiting (`wait.go`)**: Implements condition resolution (`complete`, `available`, `broadcast-complete`), `ObservedGeneration` checks, fail-fast vs wait-all, `DaemonCronJob` two-stage waiting, and `DaemonCronJobSet` `latest`/`next`/`<manual-run-id>` waiting.
- **Manual Trigger (`trigger.go`)**: Instantiates manual Jobs from `DaemonCronJob`/`DaemonCronJobSet` CronJobs without `OwnerReferences`, using `manual-run` labels, `cronjob.kubernetes.io/instantiate=manual`, and two-stage server-side dry-run validation.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `client.go`, `client_test.go` | `ConnectionOptions`, `PodLogOpener`, `Clients`, `ClientFactory`, `NewClients`. |
| `kind.go`, `kind_test.go` | `ResourceKind`, `ResourceRef`, `ParseKind`, `ParseResourceArgs`. |
| `model.go` | Shared structured view models and access-status constants. |
| `collect.go`, `collect_render_test.go` | Relationship graph collector and renderer tests. |
| `render.go` | `table`, `wide`, `tree`, two-tier `describe`, `json`, and `yaml` renderers. |
| `logs.go`, `logs_wait_test.go` | Multi-pod log streaming and wait unit tests. |
| `wait.go` | Condition and run-completion waiting logic. |
| `trigger.go`, `trigger_test.go` | Manual Job trigger logic and unit tests. |

## Related Packages

- `internal/daemonjobctl`: Shared constants (`LabelManualRun`, `AnnotationCronJobInstantiate`, kind names).
- `internal/daemonjobctl/cli`: Cobra subcommands that bind flags and call into this package.
- `internal/controller`: Shared label, suffix, naming-bound, and termination-log helpers.
