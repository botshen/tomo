#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.nsh/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"

echo "Starting tomod (Go daemon) on http://127.0.0.1:4789 ..."
(cd "$ROOT/core" && go run ./cmd/tomod) &
DAEMON_PID=$!
trap 'kill "$DAEMON_PID" 2>/dev/null || true' EXIT

sleep 0.5
echo "Starting Tomo (NSH v0.12 native client) ..."
cd "$ROOT/app"
exec nsh run "$@"
