# cmd/broadcast

`cmd/broadcast` is the CLI entrypoint for the **broadcast** container executed by `DaemonJob` and `DaemonCronJob` broadcast Jobs.

## Overview

Instead of having the controller manager create worker Jobs directly, the operator spawns a short-lived broadcast Job running this binary. The binary reads its target resource configuration from environment variables, delegates node discovery and atomic worker Job creation to `internal/broadcast`, and records failure details to the Kubernetes termination log if an error occurs.

## Responsibilities

- Parse standard `zap` logging flags (`--zap-*`) and `--timeout` (default `5m`) and initialize the `controller-runtime` logger.
- Load broadcast configuration from environment variables via `broadcast.LoadConfigFromEnv`.
- Construct a Kubernetes client runner via `broadcast.NewRunner` and execute `runner.Run(ctx)` with OS signal handling and bounded timeout.
- Write fatal error messages to `/dev/termination-log` via `broadcast.WriteTerminationLog` and exit with status `1` so the controller can surface failure reasons in CRD status.

## Configuration

The binary is configured via environment variables injected into the broadcast Job Pod by `internal/controller`:

| Environment Variable | Required | Description |
|---|---|---|
| `SELF_NAME` | Yes | Name of the running broadcast `Job` (used to set owner references or correlation). |
| `NAMESPACE` | Yes | Namespace of the originating `DaemonJob` or `DaemonCronJob`. |
| `DAEMON_JOB_NAME` | Conditional | Name of the originating `DaemonJob` (either this or `DAEMON_CRONJOB_NAME` must be set). |
| `DAEMON_CRONJOB_NAME` | Conditional | Name of the originating `DaemonCronJob` (either this or `DAEMON_JOB_NAME` must be set). |
| `CONTROLLER_UID` | Yes | Controller UID label value used to link worker Jobs to the broadcast execution. |

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level command documentation. |
| `main.go` | Flag parsing, timeout validation, logger setup, `internal/broadcast` runner invocation, and error/termination-log handling. |
| `main_test.go` | Unit tests for timeout flag validation. |

## Related Packages & Files

- `internal/broadcast`: Core broadcast runner implementation and unit tests.
- `broadcast/Dockerfile`: Container image definition that packages this binary.
