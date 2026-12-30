#!/usr/bin/env bash
# MCP smoke test over stdio: initialize, then check that tools/list has validate_message.
# Usage:
#   scripts/smoke.sh ./fednow-lint-mcp
#   scripts/smoke.sh docker run --rm -i fednow-lint-mcp
# Requires jq. SMOKE_TIMEOUT sets the seconds to wait for each reply (default 30).
set -euo pipefail

[ "$#" -gt 0 ] || { echo "usage: $0 command [args...]" >&2; exit 2; }
command -v jq >/dev/null || { echo "smoke: jq is required" >&2; exit 2; }

timeout_s=${SMOKE_TIMEOUT:-30}
tmp=$(mktemp -d)
pid=""
cleanup() {
  exec 3>&- || true
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap '' PIPE

fail() {
  echo "smoke: FAIL: $1" >&2
  echo "--- stdout" >&2
  cat "$tmp/out" >&2
  echo "--- stderr" >&2
  cat "$tmp/err" >&2
  exit 1
}

mkfifo "$tmp/in"
"$@" <"$tmp/in" >"$tmp/out" 2>"$tmp/err" &
pid=$!
# Stdin stays open until the replies arrive: closing early can drop them.
exec 3>"$tmp/in"

send() { printf '%s\n' "$1" >&3 || fail "server closed stdin"; }

# reply ID prints the response with that id, waiting up to timeout_s seconds.
reply() {
  local deadline=$((SECONDS + timeout_s)) line
  while [ "$SECONDS" -le "$deadline" ]; do
    line=$(jq -Rc --argjson id "$1" 'fromjson? | select(.id == $id)' "$tmp/out")
    if [ -n "$line" ]; then
      printf '%s\n' "$line"
      return 0
    fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.2
  done
  return 1
}

send '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}'
init=$(reply 1) || fail "no reply to initialize"
jq -e '.result.serverInfo.name' <<<"$init" >/dev/null || fail "initialize returned an error"

send '{"jsonrpc":"2.0","method":"notifications/initialized"}'
send '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
tools=$(reply 2) || fail "no reply to tools/list"
jq -e 'any(.result.tools[]?; .name == "validate_message")' <<<"$tools" >/dev/null ||
  fail "validate_message is not listed"

echo "smoke: OK ($(jq -r '[.result.tools[].name] | join(", ")' <<<"$tools"))"
