import { computed, effect, signal, Scroll, Text, View, type InputRef } from "nsh";
import { Dialog, Input } from "nsh/base";
import { activityClock, progressLabel, quietMinutes } from "../activity";
import { replyQuestion } from "../api";
import { createAttachmentDrafts, maxFile } from "../attachments";
import { AttachButton, AttachmentViewer, createFileViewer, DraftAttachments } from "./Attachments";
import { activity, attentionCount, needsAttention, roomLabel } from "../collaboration";
import { statusLabel, statusDotClass, word } from "../collabText";
import { RecentResults } from "./RecentResults";
import type { Outcome, Room, RunSummary } from "../types";
import { ChangesButton } from "./Changes";
import { terminalAPI, type LocalTerminal } from "../terminal";
import { ApprovalCards } from "./ApprovalCards";
import { Icon } from "../ui/Icon";
import { ToolbarAction } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { Avatar } from "./Avatar";

type Props = {
  rooms: () => Room[];
  onQuote: import("../diffQuote").AddDiffQuote;
  onClose: () => void;
  onVisit: (run: RunSummary) => void;
  onOutcome: (row: Outcome, details: boolean) => void;
  onPeek: (roomId: string) => void;
  onDetach: (roomId: string) => void;
  terminalRevision: () => number;
  onTerminal: (term: LocalTerminal, window: boolean) => void;
};

