#!/bin/bash

#
# Read the version of the project.
#

set -eo pipefail

readonly d="$(cd "$(dirname "$0")" || exit 1 ; pwd)"
readonly topd="${d}/.."

if [[ "${1:-}" = "resolve" ]] ; then
  if [[ -n "${VERSION:-}" ]] ; then
    printf '%s' "$VERSION"
    exit 0
  fi
  if [[ "${DEV:-}" = "true" ]] ; then
    printf '%s' "0.0.0"
    exit 0
  fi
fi

tr -d "\r\n" < "${topd}/VERSION"

