# cmd/controller

`cmd/controller` is the CLI entrypoint for the **daemonjob** Kubernetes Operator Controller Manager.

## Overview

This binary initializes a `controller-runtime` Manager, registers the `DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet` reconcilers from `internal/controller`, and serves health/readiness probes and optional TLS-protected metrics and webhook endpoints.

## Responsibilities

- Register core Kubernetes schemes and `api/v1` CRD types into the manager `runtime.Scheme`.
- Parse operational flags and environment defaults for the broadcast container image, broadcast `ClusterRole`, leader election, metrics, webhook TLS, and `zap` logging.
- Configure a memory-optimized `Node` cache transform that retains only `TypeMeta` and `ObjectMeta` (dropping large node status payloads).
- Disable HTTP/2 on TLS servers by default (`--enable-http2=false`) to mitigate HTTP/2 Stream Cancellation and Rapid Reset CVEs.
- Register `/healthz` and `/readyz` probes and start the manager with OS signal handling.

## Key Flags

| Flag | Default / Env Fallback | Description |
|---|---|---|
| `--broadcast-image-repository` | `$BROADCAST_IMAGE_REPOSITORY` (**required**) | Container image repository for the broadcast Job. |
| `--broadcast-image-tag` | `$BROADCAST_IMAGE_TAG` (**required**) | Container image tag for the broadcast Job. |
| `--broadcast-role` | `$BROADCAST_ROLE` (**required**) | `ClusterRole` name bound via namespace-scoped `RoleBinding` for CR read and worker `Job` creation. |
| `--broadcast-node-role` | `$BROADCAST_NODE_ROLE` (**required**) | `ClusterRole` name bound via `ClusterRoleBinding` for cluster-scoped `Node` read access. |
| `--metrics-bind-address` | `"0"` (disabled) | Bind address for the metrics server (e.g. `:8443` for HTTPS or `:8080` for HTTP). |
| `--metrics-secure` | `true` | Serve metrics over HTTPS with Kubernetes authn/authz filtering. |
| `--health-probe-bind-address` | `":8081"` | Bind address for `/healthz` and `/readyz`. |
| `--leader-elect` | `false` | Enable leader election (`1e98011f.berquerant.github.io`) for high-availability deployments. |
| `--enable-http2` | `false` | Opt in to HTTP/2 for metrics and webhook servers. |
| `--metrics-cert-*`, `--webhook-cert-*` | `""` / `tls.crt` / `tls.key` | Optional certificate paths for metrics and webhook TLS servers. |

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level command documentation. |
| `main.go` | Scheme registration, CLI flag parsing and validation, manager setup, reconciler wiring, and lifecycle startup. |
| `main_test.go` | Unit tests for flag/environment validation and node cache metadata transformation. |

## Running Locally

```sh
mise run build   # Builds bin/manager
mise run run     # Runs cmd/controller/main.go against the current kubeconfig
```

## Related Packages

- `api/v1`: CRD schema definitions registered in `init()`.
- `internal/controller`: Reconciler implementations wired into the manager.
