import { reqJSON } from "./api";

export interface LocalTerminal {
  id: string;
  room_id: string;
  title: string;
  shell: string;
  directory: string;
  cols: number;
  rows: number;
  owner_run?: string;
  job?: boolean;
  stopped?: boolean;
  ended: boolean;
  exit_code: number;
}
export type TerminalFrame = {
  id: string;
  from: number;
  next: number;
  data: string;
  reset?: boolean;
  missing?: boolean;
  ended: boolean;
  exit_code: number;
};

async function request<T>(path: string, method = "GET", body?: unknown, signal?: AbortSignal) {
  return reqJSON<T>("/api/terminals" + path, {
    method,
    headers: { "X-Tomo-Terminal": "interactive" },
    signal,
    ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
  });
}

export const terminalAPI = {
  list: (room: string) =>
    request<{ terminals: LocalTerminal[]; allowed: boolean; ask?: boolean }>(
      "?room=" + encodeURIComponent(room),
    ),
  create: (room: string, profile = false) =>
    request<{ terminal: LocalTerminal }>("", "POST", { room_id: room, profile }),
  exec: (room: string, command: string) =>
    request<{ terminal: LocalTerminal }>("/exec", "POST", { room_id: room, command }),
  allow: (room: string, enabled: boolean, ask = false) =>
    request<{ allowed: boolean; ask: boolean }>("/access", "PATCH", { room_id: room, enabled, ask }),
  resize: (id: string, cols: number, rows: number) =>
    request("/" + id + "/resize", "POST", { cols, rows }),
  input: (id: string, data: string) => request("/" + id + "/input", "POST", { data }),
  close: (id: string) => request("/" + id, "DELETE"),
  watch: (cursors: Record<string, number>, signal: AbortSignal) =>
    request<{ frames: TerminalFrame[] }>("/watch", "POST", { cursors }, signal),
};

// Keep keyboard traffic ordered, batch adjacent input, and never replay writes
// after connection loss. Split large pastes on a whole Unicode character.
export function terminalInput(send: (text: string) => Promise<unknown>, onError: (e: unknown) => void) {
  let pending = "";
  let sending = false;
  let alive = true;
  const drain = async () => {
    sending = true;
    try {
      while (alive && pending) {
        let n = Math.min(16000, pending.length);
        if (
          n < pending.length &&
          pending.charCodeAt(n - 1) >= 0xd800 &&
          pending.charCodeAt(n - 1) <= 0xdbff
        )
          n--;
        const data = pending.slice(0, n);
        pending = pending.slice(n);
        await send(data);
      }
    } catch (e) {
      pending = "";
      if (alive) onError(e);
    } finally {
      sending = false;
    }
  };
  return {
    write(data: string) {
      if (!alive) return;
      pending += data;
      if (!sending) void drain();
    },
    dispose() {
      alive = false;
      pending = "";
    },
  };
}

type Reader = { offset: number; write: (frame: TerminalFrame) => void; fail: (error: unknown) => void };

// One long poll serves all visible terminals, no matter how many native
// windows are open. A hidden pane simply replays bounded scrollback on mount.
export function createTerminalStream(poll = terminalAPI.watch) {
  const readers = new Map<string, Reader>();
  let current: AbortController | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const connect = async () => {
    if (!readers.size) return;
    const client = new AbortController();
    current = client;
    const cursors: Record<string, number> = {};
    readers.forEach((r, id) => {
      cursors[id] = r.offset;
    });
    let delay = 0;
    try {
      const { frames } = await poll(cursors, client.signal);
      if (current !== client || client.signal.aborted) return;
      for (const frame of frames) {
        const reader = readers.get(frame.id);
        if (!reader) continue;
        if (!frame.reset && !frame.missing && frame.from !== reader.offset) {
          reader.offset = 0;
          reader.write({ ...frame, data: "", reset: true, ended: false });
          continue;
        }
        reader.offset = frame.next;
        if (frame.ended || frame.missing) readers.delete(frame.id);
        reader.write(frame);
      }
    } catch (err) {
      if (client.signal.aborted) return;
      readers.forEach((reader) => reader.fail(err));
      delay = 1500;
    }
    if (current === client && !client.signal.aborted && readers.size)
      timer = setTimeout(() => void connect(), delay);
  };
  const restart = () => {
    current?.abort();
    current = undefined;
    clearTimeout(timer);
    if (readers.size) timer = setTimeout(() => void connect(), 0);
  };
  return (id: string, write: Reader["write"], fail: Reader["fail"]) => {
    const reader: Reader = { offset: 0, write, fail };
    readers.set(id, reader);
    restart();
    return () => {
      if (readers.get(id) !== reader) return;
      readers.delete(id);
      restart();
    };
  };
}

// Use the emulator's rendered screen, not PTY bytes (which can include
// escapes, erased input and alternate screen programs). Nothing is sent here.
export function terminalLines(screen: string) {
  const lines = screen.replace(/\r\n?/g, "\n").split("\n");
  while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
  return lines.slice(-160).map((line, index) => ({
    number: Math.max(0, lines.length - 160) + index + 1,
    text: line.replace(/[\x00-\x08\x0B-\x1F\x7F]/g, "").trimEnd(),
  }));
}

export function quoteOutput(title: string, text: string) {
  // Use plain quoted lines, including for embedded Markdown fences.
  const caption = title.replace(/[\r\n]+/g, " ").trim();
  return (
    (caption + "\n" + text.replace(/\r\n?/g, "\n").trimEnd())
      .split("\n")
      .map((s) => "> " + s)
      .join("\n") + "\n\n"
  );
}

// The two most recently chosen tabs determine a split. A hidden or closed
// secondary session should never replace the selected pane's input owner.
export function terminalPair(
  sessions: LocalTerminal[],
  recent: string[],
  split: boolean,
  windows: string[],
) {
  const position = new Map([...new Set(recent)].map((id, i) => [id, i]));
  const ordered = [...sessions]
    .reverse()
    .sort((a, b) => (position.get(a.id) ?? position.size) - (position.get(b.id) ?? position.size));
  const selected = ordered[0];
  if (!selected) return [];
  const other = split && ordered.slice(1).find((t) => !windows.includes(t.id));
  return (other ? [selected, other] : [selected]).map((t) => ({
    ...t,
    detached: windows.includes(t.id),
  }));
}
