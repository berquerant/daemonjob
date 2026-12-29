# internal/daemonjobctl/cli

Package `cli` implements the `spf13/cobra` command tree, flag binding, I/O stream wiring, and authoritative help documentation for `daemonjobctl`.

## Overview

The embedded help text in this package (`daemonjobctl help` and `daemonjobctl help <command>`) is the **single source of truth** describing every command's inputs, processing semantics, outputs, exit codes, and examples. Documentation files such as `cmd/daemonjobctl/README.md` reference these help commands instead of duplicating flag tables or usage specifications.

## Responsibilities

- **Command Wiring (`root.go`)**: Constructs the root Cobra command with injectable `IOStreams` and `kube.ClientFactory`, keeping offline commands isolated from kubeconfig loading.
- **Offline Subcommands (`version.go`, `skeleton.go`, `generate.go`)**: Wrap offline logic in `internal/daemonjobctl` with standardized `--flag` syntax.
- **Cluster-Connected Subcommands (`get.go`, `describe.go`, `logs.go`, `wait.go`, `trigger.go`)**: Bind connection/command flags and delegate to `internal/daemonjobctl/kube`.
- **Help Contract Verification (`root_test.go`)**: Ensures every registered subcommand documents `Inputs:`, `Processing:`, `Outputs:`, `Exit Codes:`, and `Examples`, and that offline commands never invoke `ClientFactory`.

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level Go documentation comment. |
| `root.go`, `root_test.go` | `IOStreams`, `Options`, `NewRootCmd`, `Execute`, shared connection flags, and contract tests. |
| `version.go` | `version` subcommand. |
| `skeleton.go` | `skeleton` subcommand. |
| `generate.go` | `generate` subcommand. |
| `get.go`, `describe.go`, `get_describe_test.go` | `get` (`table`/`wide`/`tree`/`json`/`yaml`) and `describe` subcommands. |
| `logs.go`, `wait.go`, `logs_wait_test.go` | `logs` and `wait` subcommands. |
| `trigger.go`, `trigger_test.go` | `trigger` subcommand. |

## Related Packages

- `cmd/daemonjobctl`: Thin `main` entrypoint delegating directly to `cli.Execute`.
- `internal/daemonjobctl`: Offline skeleton, manifest simulation, YAML rendering, and version info.
- `internal/daemonjobctl/kube`: Cluster-connected Kubernetes domain logic.