// Kept outside the conditional dialog mount so closing it never loses a draft.
export function createInbox(rooms: () => Room[]) {
  const drafts = signal<Record<string, string>>({});
  const attachments = createAttachmentDrafts();
  const pending = signal<Record<string, boolean>>({});
  const issues = signal<Record<string, string>>({});
  const key = (run: RunSummary) => run.id + "/" + run.step;
  // A question can also be answered from the conversation or a different
  // window. Never move its unsent files to the next question in that room.
  effect(() => {
    const ids = attachments.rooms();
    if (!ids.length) return;
    const active = new Set(rooms().flatMap(r =>
      (r.active_runs ?? []).filter(a => a.status === "waiting_input").map(key)));
    for (const id of ids) if (!active.has(id)) attachments.forget(id);
  });
  const ready = (id: string) => !pending()[id] && attachments.ready(id) &&
    (!!drafts()[id]?.trim() || attachments.has(id));
  const edit = (run: RunSummary, value: string) =>
    drafts.update((prev) => ({ ...prev, [key(run)]: value }));
  const submit = async (run: RunSummary) => {
    const id = key(run);
    if (!ready(id)) return;
    const answer = drafts()[id]?.trim() ?? "";
    const files = attachments.read(id).files.map(f => f.file);
    pending.update((prev) => ({ ...prev, [id]: true }));
    issues.update((prev) => ({ ...prev, [id]: "" }));
    try {
      await replyQuestion(run.id, run.step, answer, files);
      attachments.forget(id);
      drafts.update((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
    } catch (e) {
      issues.update((prev) => ({ ...prev, [id]: String(e) }));
    } finally {
      pending.update((prev) => ({ ...prev, [id]: false }));
    }
  };
  const updates = signal(0);
  const attention = signal(0);
  const unread = signal<string[]>([]);
  const completed = (ids: string[], background: string[]) => {
    if (!ids.length) return;
    updates.update((n) => n + 1);
    if (background.length) unread.update((old) => [...new Set([...background, ...old])].slice(0, 30));
  };
  const markSeen = (ids: string[]) => unread.update((old) => old.filter((id) => !ids.includes(id)));
  return { edit, submit, key, drafts, attachments, ready, pending, issues, updates, unread, completed, markSeen, attention };
}

export function InboxDialog(props: Props & { inbox: ReturnType<typeof createInbox> }) {
  const clock = activityClock(() => props.rooms().some((room) => !!room.active_runs?.length));
  const all = computed(() => activity(props.rooms(), clock()));
  const waiting = computed(() => all().filter((x) => needsAttention(x.run)));
  const tab = signal<"attention" | "active" | "recent" | "terminalList" | "copies">(
    waiting().length ? "attention" : props.inbox.unread().length || !all().length ? "recent" : "active",
  );
  let initial = props.inbox.attention();
  effect(() => {
    const request = props.inbox.attention();
    if (request !== initial) {
      initial = request;
      tab.set("attention");
    }
  });
  const terminals = signal<LocalTerminal[]>([]);
  const terminalError = signal("");
  effect(() => {
    props.terminalRevision();
    let live = true;
    void terminalAPI
      .list("")
      .then((res) => {
        if (live) {
          terminals.set(res.terminals.slice().reverse());
          terminalError.set("");
        }
      })
      .catch((err) => {
        if (live) terminalError.set(String(err));
      });
    return () => {
      live = false;
    };
  });
  const copies = computed(() => props.rooms().filter((r) => r.copy_base));
  const entries = computed(() => (tab() === "attention" ? waiting() : tab() === "active" ? all() : []));
  const count = (name: ReturnType<typeof tab>) =>
    name === "recent"
      ? props.inbox.unread().length
      : name === "attention"
        ? attentionCount(waiting())
        : name === "active"
          ? all().length
          : name === "copies"
            ? copies().length
            : terminals().length;
  const roomName = (id: string) =>
    roomLabel(
      props.rooms().find((r) => r.id === id),
      props.rooms(),
    );
  const { key, pending, drafts, attachments, ready, issues, edit, submit } = props.inbox;
  const viewer = createFileViewer();
  const visit = (run: RunSummary) => {
    props.onClose();
    props.onVisit(run);
  };
  return (
    <Dialog
      open
      onCancel={props.onClose}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View style={continuousSurface(20)} class="w-[668px] max-w-full h-[620px] max-h-full bg-card border border-border overflow-hidden shadow-xl">
        <View class="shrink-0 flex-row items-center justify-between h-[52px] pl-5 pr-3">
          <Text class="text-[15px] font-semibold text-foreground">{word("inbox")}</Text>
          <View class="flex-row gap-2.5 items-center">
            {waiting().length && !waiting()[0].run.approval_count ? (
              <View
                role="button"
                accessibilityLabel={word("firstQuestion")}
                onPress={() => visit(waiting()[0].run)}
                style={continuousSurface(8)}
                class="flex-row items-center gap-2 px-2.5 h-8 hover:bg-muted active:bg-accent"
              >
                <Text class="text-xs font-medium text-foreground">{word("firstQuestion")}</Text>
                <Text class="text-[11px] font-mono text-muted-foreground">⇧⌘U</Text>
              </View>
            ) : null}
            <ToolbarAction label={word("cancel")} icon="close" onPress={props.onClose} />
          </View>
        </View>
        <View class="shrink-0 px-4 pb-3 mb-3 border-b border-border/70 flex-row flex-wrap items-center gap-1">
          {(["attention", "active", "recent", "terminalList", "copies"] as const).map((k) => (
            <View role="button" accessibilityLabel={word(k)} accessibilityState={{selected: tab() === k}}
              onPress={() => tab.set(k)} style={continuousSurface(9)}
              class={`h-8 px-2.5 flex-row items-center gap-1.5 ${tab() === k ? "bg-accent" : "hover:bg-muted active:bg-accent"}`}>
              <Text class={`text-[13px] ${tab() === k ? "font-semibold text-foreground" : "font-medium text-muted-foreground"}`}>
                {word(k)}
              </Text>
              {count(k) > 0 ? (
                <View class={`rounded-full min-w-[18px] h-[18px] px-1 items-center justify-center ${
                  k === "attention" ? "bg-amber-500/25" : k === "recent" ? "bg-sky-500/20" : "bg-foreground/10"
                }`}>
                  <Text class="text-[11px] font-medium text-foreground">{count(k)}</Text>
                </View>
              ) : null}
            </View>
          ))}
        </View>
        {tab() !== "recent" ? (
          <Text class="shrink-0 px-5 pb-2 text-xs text-muted-foreground">
            {word(
              tab() === "terminalList"
                ? "terminalHint"
                : tab() === "copies"
                  ? "reviewHintList"
                  : "activityHint",
            )}
          </Text>
        ) : null}
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-3 pb-5 pt-1">
          {tab() === "recent" ? (
            <RecentResults
              revision={props.inbox.updates}
              roomName={roomName}
              rooms={props.rooms}
              onOpen={props.onOutcome}
              onSeen={props.inbox.markSeen}
            />
          ) : null}
          {tab() === "terminalList" && terminalError() ? (
            <Text class="text-xs text-destructive">{terminalError()}</Text>
          ) : null}
          {tab() !== "recent" && !count(tab()) && !(tab() === "terminalList" && terminalError()) ? (
            <View class="items-center justify-center h-56 gap-3">
              <Icon name={tab() === "terminalList" ? "terminal" : tab() === "copies" ? "branch" : tab() === "attention" ? "inbox" : "layers"} size={24} tone="muted" />
              <Text class="text-[13px] text-muted-foreground">
                {word(
                  tab() === "attention"
                    ? "attentionEmpty"
                    : tab() === "terminalList"
                      ? "terminalEmpty"
                      : tab() === "copies"
                        ? "copiesEmpty"
                        : "activityEmpty",
                )}
              </Text>
            </View>
          ) : null}
          <Each of={tab() === "terminalList" ? terminals() : []} key={(t) => t.id}>
            {(term) => (
              <View style={continuousSurface(14)} class="p-3.5 border border-border/75 bg-muted/30 gap-2.5">
                <View class="flex-row items-center gap-2.5">
                  <View style={continuousSurface(8)} class="bg-[#1B1E26] w-8 h-8 items-center justify-center">
                    <Icon name="terminal" size={14} color="#F4F4F6" />
                  </View>
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-[13px] font-medium text-foreground line-clamp-1">{term().title}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {roomName(term().room_id)} · {term().shell}
                      {term().job ? " · " + word("job") : ""}
                    </Text>
                  </View>
                  <View
                    class={`w-2 h-2 rounded-full ${term().ended ? "bg-muted-foreground/60" : "bg-emerald-500"}`}
                  />
                  <Text class="text-xs font-mono text-muted-foreground">
                    {term().ended
                      ? word("terminalStopped") + " · " + term().exit_code
                      : word("runningShell")}
                  </Text>
                </View>
                <View class="flex-row gap-1.5 items-center">
                  <View
                    role="button"
                    accessibilityLabel={word("jump") + " " + term().title}
                    onPress={() => {
                      props.onClose();
                      props.onTerminal(term(), false);
                    }}
                    style={continuousSurface(8)}
                    class="px-2 py-1.5 flex-row items-center gap-1 active:bg-accent"
                  >
                    <Text class="text-xs font-medium text-foreground">{word("jump")}</Text>
                    <Icon name="chevron-right" size={12} tone="foreground" />
                  </View>
                  <View
                    role="button"
                    accessibilityLabel={word("detach") + " " + term().title}
                    onPress={() => {
                      props.onClose();
                      props.onTerminal(term(), true);
                    }}
                    style={continuousSurface(8)}
                    class="px-2 py-1.5 flex-row items-center gap-1 active:bg-accent"
                  >
                    <Icon name="window" size={12} tone="muted" />
                    <Text class="text-xs font-medium text-muted-foreground">{word("windows")}</Text>
                  </View>
                  {term().owner_run ? (
                    <Text class="text-xs font-medium text-emerald-600">{word("terminalAuthor")}</Text>
                  ) : null}
                </View>
              </View>
            )}
          </Each>
          <Each of={tab() === "copies" ? copies() : []} key={(r) => r.id}>
            {(copy) => (
              <View style={continuousSurface(14)} class="px-4 py-3.5 flex-row items-center gap-3 border border-border/75 bg-muted/30">
                <View
                  role="button"
                  accessibilityLabel={word("peek") + " " + copy().title}
                  onPress={() => {
                    props.onClose();
                    props.onPeek(copy().id);
                  }}
                  class="flex-1 min-w-0 gap-1"
                >
                  <View class="flex-row items-center gap-1">
                    <Text class="shrink text-[13px] font-medium text-foreground line-clamp-1">
                      {roomLabel(copy(), props.rooms())}
                    </Text>
                    <Icon name="chevron-right" size={13} tone="muted" />
                  </View>
                  <Text class="text-xs font-mono text-muted-foreground line-clamp-1">
                    {roomName(copy().parent_id ?? "")} · {copy().copy_base?.slice(0, 8)}
                  </Text>
                </View>
                <ChangesButton onQuote={props.onQuote} room={copy} />
              </View>
            )}
          </Each>
          <Each of={entries()} key={(entry) => key(entry.run)}>
            {(item) => {
              const run = () => item().run;
              const room = () => item().room;
              const actor = () => room().members.find((m) => m.id === run().member_id);
              const id = () => key(run());
              const draft = () => drafts()[id()] ?? "";
              const enabled = () => ready(id());
              let input: InputRef | null = null;
              const label = () => roomLabel(room(), props.rooms());
              const parent = () => props.rooms().find((r) => r.id === room().parent_id);
              const question = () => run().status === "waiting_input";
              const quiet = () => quietMinutes(run().status, run().activity_at, clock());
              return (
                <View
                  style={continuousSurface(14)}
                  class={`border p-3.5 gap-3 ${needsAttention(run()) || quiet() ? "border-amber-500/35 bg-amber-500/10" : "border-border/75 bg-muted/30"}`}
                >
                  <View class="flex-row gap-2.5 items-center">
                    <Avatar
                      color={() => actor()?.avatar_color}
                      glyph={() => actor()?.avatar_glyph}
                      seedHint={() => run().alias}
                      size={34}
                      animate={false}
                    />
                    <View class="flex-1 min-w-0 gap-0.5">
                      <Text class="text-[13px] font-medium text-foreground line-clamp-1">
                        {run().alias}
                      </Text>
                      <Text class="text-xs text-muted-foreground line-clamp-1">
                        {parent() ? parent()!.title + " · " : ""}
                        {label()}
                      </Text>
                    </View>
                    <View class={`rounded-full h-2 w-2 ${statusDotClass(run().status)}`} />
                    <Text class={`text-xs max-w-[45%] line-clamp-1 ${quiet() ? "text-amber-600" : "text-muted-foreground"}`}>
                      {progressLabel(run(), clock())}
                    </Text>
                  </View>
                  {run().approval_count ? <ApprovalCards run={run} /> : null}
                  {question() || !run().approval_count ? (
                    <Text class="text-sm text-foreground">{run().question || (room().last_run_id === run().id && run().activity && room().last_preview && room().last_preview !== run().title ? room().last_preview : run().title)}</Text>
                  ) : null}
                  {question() ? (
                    <View class="gap-1.5" style={{pointerEvents: pending()[id()] ? "none" : "auto"}}
                      onFileDrop={({uris}) => { if (!pending()[id()]) attachments.drop(id(), uris); }}>
                      <DraftAttachments id={id} drafts={attachments} viewer={viewer} />
                      <View style={continuousSurface(10)} class="flex-row items-center gap-1.5 border border-border bg-background px-1.5 py-1.5">
                        <AttachButton id={id} drafts={attachments} focus={() => input?.focus()} />
                        <Input
                          ref={el => { input = el; }}
                          readonly={!!pending()[id()]}
                          pasteBehavior="report" pasteMaxSize={maxFile}
                          onPaste={event => { if (!pending()[id()]) attachments.paste(id(), event, input); }}
                          accessibilityLabel={word("reply") + " " + run().alias + " " + label()}
                          value={draft()}
                          placeholder={word("awaitingHint")}
                          onChange={({ value }) => edit(run(), value)}
                          submitBehavior="submit"
                          onSubmit={() => void submit(run())}
                          class="flex-1 text-sm text-foreground"
                        />
                        <View
                          role="button"
                          accessibilityLabel={word("respond") + " " + run().alias + " " + label()}
                          onPress={() => void submit(run())}
                          accessibilityState={{ disabled: !enabled() }}
                          style={continuousSurface(8)}
                          class={`h-8 px-3 items-center justify-center ${enabled() ? "bg-primary" : "bg-muted"}`}
                        >
                          <Text
                            class={`text-xs font-medium ${enabled() ? "text-primary-foreground" : "text-muted-foreground"}`}
                          >
                            {pending()[id()] ? "…" : word("respond")}
                          </Text>
                        </View>
                      </View>
                      {issues()[id()] ? (
                        <Text class="text-xs text-destructive">{issues()[id()]}</Text>
                      ) : null}
                    </View>
                  ) : null}
                  <View class="flex-row items-center gap-2">
                    <View
                      role="button"
                      accessibilityLabel={word("jump") + " " + label()}
                      onPress={() => visit(run())}
                      style={continuousSurface(8)}
                      class="py-1 px-2 flex-row items-center gap-1 active:bg-accent"
                    >
                      <Text class="text-xs font-medium text-foreground">{word("jump")}</Text>
                      <Icon name="chevron-right" size={12} tone="foreground" />
                    </View>
                    <View
                      role="button"
                      accessibilityLabel={word("peek") + " " + label()}
                      onPress={() => {
                        props.onClose();
                        props.onPeek(room().id);
                      }}
                      style={continuousSurface(8)}
                      class="py-1 px-2 active:bg-accent"
                    >
                      <Text class="text-xs font-medium text-muted-foreground">{word("peek")}</Text>
                    </View>
                    <View
                      role="button"
                      accessibilityLabel={word("detach") + " " + label()}
                      onPress={() => props.onDetach(room().id)}
                      style={continuousSurface(8)}
                      class="py-1 px-2 flex-row items-center gap-1 active:bg-accent"
                    >
                      <Icon name="window" size={12} tone="muted" />
                      <Text class="text-xs font-medium text-muted-foreground">{word("windows")}</Text>
                    </View>
                  </View>
                </View>
              );
            }}
          </Each>
        </Scroll>
      </View>
      <AttachmentViewer viewer={viewer} />
    </Dialog>
  );
}
