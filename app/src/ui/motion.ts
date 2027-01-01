import { computed, lifecycle, reduceMotion } from "nsh";
import { currentWindow, isAvailable } from "nsh/desktop";
import type { Message } from "../types";
import { incrementalText } from "./transcriptFrames";

// Resolve the owner while rendering. A detached conversation has its own
// visibility and focus, independent of the main window.
export function motionInWindow() {
  const win = isAvailable ? currentWindow() : undefined;
  const onScreen = computed(() => {
    if (!win) return lifecycle() !== "background";
    const state = win.state();
    return !!state?.visible && !state.minimized;
  });
  // A fully covered macOS window can still have state.visible=true.
  const visible = computed(() => lifecycle() !== "background" && onScreen());
  const active = computed(
    () => visible() && lifecycle() === "active" && !reduceMotion() && (!win || !!win.state()?.focused),
  );
  return { visible, active, onScreen };
}

// The rows are immutable. A batch containing a finished answer must reach
// the screen even if another member is still streaming further down.
export function onlyPartialText(previous: Message[], incoming: Message[]) {
  return previous.length === incoming.length && incoming.every((m, i) =>
    m === previous[i] || (m.id === previous[i].id && incrementalText(m)));
}

// A visible native window can have a background lifecycle when another
// app covers it. Suppress incremental text there, never the first snapshot,
// a message boundary, or a settled answer. Reading the view must be enough
// to see results even if the system sends no focus event after a reload.
export function windowMessages(roomId: () => string | undefined, read: () => Message[]) {
  const { visible, onScreen } = motionInWindow();
  let id: string | undefined;
  let displayed: Message[] | undefined;
  return computed(() => {
    const next = roomId();
    if (!onScreen() && displayed && id === next) return displayed;
    const rows = read();
    if (!visible() && displayed && id === next && rows !== displayed && onlyPartialText(displayed, rows)) {
      return displayed;
    }
    id = next;
    displayed = rows;
    return rows;
  });
}

// Reuse the elapsed-seconds tick instead of keeping a display link alive.
export function pendingDot(index: number, seconds: number, active: boolean) {
  return active ? (index === seconds % 3 ? 0.85 : 0.32) : 0.35 + index * 0.2;
}

// All mounted conversations share the same wake-up for a given cadence.
// No timer survives the last visible subscriber. On resume, start from
// actual wall time, so missed ticks never need to be replayed.
function ticker(interval: number) {
  const listeners = new Set<(now: number) => void>();
  let timer: ReturnType<typeof setInterval> | undefined;
  return (update: (now: number) => void) => {
    update(Date.now());
    listeners.add(update);
    if (timer === undefined) {
      timer = setInterval(() => {
        const now = Date.now();
        for (const listener of listeners) listener(now);
      }, interval);
    }
    return () => {
      listeners.delete(update);
      if (!listeners.size) {
        clearInterval(timer);
        timer = undefined;
      }
    };
  };
}

export const onElapsedSecond = ticker(1000);
export const onActivityTick = ticker(15000);
