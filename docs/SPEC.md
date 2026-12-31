# Tomo v0.1 Product Spec

## Core Principles

1. **Chat-first, not IDE-first**: Every single-bot conversation and multi-bot team uses the same calm IM layout—left room list, clean centered pill header, rounded message bubbles, flat composer, and a toggleable right member drawer.
2. **Flexible roles, zero hardcoded pipelines**:
   - No mandatory "coder / reviewer / tester" slots.
   - Any room can appoint one **Steward** (default responder when no `@mention` is typed).
   - Every member has an optional **Soul** (free-form persona/instruction, empty by default).
   - All members share equal workspace permissions.
3. **Grouped member picker**: Inviting or creating a room groups available bots by engine (`Codex`, `Claude`, `Pi`, `OpenAI`, `Ollama`, `Demo`) with a 2-column card grid, clear spacing, and a selected-members chip bar.
4. **Transparent latency & throughput**:
   - While waiting for the first token, render a crisp in-bubble connecting/thinking status—never an empty capsule.
   - Show elapsed time and generation speed (`tok/s`) beneath every completed bot message.
