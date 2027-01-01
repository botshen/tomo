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
