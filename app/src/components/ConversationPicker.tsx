import { computed, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { isBusy, roomLabel } from "../collaboration";
import { statusLabel, word } from "../collabText";
import type { Room } from "../types";
import { Avatar } from "./Avatar";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";

interface Props {
  mode: "link" | "tile";
  room: () => Room | undefined;
  rooms: () => Room[];
  selected: () => string[];
  onChoose: (id: string, enable: boolean) => void | Promise<void>;
  onClose: () => void;
}

// Choosing a panel changes only the view. Sharing a destination for AI
// assignments is a distinct user action in settings, never a side effect.
export function ConversationPicker(props: Props) {
  const query = signal("");
  const saving = signal("");
  const error = signal("");
  const link = props.mode === "link";
  const rows = computed(() => {
    const current = props.room();
    if (!current) return [];
    const term = query().trim().toLowerCase();
    return props
      .rooms()
      .filter((r) => {
        if (
          link &&
          (r.id === current.id ||
            (!props.selected().includes(r.id) &&
              (r.copy_base || r.team_mode === "off" || (r.work_dir || "") !== (current.work_dir || ""))))
        )
          return false;
        return (
          !term ||
          [r.title, r.id, ...r.members.map((m) => m.alias)].some((s) => s.toLowerCase().includes(term))
        );
      })
      .sort((a, b) => Number(props.selected().includes(b.id)) - Number(props.selected().includes(a.id)));
  });
  const close = () => {
    if (!saving()) props.onClose();
  };
  const choose = async (r: Room) => {
    if (saving()) return;
    const enable = !props.selected().includes(r.id);
    if (link && enable && (isBusy(r) || isBusy(props.room()))) return;
    error.set("");
    saving.set(r.id);
    try {
      await props.onChoose(r.id, enable);
      if (!link) props.onClose();
    } catch (e) {
      error.set(String(e));
    } finally {
      saving.set("");
    }
  };
  return (
    <Dialog
      open
      onCancel={close}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/25"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-5"
    >
      <View style={continuousSurface(20)} class="w-[480px] max-w-full max-h-full h-[520px] bg-card border border-border overflow-hidden shadow-xl">
        <View class="p-4 gap-3">
          <View class="flex-row items-center justify-between gap-2">
            <Text class="text-[15px] font-semibold text-foreground">
              {word(link ? "linkedChats" : "tileHelp")}
            </Text>
            <View
              role="button"
              accessibilityLabel={word("cancel")}
              onPress={close}
              style={continuousSurface(8)}
              class="w-7 h-7 items-center justify-center active:bg-muted"
            >
              <Icon name="close" size={14} tone="muted" />
            </View>
          </View>
          {link ? <Text class="text-xs text-muted-foreground">{word("linkNote")}</Text> : null}
          <View style={continuousSurface(10)} class="bg-muted px-3 h-9 flex-row items-center gap-2">
            <Icon name="search" size={14} tone="muted" />
            <Input
              autoFocus
              value={query()}
              accessibilityLabel={word("searchChats")}
              placeholder={word("searchChats")}
              onChange={({ value }) => query.set(value)}
              class="flex-1 text-sm text-foreground"
            />
          </View>
          {error() ? <Text class="text-xs text-destructive">{error()}</Text> : null}
        </View>
        <Scroll class="flex-1 px-3 overflow-hidden" contentClass="gap-1 pb-3">
          {!rows().length ? (
            <Text class="text-sm text-muted-foreground text-center py-10">
              {word(link ? "noLinkMatch" : "quickNoHits")}
            </Text>
          ) : null}
          <Each of={rows()} key={(r) => r.id}>
            {(item) => {
              const selected = () => props.selected().includes(item().id);
              const disabled = () => link && !selected() && (isBusy(props.room()) || isBusy(item()));
              const action = () => word(link ? (selected() ? "removeLink" : "connectChat") : "changePane");
              const label = () => roomLabel(item(), props.rooms());
              return (
                <View
                  role="button"
                  accessibilityLabel={action() + " " + label()}
                  accessibilityState={{ disabled: disabled() || !!saving() }}
                  onPress={() => void choose(item())}
                  class={`px-3 py-2.5 rounded-xl flex-row items-center gap-3 active:bg-accent ${selected() ? "bg-muted" : ""}`}
                >
                  <Avatar
                    color={() => item().members[0]?.avatar_color}
                    glyph={() => item().members[0]?.avatar_glyph}
                    seedHint={() => item().members[0]?.alias}
                    size={30}
                  />
                  <View class="flex-1 min-w-0 gap-1">
                    <Text class="text-sm font-medium text-foreground line-clamp-1">{label()}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {item()
                        .members.map((m) => m.alias)
                        .join("、")}
                    </Text>
                  </View>
                  {saving() === item().id ? (
                    <Text class="text-xs font-medium text-muted-foreground">…</Text>
                  ) : disabled() ? (
                    <Text class="text-xs font-medium text-muted-foreground">
                      {statusLabel(isBusy(item()) ? item().status : props.room()?.status)}
                    </Text>
                  ) : link ? (
                    <Text class="text-xs font-medium text-foreground">{action()}</Text>
                  ) : (
                    <Icon name={selected() ? "check" : "plus"} size={14} tone={selected() ? "emerald" : "muted"} />
                  )}
                </View>
              );
            }}
          </Each>
        </Scroll>
        {link ? (
          <View class="px-4 py-3 border-t border-border/70">
            <Text class="text-xs text-muted-foreground">{word("linkLimit")}</Text>
          </View>
        ) : null}
      </View>
    </Dialog>
  );
}
