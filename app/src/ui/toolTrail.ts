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
  started: string;
  state: string;
  elapsed_ms?: number;
  result_bytes?: number;
  exit_code?: number;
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
