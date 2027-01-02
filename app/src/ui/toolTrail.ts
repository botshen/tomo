import type { Message } from "../types";

export type ToolStage = { title: string; at: string };
const empty: ToolStage[] = [];

// The stream sends snapshots, not distinct tool IDs. Count only reported
// usage. Keep a bounded, in-memory trail of observed stage transitions.
export function createToolTrail() {
  const histories = new Map<string, { last: string; rows: ToolStage[] }>();
  const key = (m: Message) => m.room_id + "/" + m.id;
  function observe(m: Message, now?: Date) {
    if (m.trace || m.author_kind !== "bot" || m.status !== "streaming") return;
    const id = key(m);
    const previous = histories.get(id);
    const stage = m.stage?.trim() ?? "";
    if (previous?.last === stage) return;
    if (!/^正在(执行|调用工具|查阅源码|联系同伴)/.test(stage)) {
      if (previous) previous.last = stage;
      return;
    }
    const at = (now ?? new Date()).toTimeString().slice(0, 8);
    const title = stage.replace(/^正在执行\s+/, "").replace(/…$/, "");
    const rows = [...(previous?.rows ?? []).slice(-59), { title, at }];
    histories.delete(id);
    histories.set(id, { last: stage, rows });
    if (histories.size > 80) histories.delete(histories.keys().next().value!);
  }
  return { observe, read: (m: Message) => histories.get(key(m))?.rows ?? empty };
}

export const toolTrail = createToolTrail();

export interface ToolRecord {
  id: string;
  name: string;
  target?: string;
  lines?: string;
  added?: number;
  removed?: number;
  has_detail?: boolean;
  started: string;
  state: string;
  elapsed_ms?: number;
  result_bytes?: number;
  exit_code?: number;
}

export interface ToolDetail {
  kind?: "diff" | "command" | "search" | "read" | "other";
  summary?: string;
  diff?: string;
  output?: string;
}

export interface ThoughtSpan {
  start: number;
  end: number;
  after_tool: number;
  started?: string;
}

export interface PlanStep {
  label: string;
  status: "pending" | "in_progress" | "completed";
}

export interface RequestTrace {
  attempt: number;
  round: number;
  started: string;
  engine: string;
  model?: string;
  gateway?: string;
  phase: string;
  status?: number;
  sent_ms?: number;
  headers_ms?: number;
  first_ms?: number;
  elapsed_ms?: number;
  issue?: string;
}

export interface TurnTrace {
  requests?: RequestTrace[];
  tools?: ToolRecord[];
  thoughts?: ThoughtSpan[];
  plan?: PlanStep[];
  dropped?: number;
}

/**
 * Deduplicates consecutive repeated tokens in tool targets (e.g. ACP tool
 * updates that emit "runs.go runs.go") and normalizes spacing.
 */
export function cleanToolTarget(target?: string): string {
  const trimmed = (target ?? "").trim();
  if (!trimmed) return "";
  const parts = trimmed.split(/\s+/);
  const deduped: string[] = [];
  for (const part of parts) {
    if (deduped.length === 0 || deduped[deduped.length - 1] !== part) {
      deduped.push(part);
    }
  }
  return deduped.join(" ");
}

export function formatToolDuration(ms?: number): string {
  if (ms == null || ms < 0) return "";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const mins = Math.floor(ms / 60_000);
  const secs = Math.round((ms % 60_000) / 1000);
  return `${mins}m${secs}s`;
}

