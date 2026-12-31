#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$ROOT/bin:$HOME/.nsh/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"

mkdir -p "$ROOT/bin"
echo "Building tomo CLI & tomod (Go daemon) ..."
(cd "$ROOT/core" && go build -o "$ROOT/bin/tomo" ./cmd/tomo && go build -o "$ROOT/bin/tomod" ./cmd/tomod)

echo "Starting tomod on http://127.0.0.1:4789 (tomo CLI on PATH for cross-agent wake) ..."
"$ROOT/bin/tomod" &
DAEMON_PID=$!
trap 'kill "$DAEMON_PID" 2>/dev/null || true' EXIT

sleep 0.4
echo "Starting Tomo (NSH v0.12 native client) ..."
cd "$ROOT/app"
exec nsh run "$@"
