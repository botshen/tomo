import { quietMinutes } from "./activity";
import type { AgentProfile, Member, Message, Room, RunSummary } from "./types";

// Preserve tree order within each sibling group. Invalid parent cycles in old
// snapshots must never cause an unbounded render.
export function descendants(rooms: Room[], parent: string, collapsed: Record<string, boolean> = {}) {
  const byParent = new Map<string, Room[]>();
  for (const r of rooms) {
    if (!r.parent_id) continue;
    const children = byParent.get(r.parent_id) ?? [];
    children.push(r);
    byParent.set(r.parent_id, children);
  }
  const rows: (Room & { depth: number; hasChildren: boolean })[] = [];
  const seen = new Set([parent]);
  function visit(id: string, depth: number) {
    if (collapsed[id]) return;
    for (const c of byParent.get(id) ?? []) {
      if (seen.has(c.id)) continue;
      seen.add(c.id);
      rows.push({ ...c, depth, hasChildren: byParent.has(c.id) });
      visit(c.id, depth + 1);
    }
  }
  visit(parent, 1);
  return rows;
}

// Keep handle matching in sync with the daemon, including Chinese prose
// without spaces, overlapping handles, and '@' inside email addresses.
function addressableText(text: string) {
  let fence = "";
  return text
    .toLowerCase()
    .split(/[\r\n]/)
    .map((raw) => {
      const line = raw.trim();
      if (line.startsWith(">")) return "";
      if (fence) {
        if (line.startsWith(fence)) fence = "";
        return "";
      }
      if (line.startsWith("```") || line.startsWith("~~~")) {
        fence = line.slice(0, 3);
        return "";
      }
      return line
        .split("`")
        .map((part, i) => (i % 2 ? " " : part))
        .join("");
    })
    .join("\n");
}

// Suggest only at the end of a handle. Never complete email addresses,
// source quotations, fenced blocks or inline code as an instruction.
export function mentionPrefix(text: string): string | undefined {
  const pos = text.lastIndexOf("@");
  if (pos < 0 || (pos > 0 && /[A-Za-z0-9_.+-]/.test(text[pos - 1]))) return;
  const suffix = text.slice(pos + 1);
  if (suffix.length > 52 || /\s/.test(suffix) || !addressableText(text).endsWith("@" + suffix.toLowerCase()))
    return;
  return suffix;
}

export function mentionedMembers(members: Member[], text: string) {
  if (!text.includes("@")) return [];
  const lower = addressableText(text);
  const hits = new Set<string>();
  const ascii = (s: string | undefined) => !!s && /[a-z0-9_-]/.test(s);
  for (let i = lower.indexOf("@"); i >= 0; i = lower.indexOf("@", i + 1)) {
    if (i > 0 && (ascii(lower[i - 1]) || lower[i - 1] === "." || lower[i - 1] === "+")) continue;
    const tail = lower.slice(i + 1);
    const match = (name: string) =>
      !!name &&
      tail.startsWith(name) &&
      !ascii(tail[name.length]) &&
      !(tail[name.length] === "." && ascii(tail[name.length + 1]));
    if (match("all") || match("所有人")) return members;
    let best = "";
    for (const m of members) {
      const name = m.alias.toLowerCase();
      if (name.length > best.length && match(name)) best = name;
    }
    if (best) hits.add(best);
  }
  return members.filter((m) => hits.has(m.alias.toLowerCase()));
}

// If one AI is busy, unaddressed input goes to that AI. Explicit delivery to
// another member always wins. @all remains an independent group broadcast.
export function addressedRun(room?: Room, target = "", text = ""): RunSummary | undefined {
  const recipients = addressedMembers(room, target, text);
  if (recipients.length !== 1) return undefined;
  return room?.active_runs?.find((r) => r.member_id === recipients[0].id);
}

export function idleCallers(room?: Room) {
  return room?.members.filter((m) => !room.active_runs?.some((r) => r.member_id === m.id)) ?? [];
}

// Count just this run and its active descendants. A peer with the same
// root_id can be a sibling, so follow parent links rather than the room tree.
export function stopScope(run: RunSummary, rooms: Room[]) {
  const children = new Map<string, RunSummary[]>();
  for (const room of rooms) {
    for (const task of room.active_runs ?? []) {
      if (!task.parent_id) continue;
      const list = children.get(task.parent_id) ?? [];
      list.push(task);
      children.set(task.parent_id, list);
    }
  }
  const affected = [run];
  const seen = new Set([run.id]);
  let unnamed = 0;
  for (const parent of affected) {
    const active = children.get(parent.id) ?? [];
    // Pending terminal jobs and not-yet-published rooms have no title here.
    unnamed += Math.max(0, (parent.remaining ?? 0) - active.length);
    for (const child of active) {
      if (seen.has(child.id)) continue;
      seen.add(child.id);
      affected.push(child);
    }
  }
  return { count: affected.length + unnamed, titles: affected.slice(1).map(t => t.title || t.alias) };
}

