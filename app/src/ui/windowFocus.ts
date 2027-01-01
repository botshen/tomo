import { focusedWindow, isAvailable, Window, type WindowOptions } from "nsh/desktop";

export type WindowOrigin = "user" | "service";

// Window.open also raises an existing window. Check its id first so a
// repeated tool event cannot take the keyboard away from another window.
export function openAuxiliary(
  origin: WindowOrigin,
  content: Parameters<typeof Window.open>[0],
  options: WindowOptions,
) {
  const current = origin === "user" ? focusedWindow() : null;
  const previous = Window.get(options.id);
  if (previous) {
    if (current && current.id !== previous.id) previous.focus();
    return null;
  }
  return Window.open(content, { ...options, activate: !!current });
}

// Keep explicit navigation between Tomo windows, even from a detached chat.
// A delayed action must never bring Tomo back after the user switches apps.
export function focusMainWindow() {
  if (!isAvailable) return;
  const current = focusedWindow();
  if (current && !current.main) Window.get("main")?.focus();
}
