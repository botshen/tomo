# Tomo Architecture

Tomo separates **agent orchestration** from **native UI rendering** into two clean processes communicating over localhost HTTP + SSE (or remote tunnel for mobile/web clients):

```text
+-------------------------------------------------------+
|  Tomo Client (app/ · Pure TSX + Tailwind on NSH v0.12)|
|  macOS (AppKit) · iOS (UIKit) · Win · Linux · Web     |
+--------------------------+----------------------------+
                           | HTTP JSON + SSE Events
                           v
+-------------------------------------------------------+
|  tomod Daemon (core/ · Single Go Binary)              |
|  ├── server   : REST API + SSE live fan-out           |
|  ├── room     : Steward routing, parallel @all waves  |
|  ├── runtime  : Pluggable model & CLI adapters        |
|  ├── discover : Local CLI & subscription discovery    |
|  └── plugins  : External Context / Task / MCP bridge  |
+-------------------------------------------------------+
```

## Why Go Daemon + Pure-TSX NSH?

1. **Sub-second NSH builds**: Keeping `app/` 100% pure TSX (no custom Rust crates in `ext/`) lets NSH v0.12 link its prebuilt native runner in ~1 second without requiring contributors to install Cargo or mobile NDKs.
2. **Always-on background execution**: Long-running multi-agent waves keep running inside `tomod` even if the desktop window closes, crashes, or hot-reloads, and remain reachable from mobile/web clients.
3. **Single-binary portability**: `tomod` compiles to a small static binary with zero runtime dependencies (no bundled Node/Bun runtime), making desktop packaging and remote Linux deployment trivial.

## Extension Contracts (Vendor-Neutral)

Tomo core intentionally contains **zero** vendor-specific task tracker or enterprise IM code:

1. **Runtime Adapter (`runtime.Runner`)**: Any model API or local CLI only needs to emit five events: `stage`, `thinking_delta`, `text_delta`, `tool_step`, `done(usage, elapsed_ms)`.
2. **Context & Task Providers (v0.2)**: External task trackers (GitHub Issues, Linear, Jira, or private enterprise workflows) attach via standard MCP servers or local CLI JSON contracts configured outside the repository.
3. **Channel Bridges (v0.2)**: External chat apps connect through inbound/outbound webhook adapters without changing core room routing.