export function isBusy(r?: Room) {
  return (
    !!r?.active_runs?.length ||
    ["working", "waiting_approval", "waiting_input", "waiting_children", "waiting_dependencies"].includes(
      r?.status ?? "",
    )
  );
}

// A reused group can have a second, unrelated question. Keep the exact
// question and addressee together all the way from the banner to the reply.
export function relatedQuestion(rooms: Room[], room?: Room) {
  if (!room) return undefined;
  const roots = new Set((room.active_runs ?? []).map((r) => r.root_id));
  for (const other of rooms) {
    if (other.id === room.id) continue;
    const run = other.active_runs?.find((a) => roots.has(a.root_id) && a.status === "waiting_input");
    if (run) return { room: other, run };
  }
}

// A room with a newer turn can still have this assignment live.
export function taskHistoryId(room?: Room, runId = "") {
  if (!room || !runId || room.last_run_id === runId || room.active_runs?.some((r) => r.id === runId))
    return "";
  return runId;
}

export function selectedCard(item: Message, room: Room | undefined, history: string) {
  if (!room || item.subthread_id !== room.id) return false;
  if (history) return item.run_id === history;
  return !taskHistoryId(room, item.run_id);
}

export function availableMembers(room: Room, rooms: Room[], agents: AgentProfile[]) {
  const members: Member[] = [];
  const seen = new Set<string>();
  const add = (m: Member) => {
    const key = m.agent_id || `${m.engine}/${m.model}/${m.alias.toLowerCase()}`;
    if (!seen.has(key)) members.push(m);
    seen.add(key);
  };
  room.members.forEach(add);
  let current = room;
  const visited = new Set([current.id]);
  while (current.parent_id && current.team_mode !== "off" && !visited.has(current.parent_id)) {
    visited.add(current.parent_id);
    const parent = rooms.find((r) => r.id === current.parent_id);
    if (!parent || parent.team_mode === "off") break;
    parent.members.forEach(add);
    current = parent;
  }
  if (room.team_mode === "roster") {
    agents.forEach((a) => add({ ...a, agent_id: a.id, alias: a.name, is_steward: false }));
  }
  return members;
}

// Don't deliver a half-written or unknown leading handle to the default
// teammate. A concrete recipient can still be chosen for literal @text.
export function missingMention(room: Pick<Room, "members"> | undefined, target: string, text: string) {
  if (!room || room.members.length < 2 || !text.includes("@")) return false;
  const prefix = mentionPrefix(text.trimEnd());
  if (prefix === "") return true;
  if (target) return false;
  if (
    prefix !== undefined &&
    !mentionedMembers(room.members, "@" + prefix).length &&
    room.members.some((m) => m.alias.toLowerCase().startsWith(prefix.toLowerCase()))
  )
    return true;
  return /^\s*@[\w.\-\u0080-\uffff]+(?:\s|$)/.test(text) && !mentionedMembers(room.members, text).length;
}

// Match the server's actual recipients even when the user hasn't pinned a target.
export function addressedMembers(room?: Room, target = "", text = ""): Member[] {
  if (!room || missingMention(room, target, text)) return [];
  const mentioned = text.includes("@") ? mentionedMembers(room.members, text) : [];
  if (mentioned.length) return mentioned;
  if (target === "all") return room.members;
  if (target) return room.members.filter((m) => m.id === target);
  const live = room.active_runs?.length === 1 ? room.active_runs[0].member_id : undefined;
  const member =
    room.members.find((m) => m.id === live) ??
    room.members.find((m) => m.id === room.follow_member_id) ??
    room.members.find((m) => m.id === room.steward_id) ??
    room.members.find((m) => m.is_steward) ??
    (room.members.length === 1 ? room.members[0] : undefined);
  return member ? [member] : [];
}

// Provenance is attached to the assignment, not to the room. One room can
// accept work from different callers and later host an unrelated chat.
export function conversationTurn(room: Room | undefined, messages: Message[], runId = "") {
  const live = room?.active_runs ?? [];
  const id = runId || (live.length === 1 ? live[0].id : room?.last_run_id);
  const active = (id && live.find((r) => r.id === id)) || undefined;
  let speaker = active?.member_id;
  let caller = active?.caller_alias;
  let source = active?.caller_room_id;
  if (id && (!active || !caller)) {
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (m.run_id !== id) continue;
      if (!speaker && m.author_kind === "bot") speaker = m.member_id;
      if ((m.author_kind === "user" || m.author_kind === "relay") && m.caller_alias && m.source_room_id) {
        caller = m.caller_alias;
        source = m.source_room_id;
        break;
      }
    }
  }
  return { speaker: room?.members.find((m) => m.id === speaker), caller, source, active };
}

// Keep old, generated UI labels readable without changing stored titles.
export function conversationTitle(room?: Room) {
  if (!room) return "";
  if (room.parent_id && room.title === room.members[0]?.alias + " 子区") {
    return room.members[0].alias;
  }
  return room.title;
}

