#!/bin/bash

#
# Cross-build daemonjobctl release binaries and generate checksums.txt.
#
# Usage:
#   ./hack/build-daemonjobctl.sh [output_dir] [version]
#
# Defaults:
#   output_dir: tmp/package
#   version:    output of ./hack/version.sh resolve
#

set -euo pipefail

readonly d="$(cd "$(dirname "$0")" || exit 1; pwd)"
readonly topd="${d}/.."

out_dir="${1:-${topd}/tmp/package}"
version="${2:-}"

if [[ -z "$version" ]]; then
  version="$("${d}/version.sh" resolve)"
fi

if [[ -z "$version" ]]; then
  echo >&2 "Version must not be empty"
  exit 1
fi

mkdir -p "$out_dir"
out_dir="$(cd "$out_dir" && pwd)"

sha256_cmd() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$@"
  else
    echo >&2 "Neither sha256sum nor shasum is available"
    return 1
  fi
}

readonly targets=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
)

cd "$topd"

# Ensure the output directory contains the built binaries and matching checksums.
built_files=()
for target in "${targets[@]}"; do
  goos="${target%/*}"
  goarch="${target#*/}"
  filename="daemonjobctl_${version}_${goos}_${goarch}"
  echo >&2 "Building ${filename}"
  # Inject version string via ldflags matching [tasks.build] in mise.toml.
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build \
    -trimpath \
    -ldflags="-s -w -X 'github.com/berquerant/daemonjob/internal/daemonjobctl.Version=${version}'" \
    -o "${out_dir}/${filename}" \
    ./cmd/daemonjobctl
  built_files+=("$filename")
done

(
  cd "$out_dir"
  LC_ALL=C sha256_cmd "${built_files[@]}" > checksums.txt
)
