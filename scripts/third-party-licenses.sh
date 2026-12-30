#!/usr/bin/env bash
# Rewrites THIRD_PARTY_LICENSES from the modules linked into the released binaries.
# Run it from the repository root after changing dependencies.
set -euo pipefail

rule="================================================================================"

modules() {
  for os in linux darwin windows; do
    GOOS="$os" go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/fednow-lint-mcp
  done | LC_ALL=C sort -u
}

section() { # title, directory
  printf '%s\n%s\n%s\n\n' "$rule" "$1" "$rule"
  for file in "$2"/LICENSE "$2"/NOTICE "$2"/PATENTS; do
    if [ -f "$file" ]; then
      cat "$file"
      printf '\n'
    fi
  done
}

{
  printf 'fednow-lint-mcp includes the following third-party software.\n\n'
  # The golang.org/x modules carry the same license and patent grant as Go itself.
  section "Go standard library and runtime" "$(go list -m -f '{{.Dir}}' golang.org/x/sys)"
  modules | while read -r path dir; do section "$path" "$dir"; done
} > THIRD_PARTY_LICENSES
