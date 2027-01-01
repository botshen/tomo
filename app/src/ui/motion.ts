import { computed, lifecycle, reduceMotion } from "nsh";
import { currentWindow, isAvailable } from "nsh/desktop";
import type { Message } from "../types";

// Resolve the owner while rendering. A detached conversation has its own
// visibility and focus, independent of the main window.
export function motionInWindow() {
  const win = isAvailable ? currentWindow() : undefined;
  const visible = computed(() => {
    // A fully covered macOS window can still have state.visible=true.
    if (lifecycle() === "background") return false;
    if (!win) return true;
    const state = win.state();
    return !!state?.visible && !state.minimized;
  });
  const active = computed(
    () => visible() && lifecycle() === "active" && !reduceMotion() && (!win || !!win.state()?.focused),
  );
  return { visible, active };
}

// Only the transcript view can pause. The room store, receipts, command
// routing and drafts still process every event, including completion.
export function windowMessages(roomId: () => string | undefined, read: () => Message[]) {
  const { visible } = motionInWindow();
  let id: string | undefined;
  let displayed: Message[] | undefined;
  return computed(() => {
    const next = roomId();
    if (visible() || !displayed || id !== next) {
      id = next;
      displayed = read();
    }
    return displayed;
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
