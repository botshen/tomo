import { signal, Text, View } from "nsh";
import { setProjectAccess } from "../api";
import { isBusy } from "../collaboration";
import { word } from "../collabText";
import type { Room } from "../types";

export function ProjectAccess(props: {
  room: () => Room | undefined;
  rooms: () => Room[];
  onUpdate: (room: Room) => void;
}) {
  const pending = signal<{ id: string; dir: string } | undefined>(undefined);
  const busy = () => props.rooms().some((r) => r.work_dir === props.room()?.work_dir && isBusy(r));
  const enabled = () => !!props.room()?.project_access;
  const saving = signal(false);
  const problem = signal("");
  const confirm = () =>
    !enabled() &&
    !!pending() &&
    pending()?.id === props.room()?.id &&
    pending()?.dir === props.room()?.work_dir &&
    !busy();
  const label = () => word(enabled() ? "projectRevoke" : confirm() ? "projectConfirm" : "projectEnable");
  const change = async () => {
    const room = props.room();
    if (!room?.work_dir || saving() || busy()) return;
    problem.set("");
    if (!enabled() && !confirm()) {
      pending.set({ id: room.id, dir: room.work_dir });
      return;
    }
    saving.set(true);
    try {
      props.onUpdate(await setProjectAccess(room, !enabled()));
      pending.set(undefined);
    } catch (err) {
      problem.set(String(err));
    } finally {
      saving.set(false);
    }
  };
  return (
    <View class="rounded-2xl border border-border/75 bg-background p-3 gap-2">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-sm font-semibold text-foreground">{word("projectTools")}</Text>
        {confirm() ? (
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={() => pending.set(undefined)}
            class="px-2 py-1"
          >
            <Text class="text-xs text-muted-foreground">{word("cancel")}</Text>
          </View>
        ) : null}
        <View
          role="button"
          accessibilityLabel={label()}
          accessibilityState={{ disabled: saving() || busy() }}
          onPress={() => void change()}
          class={`px-2.5 py-1.5 rounded-lg ${busy() || saving() ? "opacity-50" : ""} ${confirm() ? "bg-primary" : "bg-muted active:bg-accent"}`}
        >
          <Text class={`text-xs font-medium ${confirm() ? "text-primary-foreground" : "text-foreground"}`}>
            {saving() ? "…" : label()}
          </Text>
        </View>
      </View>
      <Text class={`text-xs ${confirm() ? "text-amber-600" : "text-muted-foreground"}`}>
        {word(
          confirm()
            ? "projectWarning"
            : !enabled()
              ? "projectIsolated"
              : props.room()?.shared_tools
                ? "projectShared"
                : "projectLimited",
        )}
      </Text>
      {confirm() || enabled() ? (
        <Text class="text-xs font-mono text-muted-foreground">{props.room()?.work_dir}</Text>
      ) : null}
      {busy() ? <Text class="text-xs text-muted-foreground">{word("waitProject")}</Text> : null}
      {problem() ? <Text class="text-xs text-destructive">{problem()}</Text> : null}
    </View>
  );
}
