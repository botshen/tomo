import { computed, effect, keymap, signal, Text, View } from "nsh";
import { Command, Dialog, type CommandItem, type CommandRef } from "nsh/base";
import { findMessages, type SearchHit } from "../api";
import { activity, needsAttention, plainPreview, roomLabel, shortTitle } from "../collaboration";
import { word } from "../collabText";
import { local } from "../i18n";
import { resultLabel } from "../activity";
import { terminalAPI, type LocalTerminal } from "../terminal";
import type { Room, RunSummary } from "../types";
import { Icon, type IconName } from "../ui/Icon";
import { continuousSurface, floatingGlass, isDarkAppearance } from "../ui/glass";

type ViewMode = "main" | "side" | "window" | "tiles";
type Props = {
  rooms: () => Room[];
  current: () => Room | undefined;
  revision: () => number;
  close: () => void;
  visit: (room: string, mode: ViewMode, msg?: string) => void;
  terminal: (item: LocalTerminal, detach: boolean) => void;
  inbox: () => void;
  answer: (run: RunSummary) => void;
  history: () => void;
  shells: () => void;
  check: (room: string) => void;
};

type Choice = CommandItem & { select: () => void };

function iconForKeyword(code: string | undefined): IconName {
  switch (code) {
    case "question":
      return "question";
    case "observer":
      return "lightbulb";
    case "inbox":
      return "inbox";
    case "history":
      return "history";
    case "terminal":
      return "terminal";
    case "diff":
      return "diff";
    case "branch":
      return "branch";
    case "quote":
      return "quote";
    case "hash":
    default:
      return "hash";
  }
}

