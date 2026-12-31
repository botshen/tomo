# Tomo Architecture (v0.2)

Tomo unifies **direct chats**, **multi-bot groups**, and **agent-spawned sub-threads** into a single **Session Tree** owned by a lightweight Go daemon (`tomod`), rendered by a pure-TSX Native Shell (`nsh v0.12`) client, and controllable from any agent or shell via the `tomo` CLI.

```text
+------------------------------------------------------------------+
|  Tomo Client (app/ · Pure TSX + Tailwind on NSH v0.12)           |
|  Left Session Tree (Groups + Indented Child Sub-threads)         |
|  Center IM Timeline (Bubbles + Live Sub-thread Cards + tok/s)    |
+-------------------------------+----------------------------------+
                                | HTTP JSON + SSE Events
                                v
+------------------------------------------------------------------+
|  tomod Daemon (core/ · Single Go Binary)                         |
|  ├── Unified Session Tree : Direct / Group / Child Sub-thread    |
|  ├── Parallel Fan-Out     : @all / @mention concurrent waves     |
|  ├── Cross-Agent Control  : `tomo` CLI (ls/spawn/send/wait/read) |
|  ├── Pluggable Runners    : Codex / Claude / Pi / Agy / OpenAI   |
|  └── Local Config & State : ~/.tomo/{config,state}.json          |
+------------------------------------------------------------------+
```

## Unified Session Tree (Group + Sub-threads = Nested Direct Chats)

- Every conversation in Tomo is a `Room` (`kind`: `direct` | `group` | `subthread`) with an optional `parent_id`.
- A **Group Chat** belongs to its **Steward** (main coordinator) on the primary timeline.
- Whenever the Steward (via `tomo spawn`) or the user (via `⚡ Spawn Thread`) delegates work to another Agent, Tomo creates a **child sub-thread** (`parent_id = <group_id>`)—an independent single-agent direct chat with its own context, thinking trace, and Soul—and embeds a live **Sub-thread Card** into the parent group.
- Users can click any Sub-thread Card or indented sidebar row to inspect or chime into that Agent's direct chat, then jump right back to the parent group without cluttering the main timeline.

## Cross-Agent Wake CLI (`tomo`)

When `tomod` invokes a local CLI agent (`codex`, `claude`, `pi`, `agy`), it injects `TOMO_API_URL`, `TOMO_SESSION_ID`, `TOMO_PARENT_ID`, and places `tomo` on `PATH`:

```sh
tomo ls --json
tomo spawn --parent "$TOMO_SESSION_ID" --member claude-sonnet --title "API Review" --prompt "Review server.go" --wait
tomo send <session_id> "follow-up question" --wait
tomo read <session_id> --limit 5
tomo post <parent_room_id> "Review complete: 2 suggestions..."
```
