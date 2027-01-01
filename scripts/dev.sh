#!/usr/bin/env bash
# The Dev UI may exit or reload independently of both Tomo services.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
if [[ "${1:-}" == --headless ]]; then
  exec "$ROOT/scripts/tomo" dev start "$@"
fi
exec "$ROOT/scripts/tomo" dev start --foreground "$@"