// Jump from any layout without opening a second history subscription.
// The local index matches handles and titles, tomod returns only matching excerpts.
export function Switcher(props: Props) {
  const mode = signal<ViewMode>("main");
  const terms = signal<LocalTerminal[]>([]);
  const query = signal("");
  const hits = signal<SearchHit[]>([]);
  const loading = signal(false);
  const failed = signal(false);
  let command: CommandRef | undefined;

  effect(() => {
    props.revision();
    let live = true;
    void terminalAPI
      .list("")
      .then((data) => {
        if (live) terms.set(data.terminals);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  });
  effect(() => {
    const q = query().trim();
    hits.set([]);
    failed.set(false);
    loading.set(false);
    if (!q || Array.from(q).length > 120) return;
    const client = new AbortController();
    loading.set(true);
    const timer = setTimeout(() => {
      void findMessages(q, client.signal)
        .then((results) => {
          if (!client.signal.aborted) hits.set(results);
        })
        .catch(() => {
          if (!client.signal.aborted) failed.set(true);
        })
        .finally(() => {
          if (!client.signal.aborted) loading.set(false);
        });
    }, 210);
    return () => {
      clearTimeout(timer);
      client.abort();
    };
  });
  const choices = computed(() => {
    const all = props.rooms(),
      active = props.current();
    const list: Choice[] = [];
    const byId = new Map(all.map((r) => [r.id, r]));
    const group = word("quickCommands");
    const first = activity(all).find((a) => needsAttention(a.run));
    if (first)
      list.push({
        id: "answer",
        label: word(first.run.approval_count ? "reviewCommand" : "firstQuestion"),
        keywords: [first.run.alias, "question"],
        group,
        shortcut: "mod+shift+u",
        select: () => props.answer(first.run),
      });
    list.push({
      id: "inbox",
      label: word("inbox"),
      keywords: ["", "inbox", "activity"],
      group,
      shortcut: "mod+shift+i",
      select: props.inbox,
    });
    if (active) {
      list.push({
        id: "history",
        label: word("history"),
        keywords: [active.title, "history", "runs"],
        group,
        select: props.history,
      });
      list.push({
        id: "shells",
        label: word("terminals"),
        keywords: [active.title, "terminal", "shell"],
        group,
        select: props.shells,
      });
      list.push({
        id: "observer",
        label: local("检查最近对话", "Check recent conversation"),
        keywords: [local("/提醒 · 单次模型检查", "/ysk · One model check"), "observer", "观察员", "ysk", "/ysk", "提醒"],
        group,
        select: () => props.check(active.id),
      });
    }
    for (const t of terms()) {
      const name = byId.get(t.room_id)?.title ?? "";
      const status = t.ended ? word("terminalStopped") : word("runningShell");
      list.push({
        id: "pty/" + t.id,
        label: t.title,
        group: word("terminalList"),
        keywords: [name + " · " + status, "terminal", t.id, t.shell, word("terminals"), "shell"],
        select: () => props.terminal(t, mode() === "window"),
      });
    }
    for (const r of all) {
      const parent = byId.get(r.parent_id ?? "")?.title;
      const label = roomLabel(r, all);
      const note = [parent, active?.id === r.id ? word("currentRoom") : resultLabel(r)]
        .filter(Boolean)
        .join(" · ");
      list.push({
        id: "room/" + r.id,
        label,
        group: word("quickRooms"),
        checked: active?.id === r.id,
        keywords: [
          note,
          r.copy_base ? "diff" : r.parent_id ? "branch" : "hash",
          r.id,
          r.kind,
          r.status,
          ...r.members.flatMap((m) => [m.alias, m.engine, m.model]),
          ...(r.active_runs ?? []).map((a) => a.id),
        ],
        select: () => props.visit(r.id, mode()),
      });
    }
    for (const hit of hits()) {
      const name = roomLabel(byId.get(hit.room_id), all) || hit.room_title;
      list.push({
        id: "message/" + hit.message_id,
        label: plainPreview(hit.excerpt) || hit.excerpt,
        group: word("quickHits"),
        keywords: [name + " · " + hit.author, "quote", query().trim()],
        select: () => props.visit(hit.room_id, mode(), hit.message_id),
      });
    }
    return list;
  });
  const items = computed(() => choices().map(({ select, ...item }) => item));
  const modes = [
    ["main", "quickGo"],
    ["side", "peek"],
    ["window", "windows"],
    ["tiles", "tiles"],
  ] as const;
  return (
    <Dialog
      open
      onCancel={props.close}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/25"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-5"
    >
      <View
        style={{ ...floatingGlass(20, isDarkAppearance(), "menu"), overflow: "hidden" }}
        class="w-[640px] max-w-full max-h-full"
      >
        <Command
          ref={(el) => {
            command = el;
          }}
          items={items()}
          accessibilityLabel={word("quick")}
          searchAccessibilityLabel={word("quickHint")}
          placeholder={word("quickHint")}
          autoFocus
          query={query()}
          onQueryChange={({ query: q }) => query.set(q)}
          onCancel={props.close}
          onSelect={({ id }) => {
            const pick = choices().find((c) => c.id === id);
            if (!pick) return;
            props.close();
            pick.select();
          }}
          class="shrink min-h-0"
          searchBarClass="flex-row items-center px-4 h-[52px] gap-3 border-b border-foreground/10"
          searchClass="flex-1 text-[15px] text-foreground"
          listClass="max-h-[396px] px-2 py-1.5 overflow-hidden"
          itemClass="group rounded-[10px] px-3 h-10 justify-center focus:bg-foreground/10 hover:bg-foreground/5 active:bg-foreground/10"
          groupClass="h-7 text-[11px] font-medium text-muted-foreground px-3 justify-center"
          separator={false}
          loading={loading()}
          searchPrefix={<Icon name="search" size={16} tone="muted" />}
          searchSuffix={
            <View
              role="button"
              accessibilityLabel={word("cancel")}
              onPress={props.close}
              style={continuousSurface(7)}
              class="px-2 py-1 bg-foreground/8 active:bg-foreground/15"
            >
              <Text class="text-[11px] font-mono text-muted-foreground">Esc</Text>
            </View>
          }
          renderItem={(entry) => (
            <View class="flex-row h-10 items-center w-full gap-2.5">
              <View style={continuousSurface(8)} class="w-6 h-6 bg-foreground/8 items-center justify-center">
                <Icon name={iconForKeyword(entry.keywords[1])} size={13} tone="foreground" />
              </View>
              <Text class="flex-1 text-[13px] font-medium text-foreground line-clamp-1">{entry.label}</Text>
              {entry.checked ? <Icon name="check" size={13} tone="emerald" /> : null}
              <Text class="text-xs max-w-[208px] text-muted-foreground line-clamp-1">
                {entry.shortcutLabel || shortTitle(entry.keywords[0] || "", 28)}
              </Text>
            </View>
          )}
          empty={
            <View class="items-center justify-center h-32">
              <Text class="text-[13px] text-muted-foreground">{word("quickNoHits")}</Text>
            </View>
          }
        />
        <View class="border-t border-foreground/10 p-3 gap-2.5">
          <View class="flex-row items-center gap-1.5 flex-wrap">
            <Text class="text-xs text-muted-foreground px-1.5">{word("quickMode")}</Text>
            {modes.map(([key, label]) => (
              <View
                role="button"
                accessibilityLabel={word("quickMode") + " " + word(label)}
                onPress={() => {
                  mode.set(key);
                  command?.focus();
                }}
                style={continuousSurface(8)}
                class={`px-2.5 h-7 justify-center ${mode() === key ? "bg-primary" : "bg-foreground/8 active:bg-foreground/15"}`}
              >
                <Text
                  class={`text-xs font-medium ${mode() === key ? "text-primary-foreground" : "text-foreground"}`}
                >
                  {word(label)}
                </Text>
              </View>
            ))}
          </View>
          <View class="flex-row items-center justify-between px-1.5">
            <Text class="text-xs text-muted-foreground">
              {failed() ? word("quickProblem") : loading() ? word("quickBusy") : word("quickKeys")}
            </Text>
            <Text class="text-[11px] font-mono text-muted-foreground">{keymap.label("mod+k")}</Text>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
