import { signal, Text, View } from "nsh";
import { setCodexSandbox } from "../api";
import { isBusy } from "../collaboration";
import { word } from "../collabText";
import type { Room, CodexSandbox } from "../types";

const choices = [
  ["read-only", "codexRead"],
  ["workspace-write", "codexWork"],
  ["full", "codexFull"],
] as const;
type Confirmation = { id: string; mode: CodexSandbox; from: CodexSandbox; dir?: string };

export function CodexAccess(props: { room: () => Room | undefined; onUpdate: (r: Room) => void }) {
  const choice = signal<Confirmation | undefined>(undefined);
  const saving = signal(false);
  const issue = signal("");
  const current = (): CodexSandbox => props.room()?.codex_sandbox ?? "full";
  const pending = () => {
    const value = choice(),
      room = props.room();
    if (
      room &&
      value?.id === room.id &&
      value.dir === room.work_dir &&
      value.from === current() &&
      !isBusy(room)
    )
      return value;
    return undefined;
  };
  const shown = () => pending()?.mode ?? current();
  const disabled = (mode: CodexSandbox) =>
    saving() || isBusy(props.room()) || (mode === "workspace-write" && !props.room()?.work_dir);
  const set = async (mode: CodexSandbox, confirm = false) => {
    const room = props.room();
    if (!room || disabled(mode) || room.delegated) return;
    issue.set("");
    if (mode === current()) {
      choice.set(undefined);
      return;
    }
    if (mode !== "read-only") {
      if (!confirm) {
        choice.set({ id: room.id, mode, dir: room.work_dir, from: current() });
        return;
      }
      if (pending()?.mode !== mode) return;
    }
    saving.set(true);
    try {
      props.onUpdate(await setCodexSandbox(room, mode));
      choice.set(undefined);
    } catch (e) {
      issue.set(String(e));
    } finally {
      saving.set(false);
    }
  };
  return (
    <View class="bg-background rounded-2xl p-3 border border-border/75 gap-2">
      <Text class="text-sm text-foreground font-semibold">{word("codexTools")}</Text>
      <View class="flex-row gap-1">
        {choices.map(([mode, label]) => (
          <View
            role="button"
            accessibilityLabel={"Codex " + word(label)}
            accessibilityState={{ disabled: disabled(mode), selected: current() === mode }}
            onPress={() => void set(mode)}
            class={`flex-1 items-center justify-center h-8 rounded-lg ${disabled(mode) ? "opacity-50" : ""} ${current() === mode ? "bg-primary" : pending()?.mode === mode ? "bg-accent border border-primary/50" : "bg-muted"}`}
          >
            <Text
              class={`text-xs font-medium ${current() === mode ? "text-primary-foreground" : "text-foreground"}`}
            >
              {word(label)}
            </Text>
          </View>
        ))}
      </View>
      <Text class={`text-xs ${shown() === "full" ? "text-amber-600" : "text-foreground"}`}>
        {word(
          shown() === "full"
            ? "codexFullNote"
            : shown() === "workspace-write"
              ? "codexWorkNote"
              : "codexReadNote",
        )}
      </Text>
      {shown() === "workspace-write" ? (
        <Text class="text-xs font-mono text-foreground">{props.room()?.work_dir}</Text>
      ) : null}
      <Text class="text-xs text-muted-foreground">{word("codexOther")}</Text>
      {isBusy(props.room()) || !props.room()?.work_dir ? (
        <Text class="text-xs text-muted-foreground">
          {word(isBusy(props.room()) ? "waitSettings" : "codexMissing")}
        </Text>
      ) : null}
      {pending() ? (
        <View class="flex-row items-center gap-2 justify-end">
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={() => {
              if (!saving()) {
                choice.set(undefined);
                issue.set("");
              }
            }}
            class="px-2.5 py-1.5 rounded-lg bg-muted"
          >
            <Text class="text-xs text-foreground">{word("cancel")}</Text>
          </View>
          <View
            role="button"
            accessibilityLabel={word("codexAllow")}
            onPress={() => {
              const p = pending();
              if (p) void set(p.mode, true);
            }}
            class="px-3 py-1.5 rounded-lg bg-primary"
          >
            <Text class="text-xs text-primary-foreground font-semibold">
              {saving() ? "…" : word("codexAllow")}
            </Text>
          </View>
        </View>
      ) : null}
      {issue() ? <Text class="text-xs text-destructive">{issue()}</Text> : null}
    </View>
  );
}
