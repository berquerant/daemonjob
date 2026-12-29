#!/usr/bin/env bash
# Copyright 2026 berquerant.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -euo pipefail

readonly max_lines="${1:-400}"
if [[ ! "${max_lines}" =~ ^[1-9][0-9]*$ ]]; then
  printf 'usage: %s [positive-int-max-lines] [dir...]\n' "$0" >&2
  exit 2
fi
if (($# > 0)); then
  shift
fi

target_dirs=("$@")
if ((${#target_dirs[@]} == 0)); then
  target_dirs=(api cmd internal test)
fi

is_generated_go() {
  local f="$1"
  local base
  base="$(basename "${f}")"
  if [[ "${base}" == zz_generated.*.go ]]; then
    return 0
  fi
  if grep -Eq '^// Code generated .* DO NOT EDIT\.' < <(head -n 5 "${f}"); then
    return 0
  fi
  return 1
}

failed=0
while IFS= read -r -d '' file; do
  if is_generated_go "${file}"; then
    continue
  fi
  lines="$(wc -l <"${file}" | tr -d ' ')"
  if ((lines > max_lines)); then
    printf 'file line limit exceeded: %s has %d lines (max %d)\n' "${file}" "${lines}" "${max_lines}" >&2
    failed=1
  fi
done < <(find "${target_dirs[@]}" -type f -name '*.go' -print0 | sort -z)

exit "${failed}"