export function roomLabel(room: Room | undefined, rooms: Room[]) {
  if (!room) return "";
  const title = conversationTitle(room);
  const duplicate = rooms.some((r) => r.id !== room.id && conversationTitle(r) === title);
  return duplicate ? title + " · " + room.id.slice(-4) : title;
}

// The sidebar renders several labels per row. Count collisions once for the
// whole snapshot instead of scanning all rooms for each visible label.
export function roomLabels(rooms: Room[]) {
  const seen = new Set<string>();
  const duplicates = new Set<string>();
  for (const room of rooms) {
    const name = conversationTitle(room);
    if (seen.has(name)) duplicates.add(name);
    seen.add(name);
  }
  return (room?: Room) => {
    const name = conversationTitle(room);
    return room && duplicates.has(name) ? name + " · " + room.id.slice(-4) : name;
  };
}

export function shortTitle(text: string, limit = 26) {
  const chars = Array.from(text.trim().replace(/\s+/g, " "));
  return chars.length <= limit ? chars.join("") : chars.slice(0, limit).join("") + "…";
}

export function runHistory(messages: import("./types").Message[], id: string) {
  return messages.filter(
    (m) =>
      m.run_id === id || !!m.deliveries?.[id] || (m.author_kind === "subthread" && m.source_run_id === id),
  );
}

// Every room summary is included in the sidebar stream. This index avoids
// opening additional subscriptions or downloading unrelated conversations.
export function needsAttention(run: RunSummary) {
  return run.status === "waiting_input" || !!run.approval_count;
}

// Badges count decisions, even when a single run requested several commands.
export function attentionCount(entries: { run: RunSummary }[]) {
  return entries.reduce(
    (n, { run }) => n + (run.approval_count ?? 0) + (run.status === "waiting_input" ? 1 : 0),
    0,
  );
}

export function activity(rooms: Room[], now = Date.now()) {
  return rooms
    .flatMap((room) => (room.active_runs ?? []).map((run) => ({ room, run })))
    .sort((a, b) => {
      const waitingA = needsAttention(a.run);
      const waitingB = needsAttention(b.run);
      if (waitingA !== waitingB) return waitingA ? -1 : 1;
      if (!waitingA) {
        const lag = quietMinutes(b.run.status, b.run.activity_at, now) - quietMinutes(a.run.status, a.run.activity_at, now);
        if (lag) return lag;
      }
      const ta = Date.parse(a.run.waiting_since || a.room.updated_at);
      const tb = Date.parse(b.run.waiting_since || b.room.updated_at);
      return (waitingA ? ta - tb : tb - ta) || a.run.id.localeCompare(b.run.id);
    });
}

export type FocusTarget = { room: string; view: "side" | "window" | "tiles"; message: string };

// Flatten paired Markdown in one-line previews only. Preserve code content,
// operators, file_name tokens and the full original transcript.
export function plainPreview(text: string) {
  return text
    .replace(/^[ \t]{0,3}(?:\x60{3,}|~{3,})[^\r\n]*$/gm, "")
    .replace(/^\s{0,3}#{1,6}\s+/gm, "")
    .replace(/\[([^\]\n]+)\]\((?:https?|file):\/\/[^\s)]*(?:\)|$)/g, "$1")
    .replace(/`([^`\n]+)`/g, "$1")
    .replace(/\*\*([^\n*]+)\*\*/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
}

// The native input reports its wrapped text height at the current width.
// Keep a little room for the caret and cap large drafts to preserve history.
export function composerHeight(
  textHeight: number,
  layout: "main" | "pane" | "compact",
  value = "",
  width = 0,
) {
  const min = 22;
  const max = layout === "main" ? 122 : layout === "compact" ? 72 : 132;
  if (width && !value) return min;
  let height = Math.ceil(textHeight) + 2;
  // A live resize can change the measured width before the host sends a
  // new content height, even after the first wrap. Reserve enough lines
  // while waiting for it. Stop at the cap, including for long pastes.
  if (width > 0 && value) {
    let rows = 1, x = 0;
    const em = layout === "main" ? 15 : 14;
    for (const c of value) {
      const advance = c.charCodeAt(0) >= 0x2e80 ? em : em / 2;
      if (c === "\n" || (x > 0 && x + advance > width)) {
        rows++;
        x = 0;
      }
      if (c !== "\n") x += advance;
      if (rows * 20 + 2 >= max) return max;
    }
    height = Math.max(Number.isFinite(height) ? height : min, rows * 20 + 2);
  }
  return Math.max(min, Math.min(max, Number.isFinite(height) ? height : min));
}

export function sameAgent(a: Member, b: Member) {
  if (a.engine !== b.engine || a.model !== b.model || (a.endpoint_id ?? "") !== (b.endpoint_id ?? ""))
    return false;
  if (a.agent_id || b.agent_id) return !!a.agent_id && a.agent_id === b.agent_id;
  return a.alias.toLowerCase() === b.alias.toLowerCase();
}
