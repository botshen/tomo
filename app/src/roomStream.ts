import { batch } from "nsh";
import type { Message, Room } from "./types";

export type StorageIssue = "" | "pending" | "unreadable";

export type RoomEvent =
  | { type: "output_rate"; room_id: string; output_tps: number; output_at_ms: number }
  | { type: "observer_changed"; room_id: string }
  | { type: "storage_changed"; room_id: string; storage?: StorageIssue }
  | {
      type: "snapshot";
      storage?: StorageIssue;
      room_id: string;
      rooms?: Room[];
      messages?: Message[];
      histories?: Record<string, Message[] | null>;
      observer_rooms?: string[];
    }
  | { type: "terminal_changed"; room_id: string; terminal_id?: string; view?: "side" | "window" }
  | { type: "open_rooms"; room_id: string; room_ids: string[]; view: "window" | "side" | "tiles" }
  | {
      type: "open_room";
      room_id: string;
      message_id?: string;
      view: "main" | "window" | "side" | "tiles";
    }
  | { type: "room_updated"; room_id: string; room: Room }
  | { type: "message_upsert"; room_id: string; message: Message };

// A fetch chunk may split a UTF-8 character, a line ending, or an event.
export function eventDecoder(emit: (event: RoomEvent) => void) {
  const decoder = new TextDecoder();
  let tail = "";
  let data: string[] = [];
  return (chunk: Uint8Array) => {
    const lines = (tail + decoder.decode(chunk, { stream: true })).split("\n");
    tail = lines.pop() ?? "";
    for (const raw of lines) {
      const line = raw.replace(/\r$/, "");
      if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
      if (!line && data.length) {
        const event = JSON.parse(data.join("\n")) as RoomEvent;
        data = [];
        emit(event);
      }
    }
  };
}

export function watchRoom(
  url: string,
  emit: (event: RoomEvent) => void,
  fallback: (signal: AbortSignal) => Promise<RoomEvent>,
  request: typeof fetch = fetch,
  onConnection?: (online: boolean) => void,
) {
  let stopped = false;
  let delay = 1000;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let timeout: ReturnType<typeof setTimeout> | undefined;
  let controller: AbortController;
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
  const abort = () => {
    controller.abort();
    if (reader) void reader.cancel().catch(() => {});
    reader = undefined;
  };
  const connect = async () => {
    controller = new AbortController();
    const resetTimeout = (ms: number) => {
      clearTimeout(timeout);
      timeout = setTimeout(abort, ms);
    };
    resetTimeout(10000);
    try {
      const res = await request(url, {
        signal: controller.signal,
        headers: { Accept: "text/event-stream" },
      });
      if (!res.ok || !res.body || stopped) throw new Error("SSE unavailable");
      reader = res.body.getReader();
      const decode = eventDecoder((event) => {
        if (stopped) return;
        if (event.type === "snapshot") {
          delay = 1000;
          onConnection?.(true);
        }
        emit(event);
      });
      while (!stopped && reader) {
        const chunk = await reader.read();
        if (chunk.done || stopped) break;
        resetTimeout(45000); // tomod sends a heartbeat every 20 seconds
        // Opening a chat changes the subscription. Finish delivering the
        // other events already in this chunk before effects reconnect it.
        batch(() => decode(chunk.value));
      }
    } catch {
      // Network failure or invalid frame: recover from a fresh snapshot below.
    } finally {
      clearTimeout(timeout);
      abort();
    }
    if (stopped) return;
    onConnection?.(false);
    controller = new AbortController();
    resetTimeout(8000);
    try {
      const snapshot = await fallback(controller.signal);
      if (!stopped) emit(snapshot);
    } catch {
      // The daemon may still be restarting.
    } finally {
      clearTimeout(timeout);
    }
    if (stopped) return;
    retry = setTimeout(() => void connect(), delay);
    delay = Math.min(delay * 2, 15000);
  };
  void connect();
  return () => {
    stopped = true;
    clearTimeout(timeout);
    clearTimeout(retry);
    abort();
  };
}
