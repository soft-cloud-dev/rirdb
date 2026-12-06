#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

previous="${1:?previous merged file required}"
current="${2:?current merged file required}"
out="${3:-dist}"
previous_label="${4:-previous}"
current_label="${5:-current}"

abs_path() {
  local target="$1"
  if [ "${target#/}" != "$target" ]; then
    printf '%s\n' "$target"
  else
    printf '%s/%s\n' "$PWD" "$target"
  fi
}

mkdir -p "$out"
previous_abs="$(abs_path "$previous")"
current_abs="$(abs_path "$current")"
out_abs="$(abs_path "$out")"

if [ -n "${RIRDB_BIN:-}" ] && [ -x "${RIRDB_BIN}" ]; then
  exec "${RIRDB_BIN}" diff \
    --prev "$previous_abs" \
    --curr "$current_abs" \
    --prev-label "$previous_label" \
    --curr-label "$current_label" \
    --out-dir "$out_abs"
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"

if command -v go >/dev/null 2>&1 && [ -f "$repo_root/go.mod" ]; then
  (
    cd "$repo_root"
    go run ./cmd/rirdb diff \
      --prev "$previous_abs" \
      --curr "$current_abs" \
      --prev-label "$previous_label" \
      --curr-label "$current_label" \
      --out-dir "$out_abs"
  )
  exit 0
fi

echo "rirdb binary or go toolchain required for semantic diff" >&2
exit 1
