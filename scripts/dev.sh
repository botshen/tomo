#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$ROOT/bin:$HOME/.nsh/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"

mkdir -p "$ROOT/bin"
echo "Building tomo CLI & tomod (Go daemon) ..."
(cd "$ROOT/core" && go build -o "$ROOT/bin/tomo" ./cmd/tomo && go build -o "$ROOT/bin/tomod" ./cmd/tomod)

echo "Starting tomod (tomo CLI available to local sessions) ..."
"$ROOT/bin/tomod" &
DAEMON_PID=$!
stop_tomo_dev_daemon() {
  kill "$DAEMON_PID" 2>/dev/null || true
  wait "$DAEMON_PID" 2>/dev/null || true
}
trap stop_tomo_dev_daemon EXIT

# Avoid opening a second client against a stale binary after a bind failure.
sleep 0.4
if ! kill -0 "$DAEMON_PID" 2>/dev/null; then
  echo "The new tomod exited. Check the existing Tomo instance before starting another." >&2
  exit 1
fi
echo "Starting Tomo (NSH v0.12 native client) ..."
cd "$ROOT/app"
nsh run "$@"
