import { signal } from "nsh";

// Keep form fields mounted across failures and ignore duplicate submissions.
export function dialogSubmit(onClose: () => void) {
  const pending = signal(false);
  const error = signal("");
  const close = () => {
    if (pending()) return;
    error.set("");
    onClose();
  };
  const run = async (commit: () => void | Promise<void>) => {
    if (pending()) return;
    pending.set(true);
    error.set("");
    try {
      await commit();
    } catch (err) {
      error.set(err instanceof Error ? err.message : String(err));
      return;
    } finally {
      pending.set(false);
    }
    close();
  };
  return { close, run, pending, error };
}
