# daemonjobctl

`daemonjobctl` is the CLI helper for **daemonjob** Custom Resources (`DaemonJob`, `DaemonCronJob`, and `DaemonCronJobSet`).

It provides both:
- **Offline commands** (`version`, `skeleton`, `generate`) that never load kubeconfig or contact a cluster.
- **Cluster-connected commands** (`get`, `describe`, `logs`, `wait`, `trigger`) for observing resource hierarchies, metadata, logs, events, and manually triggering Jobs from CronJobs.

## Installation

### Using Prebuilt Binaries

Download the binary for your OS and architecture (`linux` / `darwin`, `amd64` / `arm64`) along with `checksums.txt` from [GitHub Releases](https://github.com/berquerant/daemonjob/releases):

```sh
VERSION="<version>" # e.g. 0.0.11 (without leading "v")
OS="linux"          # linux or darwin
ARCH="amd64"        # amd64 or arm64

ASSET="daemonjobctl_${VERSION}_${OS}_${ARCH}"
BASE_URL="https://github.com/berquerant/daemonjob/releases/download/v${VERSION}"

curl -fsSLO "${BASE_URL}/${ASSET}"
curl -fsSLO "${BASE_URL}/checksums.txt"
# Verify checksum (on macOS, replace sha256sum with: shasum -a 256)
grep -F "  ${ASSET}" checksums.txt | sha256sum -c -
chmod +x "${ASSET}"
mv "${ASSET}" /usr/local/bin/daemonjobctl
```

### Using `go install`

```sh
go install github.com/berquerant/daemonjob/cmd/daemonjobctl@latest
```

### Building from Source

From the repository root:

```sh
mise run build
```

The binary is written to `./bin/daemonjobctl`.

## Usage & Reference (Single Source of Truth)

All command arguments, flags, defaults, processing semantics, output formats, exit codes, and examples are documented authoritatively inside the binary itself and are intentionally **not** duplicated here.

```sh
# Overview, design principles, resource kind aliases, and exit codes
daemonjobctl help

# Complete Inputs / Processing / Outputs / Exit Codes / Examples for a command
daemonjobctl help <command>
```

## Package Structure

| File | Responsibility |
|---|---|
| `doc.go` | Package-level command documentation. |
| `main.go` | Thin entrypoint delegating to `internal/daemonjobctl/cli.Execute`. |

## Related Packages

- `internal/daemonjobctl`: Offline skeleton generation, manifest simulation, YAML rendering, version reporting, and golden test suite.
- `internal/daemonjobctl/cli`: Cobra command tree, flags, and authoritative help specifications.
- `internal/daemonjobctl/kube`: Cluster-connected inspection, rendering, log streaming, waiting, and manual Job triggering.
