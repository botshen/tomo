import { batch } from "nsh";
import type { RoomEvent } from "../roomStream";
import type { Message } from "../types";

export function incrementalText(message: Message) {
  return !message.error && !message.task_issue &&
    message.status !== "error" && message.status !== "cancelled" &&
    ((message.author_kind === "bot" && message.status === "streaming") ||
      (message.author_kind === "subthread" && message.subthread_status === "working"));
}

// Staggered token streams can each be slow enough for one chat and still
// saturate a display together. Share a short frame across the subscribed
// rooms. Preserve wire order, including the last text before a question,
// receipt, completion or error. A quiet connection has no outstanding tick.
export function transcriptFrames(emit: (event: RoomEvent) => void) {
  const interval = 40;
  let due = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pending: RoomEvent[] = [];
  const discard = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
    pending = [];
  };
  const flush = () => {
    if (!pending.length) return;
    const events = pending;
    discard();
    due = Date.now() + interval;
    batch(() => events.forEach(emit));
  };
  const receive = (event: RoomEvent) => {
    const message = event.type === "message_upsert" ? event.message : undefined;
    const incremental = message && incrementalText(message);
    if (!incremental && !pending.length) return emit(event);
    pending.push(event);
    const delay = due - Date.now();
    if (!incremental || pending.length >= 64 || delay <= 0 || delay > interval) flush();
    else if (timer === undefined) timer = setTimeout(flush, delay);
  };
  return { receive, flush, discard };
}
