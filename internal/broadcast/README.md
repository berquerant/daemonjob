# internal/broadcast

Package `broadcast` implements the runtime workflow executed by the broadcast container to fan out a `DaemonJob` or `DaemonCronJob` into per-node worker `Job`s.

## Overview

When the controller creates a broadcast `Job`, the container running `cmd/broadcast` invokes this package. `Runner` resolves the originating Custom Resource, lists matching cluster nodes, constructs a node-pinned worker `Job` for each node, validates every manifest with server-side dry-run, and then applies them.

## Execution Flow

1. **Load configuration (`LoadConfigFromEnv`)**: Reads `SELF_NAME`, `NAMESPACE`, `DAEMON_JOB_NAME` / `DAEMON_CRONJOB_NAME`, and `CONTROLLER_UID` from the environment and verifies required fields.
2. **Fetch source CR (`Runner.Run`)**: Fetches either the `DaemonJob` or `DaemonCronJob` in `NAMESPACE` and extracts `nodeSelector` and `jobTemplate`.
3. **Discover target nodes**: Lists cluster `Node`s matching `nodeSelector` (or all nodes if empty). Exits cleanly when zero nodes match.
4. **Build worker Jobs (`Runner.BuildWorkerJob`)**: Generates one `batch/v1.Job` per node with:
   - Owner reference pointing to the broadcast `Job` (`SelfName` / `ControllerUID`).
   - Standard `daemonjob.berquerant.github.io/*` tracking labels (stripping Kubernetes auto-generated `controller-uid` and `job-name` labels).
   - Required `NodeAffinity` matching `metadata.name == <nodeName>`.
   - Default DaemonSet-equivalent tolerations (`not-ready`, `unreachable`, `disk-pressure`, `memory-pressure`, `pid-pressure`, `unschedulable`) prepended before user-specified tolerations.
5. **Validate & Apply**: Runs `Create(..., client.DryRunAll)` on every worker `Job` first so invalid manifests fail before any worker Job is created, then creates all worker `Job`s.
6. **Failure Reporting (`WriteTerminationLog`)**: Logs errors and writes the message to `/dev/termination-log` so the controller can propagate the failure into the parent CR's status.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `broadcast.go` | `Config`, `LoadConfigFromEnv`, `Runner`, `NewRunner`, `Runner.Run`, `Runner.BuildWorkerJob`, and `WriteTerminationLog`. |
| `broadcast_test.go`, `broadcast_runner_test.go` | Unit tests covering environment loading, worker Job construction, dry-run validation, and runner execution behavior. |

## Related Packages

- `cmd/broadcast`: CLI entrypoint that invokes `LoadConfigFromEnv`, `NewRunner`, `Run`, and `WriteTerminationLog`.
- `internal/controller`: Defines the label and environment variable constants shared with `broadcast`.
- `internal/daemonjobctl`: Reuses `Runner.BuildWorkerJob` to simulate worker Jobs offline.
