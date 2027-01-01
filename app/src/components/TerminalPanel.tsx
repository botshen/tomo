import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Input, Terminal, type TerminalRef } from "nsh/base";
import { isAvailable as desktopAvailable, Window } from "nsh/desktop";
import { QuoteDialog } from "./QuoteDialog";
import { Icon } from "../ui/Icon";
import { openAuxiliary, type WindowOrigin } from "../ui/windowFocus";
import { ToolbarAction, hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { word } from "../collabText";
import {
  terminalAPI,
  createTerminalStream,
  terminalInput,
  terminalPair,
  type LocalTerminal,
} from "../terminal";
import type { Room } from "../types";

type Deck = ReturnType<typeof createTerminalDeck>;

// Keyed by conversation for this app session only. The actual terminal
// buffers remain in the daemon. A command draft never moves to another cwd.
export function createDockTabs() {
  const state = () => ({
    recent: signal<string[]>([]),
    split: signal(false),
    directory: "",
    commandOpen: signal(false),
    command: signal(""),
    busy: signal(false),
  });
  const map = new Map<string, ReturnType<typeof state>>();
  const tabs = (room: string) => {
    if (!map.has(room)) map.set(room, state());
    return map.get(room)!;
  };
  const choose = (room: string, id: string) =>
    tabs(room).recent.update((ids) => [id, ...ids.filter((v) => v !== id)].slice(0, 2));
  return { tabs, choose };
}

// Desktop windows share a single stream and a single owner for each terminal's
// keyboard and dimensions. Closing a view does not terminate its PTY.
export function createTerminalDeck(
  show: (room: string) => void,
  warn: (s: string) => void,
  quote: (id: string, text: string) => void,
) {
  const subscribe = createTerminalStream();
  const { tabs, choose } = createDockTabs();
  const windows = signal<string[]>([]);
  const revision = signal(0);
  const key = (id: string) => "pty-" + id;
  const refresh = () => revision.update((n) => n + 1);
  const close = async (id: string) => {
    await terminalAPI.close(id);
    if (windows().includes(id)) Window.get(key(id))?.close();
    refresh();
  };
  const detach = (item: LocalTerminal, origin: WindowOrigin = "user") => {
    try {
      if (!desktopAvailable) throw new Error("desktop unavailable");
      const id = item.id;
      const view = openAuxiliary(
        origin,
        () => (
          <View class="flex-1 h-full bg-background">
            <TerminalPane session={item} onQuote={quote} onClose={() => close(id)} subscribe={subscribe} />
          </View>
        ),
        {
          id: key(id),
          title: "Tomo · " + item.title,
          kind: "normal",
          defaultSize: { width: 760, height: 460 },
          minSize: { width: 340, height: 240 },
          resizable: true,
        },
      );
      if (!view) return;
      windows.update((all) => [...new Set([...all, id])]);
      view.on("close", () => windows.update((all) => all.filter((x) => x !== id)));
    } catch {
      windows.update((all) => all.filter((x) => x !== item.id));
      show(item.room_id);
      choose(item.room_id, item.id);
      warn(word("windowFailed"));
    }
  };
  const changed = async (room: string, id?: string, view?: "side" | "window") => {
    refresh();
    if (!view || !id) return;
    if (view === "side") {
      show(room);
      choose(room, id);
      return;
    }
    try {
      const data = await terminalAPI.list(room);
      const item = data.terminals.find((t) => t.id === id);
      if (item) detach(item, "service");
    } catch (e) {
      warn(String(e));
    }
  };
  return { windows, subscribe, tabs, choose, revision, refresh, changed, close, detach, quote };
}

function TerminalPane(props: {
  session: LocalTerminal;
  onQuote: (id: string, text: string) => void;
  subscribe: ReturnType<typeof createTerminalStream>;
  onClose: () => Promise<void>;
  onDetach?: () => void;
}) {
  const item = props.session;
  const screen = signal<string | null>(null);
  const capture = async () => {
    try {
      const text = await ref?.text();
      if (alive && text !== undefined) screen.set(text);
    } catch (e) {
      if (alive) issue.set(String(e));
    }
  };
  const ended = signal(item.ended);
  const exitCode = signal(item.exit_code);
  const issue = signal("");
  const confirming = signal(false);
  let confirmTimer: ReturnType<typeof setTimeout> | undefined;
  let resizeTimer: ReturnType<typeof setTimeout> | undefined;
  let ref: TerminalRef | undefined;
  let alive = true;
  const input = terminalInput(
    (data) => terminalAPI.input(item.id, data),
    (e) => issue.set(String(e)),
  );
  const close = async () => {
    if (!ended() && !confirming()) {
      confirming.set(true);
      clearTimeout(confirmTimer);
      confirmTimer = setTimeout(() => confirming.set(false), 3500);
      return;
    }
    try {
      await props.onClose();
    } catch (e) {
      issue.set(String(e));
    }
  };
  effect(() => {
    let dispose: (() => void) | undefined;
    const mount = setTimeout(() => {
      if (!alive) return;
      if (!item.owner_run) ref?.focus();
      dispose = props.subscribe(
        item.id,
        (frame) => {
          if (!alive) return;
          issue.set(frame.missing ? word("terminalUnavailable") : "");
          if (frame.reset) ref?.reset();
          if (frame.data) ref?.write(frame.data);
          if (frame.ended) {
            ended.set(true);
            exitCode.set(frame.exit_code);
            // Exit is published by tomod. Refreshing here would remount and replay
            // the same ended pane repeatedly, losing its last rendered screen.
          }
        },
        () => {
          if (alive) issue.set(word("reconnect"));
        },
      );
    }, 0);
    return () => {
      alive = false;
      dispose?.();
      input.dispose();
      clearTimeout(mount);
      clearTimeout(confirmTimer);
      clearTimeout(resizeTimer);
    };
  });
  return (
    <View class="flex-1 min-h-0 bg-[#14171D]">
      <View class="shrink-0 h-10 flex-row items-center px-3 gap-2 bg-[#1B1E26]">
        <View class={`h-1.5 w-1.5 rounded-full ${ended() ? "bg-zinc-400" : "bg-emerald-400"}`} />
        {item.job ? <Icon name="terminal" size={12} color="#A1A1AA" /> : null}
        <Text class="flex-1 text-xs font-medium text-zinc-100 line-clamp-1">{item.title}</Text>
        {item.owner_run ? <Text class="text-xs text-emerald-300">{word("terminalAuthor")}</Text> : null}
        <View
          role="button"
          accessibilityLabel={word("excerpt") + " " + item.title}
          onPress={() => void capture()}
          style={continuousSurface(8)}
          class="px-2 h-7 flex-row gap-1 items-center justify-center active:bg-zinc-700"
        >
          <Icon name="quote" size={12} color="#D4D4D8" />
          <Text class="text-xs text-zinc-200">{word("excerpt")}</Text>
        </View>
        {ended() ? (
          <Text class="text-xs font-mono text-zinc-300">
            {word("terminalStopped")} · {exitCode()}
          </Text>
        ) : (
          <View
            role="button"
            accessibilityLabel={word("interruptTerminal") + " " + item.title}
            style={continuousSurface(8)}
            class="px-2 h-7 items-center justify-center active:bg-zinc-700"
            onPress={() => {
              input.write("\x03");
              ref?.clearInput();
              ref?.focus();
            }}
          >
            <Text class="text-xs font-mono text-zinc-200">⌃C</Text>
          </View>
        )}
        {props.onDetach ? (
          <View
            role="button"
            accessibilityLabel={word("detach") + " " + item.title}
            onPress={props.onDetach}
            style={continuousSurface(8)}
            class="w-7 h-7 items-center justify-center active:bg-zinc-700"
          >
            <Icon name="window" size={13} color="#D4D4D8" />
          </View>
        ) : null}
        <View
          role="button"
          accessibilityLabel={word(confirming() ? "confirmClose" : "endTerminal") + " " + item.title}
          onPress={() => void close()}
          style={continuousSurface(8)}
          class="px-2 h-7 items-center justify-center active:bg-zinc-700"
        >
          {confirming() ? (
            <Text class="text-xs text-rose-300">{word("confirmClose")}</Text>
          ) : (
            <Icon name="close" size={13} color="#A1A1AA" />
          )}
        </View>
      </View>
      <View class="flex-1 min-h-0 px-2 py-2">
        <Terminal
          ref={(el) => {
            ref = el;
          }}
          class="flex-1"
          fontSize={13}
          lineHeight={19}
          scrollback={4000}
          cursorBlink
          readOnly={ended()}
          accessibilityLabel={word("terminals") + " " + item.title}
          palette={{ foreground: "#EBEEF4", background: "#14171D" }}
          onData={({ data }) => {
            if (!ended()) input.write(data);
          }}
          onResize={({ cols, rows }) => {
            clearTimeout(resizeTimer);
            if (cols < 2 || rows < 1) return;
            resizeTimer = setTimeout(() => {
              if (alive && !ended())
                void terminalAPI.resize(item.id, cols, rows).catch((e) => {
                  if (alive && !ended()) issue.set(String(e));
                });
            }, 75);
          }}
        />
      </View>
      {screen() !== null ? (
        <QuoteDialog
          screen={screen()!}
          title={item.title}
          close={() => screen.set(null)}
          onQuote={(text) => props.onQuote(item.room_id, text)}
        />
      ) : null}
      {issue() ? <Text class="text-xs px-3 py-2 text-amber-300">{issue()}</Text> : null}
    </View>
  );
}

export function TerminalPanel(props: {
  deck: Deck;
  room: () => Room | undefined;
  onClose: () => void;
  narrow: () => boolean;
  title?: () => string;
}) {
  const deck = props.deck;
  const id = computed(() => props.room()?.id ?? "");
  const sessions = signal<LocalTerminal[]>([]);
  const state = deck.tabs(id());
  const { split, commandOpen, command, busy, recent } = state;
  effect(() => {
    const next = props.room()?.work_dir ?? "";
    if (state.directory !== next) {
      state.directory = next;
      commandOpen.set(false);
      command.set("");
    }
  });
  const allowed = signal(false);
  const asking = signal(false);
  const loaded = signal(false);
  const listFailed = signal(false);
  const confirmAccess = signal(false);
  const project = () => !!props.room()?.project_access;
  const accessAction = () =>
    word(allowed() ? "off" : confirmAccess() ? (project() ? "confirmProjectTerm" : "confirmEnable") : "enable");
  const accessLabel = () => {
    if (allowed()) return word(project() ? "disableProjectTerm" : "disableChatTerm");
    if (confirmAccess()) return accessAction();
    return word(project() ? "enableProjectTerm" : "enableChatTerm");
  };
  const issue = signal("");
  const visible = computed(() => terminalPair(sessions(), recent(), split(), deck.windows()));
  const chosen = computed(() => visible()[0]);
  effect(() => {
    const room = id();
    deck.revision();
    if (!room) return;
    let alive = true;
    void terminalAPI
      .list(room)
      .then((res) => {
        if (!alive) return;
        // Keep the terminal the user is reading when another job arrives.
        // An empty recent list otherwise follows the last-created session.
        const current = chosen();
        if (current && !recent().length && res.terminals.some(t => t.id === current.id)) {
          deck.choose(room, current.id);
        }
        sessions.set(res.terminals);
        allowed.set(res.allowed);
        asking.set(!!res.ask);
        if (res.allowed) confirmAccess.set(false);
        listFailed.set(false);
        loaded.set(true);
      })
      .catch(() => {
        if (!alive) return;
        loaded.set(false);
        confirmAccess.set(false);
        listFailed.set(true);
      });
    return () => {
      alive = false;
    };
  });
  const add = async (detach = false) => {
    if (!id() || busy()) return;
    busy.set(true);
    issue.set("");
    try {
      const { terminal } = await terminalAPI.create(id());
      if (detach) deck.detach(terminal);
      else deck.choose(terminal.room_id, terminal.id);
      deck.refresh();
    } catch (e) {
      issue.set(String(e));
    } finally {
      busy.set(false);
    }
  };
  const runJob = async () => {
    const room = id(),
      line = command();
    if (!room || !line.trim() || busy()) return;
    busy.set(true);
    issue.set("");
    try {
      const { terminal } = await terminalAPI.exec(room, line);
      if (id() === room) {
        deck.choose(terminal.room_id, terminal.id);
        if (command() === line) {
          command.set("");
          commandOpen.set(false);
        }
      }
      deck.refresh();
    } catch (e) {
      issue.set(String(e));
    } finally {
      busy.set(false);
    }
  };
  const access = async (ask = false) => {
    if (!loaded() || busy()) return;
    if (!allowed() && !confirmAccess()) {
      confirmAccess.set(true);
      return;
    }
    busy.set(true);
    issue.set("");
    try {
      const data = await terminalAPI.allow(id(), !allowed(), ask);
      allowed.set(data.allowed);
      asking.set(data.ask);
      confirmAccess.set(false);
    } catch (e) {
      issue.set(String(e));
    } finally {
      busy.set(false);
    }
  };
  return (
    <View class={`${props.narrow() ? "absolute inset-0 z-30" : "flex-1 w-full"} h-full bg-background`}>
      <View
        class={`shrink-0 flex-row items-center h-[58px] pr-3 gap-1.5 border-b border-border/80 bg-card ${props.narrow() ? "pl-[82px]" : "pl-4"}`}
      >
        <View class="flex-1 min-w-0 gap-0.5">
          <Text class="text-sm font-semibold text-foreground line-clamp-1">
            {props.title?.() || word("terminals")}
          </Text>
          <Text class="text-xs font-mono text-muted-foreground line-clamp-1">
            {props.room()?.work_dir || word("homeDir")}
          </Text>
        </View>
        {sessions().length > 1 ? (
          <View
            role="button"
            accessibilityLabel={word(split() ? "unsplit" : "terminalSplit")}
            onPress={() => split.update((v) => !v)}
            style={continuousSurface(8)}
            class={`px-2 h-8 items-center justify-center active:bg-accent ${split() ? "bg-accent" : ""}`}
          >
            <Text class="text-xs font-medium text-foreground">
              {word(split() ? "unsplit" : "terminalSplit")}
            </Text>
          </View>
        ) : null}
        <View
          role="button"
          accessibilityLabel={word("newJob")}
          onPress={() => commandOpen.update((v) => !v)}
          style={continuousSurface(8)}
          class={`px-2.5 h-8 flex-row gap-1 items-center justify-center ${commandOpen() ? "bg-accent" : "active:bg-accent"}`}
        >
          <Icon name="play" size={12} tone="foreground" />
          <Text class="text-xs font-medium text-foreground">{word("startJob")}</Text>
        </View>
        {sessions().length ? (
          <View
            role="button"
            accessibilityLabel={word("newTerminal")}
            onPress={() => void add()}
            style={continuousSurface(8)}
            class="px-2.5 h-8 flex-row gap-1 items-center justify-center bg-primary active:bg-primary/85"
          >
            <Icon name="plus" size={12} tone="primary-foreground" />
            <Text class="text-xs font-medium text-primary-foreground">{word("terminals")}</Text>
          </View>
        ) : null}
        <ToolbarAction icon="window" label={word("anotherWindow")} onPress={() => void add(true)} />
        <ToolbarAction icon="close" label={word("hideTerminal")} onPress={props.onClose} />
      </View>
      {commandOpen() ? (
        <View class="shrink-0 flex-row items-center gap-2 px-3.5 py-2.5 border-b border-border/60">
          <View
            style={continuousSurface(10)}
            class="flex-1 min-w-0 flex-row items-center gap-2 h-9 bg-muted border border-border/75 px-3"
          >
            <Icon name="terminal" size={13} tone="muted" />
            <Input
              autoFocus
              value={command()}
              accessibilityLabel={word("jobCommand")}
              placeholder={word("jobCommand")}
              onChange={({ value }) => command.set(value)}
              class="flex-1 text-sm font-mono text-foreground"
              maxLength={12000}
              submitBehavior="submit"
              onSubmit={() => void runJob()}
            />
          </View>
          <View
            role="button"
            accessibilityLabel={word("startJob")}
            onPress={() => void runJob()}
            accessibilityState={{ disabled: busy() || !command().trim() }}
            style={continuousSurface(10)}
            class={`items-center justify-center px-3 h-9 bg-primary ${busy() || !command().trim() ? "opacity-45" : "active:bg-primary/85"}`}
          >
            <Text class="text-xs font-medium text-primary-foreground">{word("startJob")}</Text>
          </View>
        </View>
      ) : null}
      {sessions().length ? (
        <Scroll
          horizontal
          class="h-10 shrink-0 overflow-hidden px-3"
          contentClass="flex-row gap-1.5 items-center"
        >
          <Each of={sessions()} key={(t) => t.id}>
            {(t) => (
              <View
                role="button"
                accessibilityLabel={word("terminals") + " " + t().title}
                class={`h-7 rounded-lg px-2.5 flex-row items-center gap-1.5 active:bg-accent ${chosen()?.id === t().id ? "bg-muted border border-border" : ""}`}
                onPress={() => deck.choose(id(), t().id)}
              >
                <View class={`w-1.5 h-1.5 rounded-full ${t().ended ? "bg-zinc-400" : "bg-emerald-500"}`} />
                <Text class="text-xs font-medium text-foreground max-w-[168px] line-clamp-1">{t().title}</Text>
              </View>
            )}
          </Each>
        </Scroll>
      ) : null}
      {sessions().length ? (
        <View class="flex-1 min-h-0 gap-0.5 bg-border">
          <Each of={visible()} key={(t) => t.id + (t.detached ? "-window" : "-panel")}>
            {(item) =>
              item().detached ? (
                <View class="flex-1 items-center justify-center bg-sidebar">
                  <View
                    role="button"
                    accessibilityLabel={word("focusWindow") + " " + item().title}
                    onPress={() => deck.detach(item())}
                    style={continuousSurface(10)}
                    class="px-4 h-9 flex-row gap-1.5 items-center bg-card border border-border/75 justify-center active:bg-accent"
                  >
                    <Text class="text-[13px] font-medium text-foreground">{word("focusWindow")}</Text>
                    <Icon name="external" size={13} tone="foreground" />
                  </View>
                </View>
              ) : (
                <TerminalPane
                  session={item()}
                  onQuote={deck.quote}
                  subscribe={deck.subscribe}
                  onClose={() => deck.close(item().id)}
                  onDetach={() => deck.detach(item())}
                />
              )
            }
          </Each>
        </View>
      ) : (
        <View class="flex-1 bg-sidebar items-center justify-center px-10 gap-3">
          <View style={continuousSurface(14)} class="w-12 h-12 bg-primary items-center justify-center">
            <Icon name="terminal" size={20} tone="primary-foreground" />
          </View>
          <Text class="text-[15px] text-foreground font-semibold">{word("terminalIntro")}</Text>
          <Text class="text-[13px] text-muted-foreground text-center max-w-[300px]">
            {word("terminalHelp")}
          </Text>
          <View
            role="button"
            accessibilityLabel={word("newTerminal")}
            onPress={() => void add()}
            style={continuousSurface(10)}
            class="mt-1 px-4 h-9 items-center justify-center bg-primary active:bg-primary/90"
          >
            <Text class="text-[13px] font-medium text-primary-foreground">{word("newTerminal")}</Text>
          </View>
        </View>
      )}
      {issue() ? <Text class="text-xs px-4 py-2 text-destructive">{issue()}</Text> : null}
      {listFailed() ? (
        <View class="shrink-0 flex-row items-center px-4 py-3 gap-2 border-t border-border">
          <Text class="flex-1 text-xs text-destructive">{word("termLoadingFailed")}</Text>
          <View
            role="button"
            onPress={() => deck.refresh()}
            class="px-3 py-1.5 rounded-lg bg-accent active:bg-muted"
          >
            <Text class="text-xs font-medium text-foreground">{word("retry")}</Text>
          </View>
        </View>
      ) : loaded() ? (
        <View class="shrink-0 px-4 py-3 gap-2 border-t border-border">
          <View class="flex-row items-center gap-2">
            <Text class="flex-1 text-xs font-medium text-foreground">
              {word(props.room()?.project_access ? "projectTerm" : "shareTerm")} ·{" "}
              {word(asking() ? "askTerm" : allowed() ? "enabled" : "humanOnly")}
            </Text>
            {!props.room()?.danger_mode && confirmAccess() ? (
              <View role="button" onPress={() => confirmAccess.set(false)} class="px-2 py-1">
                <Text class="text-xs text-muted-foreground">{word("cancel")}</Text>
              </View>
            ) : null}
            {!props.room()?.danger_mode && confirmAccess() && !allowed() ? (
              <View
                role="button"
                accessibilityLabel={word("askTerm")}
                onPress={() => void access(true)}
                class="px-3 py-1.5 rounded-lg bg-primary active:bg-primary/80"
              >
                <Text class="text-xs font-medium text-primary-foreground">{word("askTerm")}</Text>
              </View>
            ) : null}
            {!props.room()?.danger_mode && (props.room()?.project_access ? props.room()?.shared_tools : !props.room()?.delegated) &&
            props.room()?.team_mode !== "off" ? (
              <View
                role="button"
                accessibilityLabel={accessLabel()}
                tooltip={hint(accessLabel())}
                onPress={() => void access()}
                class="px-3 py-1.5 rounded-lg bg-accent active:bg-muted"
              >
                <Text class={`text-xs font-medium ${confirmAccess() ? "text-destructive" : "text-foreground"}`}>
                  {accessAction()}
                </Text>
              </View>
            ) : null}
          </View>
          {confirmAccess() || allowed() ? (
            <Text class="text-xs text-muted-foreground">
              {word(
                asking()
                  ? "askTermNotice"
                  : allowed()
                    ? "terminalAllowed"
                    : props.room()?.project_access
                      ? "projectTermNotice"
                      : "terminalNotice",
              )}
            </Text>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