export function formatByteSize(bytes?: number): string {
  if (bytes == null || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function formatCharCount(len: number, english: boolean): string {
  const compact = len >= 1000 ? `${(len / 1000).toFixed(1)}k` : String(len);
  return english ? `${compact} chars` : `${compact} 字`;
}

/**
 * Returns the tail excerpt of a long reasoning trace aligned to a clean
 * newline or word boundary so the preview never starts mid-word ("…ation").
 */
export function formatThinkingPreview(
  text: string,
  maxChars = 480,
): { preview: string; truncated: boolean } {
  const clean = text.trim();
  if (clean.length <= maxChars) return { preview: clean, truncated: false };
  const rawTail = clean.slice(-maxChars);
  // Prefer starting at a newline within the first 120 chars of the tail,
  // otherwise advance past any partial ASCII word to the next whitespace.
  const nl = rawTail.indexOf("\n");
  let start = 0;
  if (nl >= 0 && nl <= 120 && rawTail.length - nl > 140) {
    start = nl + 1;
  } else {
    const ws = rawTail.search(/\s/);
    if (ws >= 0 && ws <= 40 && rawTail.length - ws > 140) {
      start = ws + 1;
    }
  }
  const body = rawTail.slice(start).trimStart();
  return { preview: "… " + body, truncated: true };
}

export interface LiveActivity {
  kind: "tool" | "thinking" | "connecting" | "writing";
  label: string;
  since?: string;
}

/**
 * Resolves what a streaming message is actually doing right now so the UI
 * never falls back to a blind "Generating…" dot while waiting on a shell
 * command, tool call, reasoning pass, or gateway retry.
 */
export function describeLiveActivity(
  msg: Pick<Message, "stage" | "created_at" | "trace">,
  english: boolean,
  formatStage: (stage: string) => string = (s) => s,
): LiveActivity {
  const tools = msg.trace?.tools ?? [];
  for (let i = tools.length - 1; i >= 0; i--) {
    const t = tools[i];
    if (t.state !== "running") continue;
    const rawName = (t.name || "").replace(/^mcp__tomo__/, "").toLowerCase();
    const target = cleanToolTarget(t.target) || rawName || (english ? "tool" : "工具");
    let label: string;
    if (rawName === "read" || rawName === "tomo_files" || rawName === "view" || rawName === "list" || rawName === "ls") {
      label = english ? `Reading ${target}` : `正在读取 ${target}`;
    } else if (rawName === "grep" || rawName === "search" || rawName === "find" || rawName === "glob") {
      label = english ? `Searching ${target}` : `正在搜索 ${target}`;
    } else if (rawName === "execute" || rawName === "bash" || rawName === "shell" || rawName === "tomo_terminal" || rawName === "run") {
      label = english ? `Running ${target}` : `正在执行 ${target}`;
    } else if (rawName === "edit" || rawName === "write" || rawName === "patch" || rawName === "replace") {
      label = english ? `Editing ${target}` : `正在修改 ${target}`;
    } else if (rawName === "tomo_delegate") {
      label = english ? "Delegating tasks" : "正在委派协作";
    } else if (rawName === "tomo_verify") {
      label = english ? "Verifying evidence" : "正在复核证据";
    } else {
      label = english ? `Calling ${target}` : `正在调用 ${target}`;
    }
    return { kind: "tool", label, since: t.started || msg.created_at };
  }

  const stage = (msg.stage ?? "").trim();
  if (/思考|thinking/i.test(stage)) {
    return { kind: "thinking", label: formatStage(stage), since: msg.created_at };
  }
  if (!stage || stage === "回复中…" || stage === "正在回复…" || /^writing/i.test(stage)) {
    return { kind: "writing", label: english ? "Writing…" : "正在回复…", since: msg.created_at };
  }
  return { kind: "connecting", label: formatStage(stage), since: msg.created_at };
}

type LiveOutput = Pick<Message, "completion_tokens" | "live_tps" | "live_at_ms">;
type FinalOutput = Pick<Message, "elapsed_ms" | "completion_tokens" | "usage" | "tps">;

// The backend samples before coalescing events. Never reconstruct a live
// speed from the age of a message or a delayed parent-card snapshot.
export function formatLiveMetrics(m: LiveOutput, now: number, paused = false): string {
  const tokens = m.completion_tokens ?? 0;
  if (!Number.isFinite(tokens) || tokens <= 0) return "";
  const count = "≈" + compactTokenNum(tokens) + " tok";
  const speed = m.live_tps ?? 0;
  const age = now - (m.live_at_ms ?? 0);
  if (paused || !m.live_at_ms || age < -1000 || age >= 3000 || !Number.isFinite(speed) || speed < 0.1 || speed > 10000) return count;
  return `${count} · ≈${speed.toFixed(1)} tok/s`;
}

// Pre-upgrade tps values may use a different count or clock. Always derive
// the average from the same output and elapsed time as the visible footer.
export function formatFinalOutput(m: FinalOutput, english: boolean, explain = false): string {
  const reported = m.usage?.output_tokens;
  const exact = reported != null && Number.isFinite(reported) && reported >= 0;
  const tokens = exact ? reported : m.completion_tokens ?? 0;
  if (!Number.isFinite(tokens) || tokens < 0 || (!exact && tokens === 0)) return "";
  const prefix = exact ? "" : "≈";
  const count = prefix + compactTokenNum(tokens) + " tok";
  const ms = m.elapsed_ms ?? 0;
  if (ms < 100 || tokens === 0) return count;
  const speed = (tokens * 1000) / ms;
  if (!Number.isFinite(speed) || speed < 0.1) return count;
  const pace = speed >= 100 ? Math.round(speed) : speed.toFixed(1);
  const note = explain ? (english ? " · includes waits and tools" : " · 含首包等待和工具调用") : "";
  return `${count} · ${english ? "avg" : "均速"} ${prefix}${pace} tok/s${note}`;
}

/**
 * Compact elapsed timer ("68s", "1m12s") and live overview line
 * ("≈13.2k tok · ≈191.9 tok/s · 工具 56 次 · 已查看 api.ts") for a child
 * assignment row in CollaborationCard.
 */
export function formatTaskCardTelemetry(
  msg: Pick<
    Message,
    | "subthread_status"
    | "created_at"
    | "task_started_at"
    | "task_tool_calls"
    | "task_overview"
    | "completion_tokens"
    | "usage"
    | "live_tps"
    | "live_at_ms"
    | "elapsed_ms"
    | "tps"
  >,
  now: number,
  english: boolean,
): { elapsed: string; summary: string } {
  const working = msg.subthread_status === "working";
  let elapsed = "";
  if (working) {
    const start = Date.parse(msg.task_started_at ?? msg.created_at ?? "");
    if (Number.isFinite(start)) {
      const secs = Math.floor(Math.max(0, now - start) / 1000);
      if (secs >= 1) {
        elapsed = secs < 60 ? `${secs}s` : `${Math.floor(secs / 60)}m${secs % 60}s`;
      }
    }
  } else if (msg.elapsed_ms && msg.elapsed_ms > 0) {
    elapsed = formatToolDuration(msg.elapsed_ms);
  }

  const parts: string[] = [];
  const output = working ? formatLiveMetrics(msg, now) : formatFinalOutput(msg, english);
  if (output) parts.push(output);
  if (msg.task_tool_calls && msg.task_tool_calls > 0) {
    parts.push(english ? `${msg.task_tool_calls} tools` : `工具 ${msg.task_tool_calls} 次`);
  }
  if (working && msg.task_overview) {
    parts.push(msg.task_overview);
  }
  return { elapsed, summary: parts.join(" · ") };
}

function compactTokenNum(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(n);
}

/**
 * Formats high-signal post-turn telemetry for the message footer so elapsed
 * time, token count, speed, cache reads and context occupancy remain visible
 * after a reply finishes (full diagnostics stay in the hover tooltip).
 */
export function formatMessageFooter(
  m: FinalOutput,
  english: boolean,
  compact = false,
): string {
  const parts: string[] = [];
  if (m.elapsed_ms && m.elapsed_ms > 0) {
    parts.push(formatToolDuration(m.elapsed_ms));
  }
  const output = formatFinalOutput(m, english);
  if (output) parts.push(output);
  if (compact && output) return parts.join(" · ");
  const cacheRead = m.usage?.cache_read_tokens ?? 0;
  if (cacheRead > 0) {
    parts.push((english ? "cache " : "缓存 ") + compactTokenNum(cacheRead));
  }
  const ctx = m.usage?.context_used ?? 0;
  if (ctx > 0) {
    parts.push((english ? "ctx " : "上下文 ") + compactTokenNum(ctx));
  }
  return parts.join(" · ");
}

/**
 * Produces a concise single-line snippet of the latest reasoning text for the
 * collapsed ThinkingBlock header row.
 */
export function thinkingHeaderSnippet(text: string, maxChars = 64): string {
  const clean = text.replace(/\s+/g, " ").trim();
  if (!clean) return "";
  if (clean.length <= maxChars) return clean;
  const tail = clean.slice(-maxChars);
  const ws = tail.search(/\s/);
  const body = ws >= 0 && ws <= 18 && tail.length - ws > 20 ? tail.slice(ws + 1).trimStart() : tail;
  return "…" + body;
}

export type ToolKind = "read" | "search" | "run" | "edit" | "other";

export function toolKind(name: string): ToolKind {
  const n = (name || "").replace(/^mcp__tomo__/, "").toLowerCase();
  if (n === "read" || n === "tomo_files" || n === "view" || n === "list" || n === "ls") return "read";
  if (n === "grep" || n === "search" || n === "find" || n === "glob" || n === "websearch") return "search";
  if (n === "execute" || n === "bash" || n === "shell" || n === "tomo_terminal" || n === "run" || n === "commandexecution") return "run";
  if (n === "edit" || n === "write" || n === "patch" || n === "replace" || n === "filechange" || n === "edit_file" || n === "write_file" || n === "multiedit") return "edit";
  return "other";
}

export interface ToolRun {
  key: string;
  items: ToolRecord[];
}

/**
 * Folds consecutive successful calls of the same tool into one run, so a long
 * read or search sweep collapses to a single "读取 · 5 次" row. Running and
 * failed calls always stay visible on their own, and order is preserved.
 */
export function foldToolRuns(rows: ToolRecord[], minRun = 3): ToolRun[] {
  const out: ToolRun[] = [];
  let i = 0;
  while (i < rows.length) {
    const head = rows[i];
    let j = i + 1;
    if (head.state === "completed") {
      const name = (head.name || "").toLowerCase();
      while (j < rows.length && rows[j].state === "completed" && (rows[j].name || "").toLowerCase() === name) j++;
    }
    const span = rows.slice(i, j);
    if (span.length >= minRun) {
      out.push({ key: "run:" + head.id, items: span });
    } else {
      for (const row of span) out.push({ key: row.id, items: [row] });
    }
    i = j;
  }
  return out;
}

/** "a.go, b.go +3" for a folded run, deduplicating repeated targets. */
export function summarizeRunTargets(items: ToolRecord[], shown = 2): string {
  const seen: string[] = [];
  for (const item of items) {
    const t = cleanToolTarget(item.target);
    if (t && !seen.includes(t)) seen.push(t);
  }
  if (!seen.length) return "";
  const head = seen.slice(0, shown).join(", ");
  return seen.length > shown ? `${head} +${seen.length - shown}` : head;
}

/**
 * The anchor above a turn's activity: how long the agent has been working, or
 * how long the finished turn took, independent of the tool count.
 */
export function turnDurationLabel(
  msg: Pick<Message, "status" | "created_at" | "elapsed_ms">,
  now: number,
  english: boolean,
): string {
  if (msg.status === "waiting" || msg.status === "streaming") {
    const start = Date.parse(msg.created_at ?? "");
    if (!Number.isFinite(start)) return "";
    const secs = Math.floor(Math.max(0, now - start) / 1000);
    if (secs < 1) return "";
    const fmt = secs < 60 ? `${secs}s` : `${Math.floor(secs / 60)}m${secs % 60}s`;
    return (english ? "Working " : "已处理 ") + fmt;
  }
  const took = formatToolDuration(msg.elapsed_ms && msg.elapsed_ms > 0 ? msg.elapsed_ms : undefined);
  if (!took) return "";
  if (msg.status === "cancelled") return (english ? "Stopped after " : "已停止 · ") + took;
  if (msg.status === "error") return (english ? "Interrupted after " : "已中断 · ") + took;
  return (english ? "Took " : "用时 ") + took;
}

/**
 * Extracts a clean opening headline for a completed/interleaved thought step
 * (never starting mid-sentence with "..."), stripping markdown markers.
 */
export function thoughtStepHeadline(text: string, maxChars = 64): string {
  const firstLine = text
    .split(/\r?\n/)
    .map((l) => l.replace(/^[#>*\-\s`]+/, "").replace(/[`*_]+/g, "").trim())
    .find(Boolean) ?? "";
  const clean = firstLine.replace(/\s+/g, " ").trim();
  if (!clean) return "";
  if (clean.length <= maxChars) return clean;
  const slice = clean.slice(0, maxChars);
  const cut = slice.lastIndexOf(" ");
  return (cut > maxChars * 0.55 ? slice.slice(0, cut) : slice).trimEnd() + "…";
}

export type TimelineEntry =
  | { type: "thought"; key: string; text: string; snippet: string; durationSec?: number; started?: string }
  | { type: "run"; key: string; run: ToolRun };

/**
 * Interleaves ThoughtSpan slices (UTF-16 offsets into message.thinking) with
 * folded tool runs in chronological order for the visible tool slice
 * [windowStart, windowEnd).
 */
export function buildInterleavedTimeline(
  runs: ToolRun[],
  thoughts: ThoughtSpan[] | undefined,
  thinking: string | undefined,
  windowStart: number,
  windowEnd: number,
  includeTrailing: boolean,
): TimelineEntry[] {
  if (!thoughts?.length || !thinking) {
    return runs.map((run) => ({ type: "run", key: run.key, run }));
  }
  const out: TimelineEntry[] = [];
  const emitted = new Set<number>();
  const pushThoughtsUpTo = (pos: number, minPos: number, nextStarted?: string) => {
    for (let i = 0; i < thoughts.length; i++) {
      if (emitted.has(i)) continue;
      const sp = thoughts[i];
      if (sp.after_tool < minPos || sp.after_tool > pos) continue;
      emitted.add(i);
      const raw = thinking.slice(sp.start, sp.end).trim();
      if (!raw) continue;
      let durationSec: number | undefined;
      if (sp.started && nextStarted) {
        const a = Date.parse(sp.started);
        const b = Date.parse(nextStarted);
        if (Number.isFinite(a) && Number.isFinite(b) && b > a) {
          const secs = Math.round((b - a) / 1000);
          if (secs >= 1 && secs < 3600) durationSec = secs;
        }
      }
      out.push({
        type: "thought",
        key: `thought:${sp.after_tool}:${sp.start}`,
        text: raw,
        snippet: thoughtStepHeadline(raw, 64),
        durationSec,
        started: sp.started,
      });
    }
  };

  let cursor = windowStart;
  for (const run of runs) {
    pushThoughtsUpTo(cursor, windowStart, run.items[0]?.started);
    out.push({ type: "run", key: run.key, run });
    cursor += run.items.length;
  }
  if (includeTrailing) {
    pushThoughtsUpTo(Number.MAX_SAFE_INTEGER, windowStart);
  } else {
    pushThoughtsUpTo(windowEnd, windowStart);
  }
  return out;
}

export function summarizePlanProgress(plan?: PlanStep[]): {
  completed: number;
  total: number;
  activeLabel: string;
} {
  if (!plan?.length) return { completed: 0, total: 0, activeLabel: "" };
  let completed = 0;
  let activeLabel = "";
  for (const step of plan) {
    if (step.status === "completed") completed++;
    else if (step.status === "in_progress" && !activeLabel) activeLabel = step.label;
  }
  return { completed, total: plan.length, activeLabel };
}

export interface DiffLine {
  kind: "add" | "del" | "meta" | "ctx";
  text: string;
}

export function parseDiffLines(diff: string): DiffLine[] {
  if (!diff) return [];
  return diff.split("\n").map((line) => {
    if (line.startsWith("+++") || line.startsWith("---") || line.startsWith("@@") || line.startsWith("…")) {
      return { kind: "meta", text: line };
    }
    if (line.startsWith("+")) return { kind: "add", text: line };
    if (line.startsWith("-")) return { kind: "del", text: line };
    return { kind: "ctx", text: line };
  });
}

export interface FileTypeBadge {
  label: string;
  tone: "blue" | "sky" | "cyan" | "amber" | "emerald" | "indigo" | "muted";
}

/**
 * Extracts a compact file-type tag (TS / TSX / GO / JSON / SH / MD) from a
 * tool target such as "read ExecutionDetails.tsx" or "bridge.go".
 */
export function fileTypeBadge(target?: string): FileTypeBadge | null {
  const clean = cleanToolTarget(target);
  if (!clean) return null;
  const match = clean.match(/\.([a-zA-Z0-9]+)(?:\s|$)/);
  if (!match) return null;
  switch (match[1].toLowerCase()) {
    case "ts":
      return { label: "TS", tone: "blue" };
    case "tsx":
    case "jsx":
      return { label: "TSX", tone: "sky" };
    case "js":
    case "mjs":
    case "cjs":
      return { label: "JS", tone: "amber" };
    case "go":
      return { label: "GO", tone: "cyan" };
    case "json":
    case "toml":
    case "yaml":
    case "yml":
      return { label: match[1].toUpperCase().slice(0, 4), tone: "amber" };
    case "sh":
    case "zsh":
    case "bash":
      return { label: "SH", tone: "emerald" };
    case "css":
    case "scss":
      return { label: "CSS", tone: "indigo" };
    case "py":
      return { label: "PY", tone: "amber" };
    case "rs":
      return { label: "RS", tone: "amber" };
    case "md":
      return { label: "MD", tone: "muted" };
    default:
      return null;
  }
}

export interface ChangedFileItem {
  id: string;
  target: string;
  added: number;
  removed: number;
  has_detail: boolean;
}

export interface ChangedFilesSummary {
  count: number;
  added: number;
  removed: number;
  files: ChangedFileItem[];
}

/**
 * Aggregates all edited/written files across a turn for the bottom summary card
 * ("已更改 N 个文件 +125 -99 ›").
 */
export function summarizeChangedFiles(tools?: ToolRecord[]): ChangedFilesSummary {
  if (!tools?.length) return { count: 0, added: 0, removed: 0, files: [] };
  const byFile = new Map<string, ChangedFileItem>();
  for (const t of tools) {
    if (toolKind(t.name) !== "edit" && (t.added ?? 0) === 0 && (t.removed ?? 0) === 0) continue;
    const target = cleanToolTarget(t.target) || t.name;
    if (!target) continue;
    const prev = byFile.get(target);
    if (prev) {
      prev.added += t.added ?? 0;
      prev.removed += t.removed ?? 0;
      if (t.has_detail) {
        prev.id = t.id;
        prev.has_detail = true;
      }
    } else {
      byFile.set(target, {
        id: t.id,
        target,
        added: t.added ?? 0,
        removed: t.removed ?? 0,
        has_detail: !!t.has_detail,
      });
    }
  }
  const files = [...byFile.values()];
  let added = 0;
  let removed = 0;
  for (const f of files) {
    added += f.added;
    removed += f.removed;
  }
  return { count: files.length, added, removed, files };
}
