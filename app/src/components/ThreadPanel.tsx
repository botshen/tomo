import { ToolTrail } from "./ToolTrail";
import { ThinkingBlock } from "./ThinkingBlock";
import { computed, effect, List, signal, Text, token, View } from "nsh";
import type { InputRef, ListRef } from "nsh";
import { Input, TextView } from "nsh/base";
import { ToolbarAction, ActionMenu, hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { windowMessages } from "../ui/motion";
import { continuousSurface, glassMainAction, isDarkAppearance, paneComposer } from "../ui/glass";
import {
  composerHeight,
  addressedRun,
  addressedMembers,
  conversationTurn,
  runHistory,
  type FocusTarget,
} from "../collaboration";
import { failureText, statusDotClass, statusLabel, word } from "../collabText";
import { locale, tr } from "../i18n";
import { formatMessageFooter } from "../ui/toolTrail";
import { usageDetails } from "../usage";
import { resultLabel, resultStatus } from "../activity";
import type { Message, Room } from "../types";
import type { DraftRouting } from "../draftRouting";
import { ChangesButton, ReviewDialog } from "./Changes";
import { createMentionMenu, Recipients, MentionSuggestions } from "./Recipients";
import { chatTimeline, messageShape, CollaborationCard } from "./CollaborationCard";
import { Avatar, ConversationAvatar } from "./Avatar";
import { ContextShelf, ProgressNote, RunNotice, RunStopButton } from "./RunControls";
import { CopyButton, SourceButton, type ChatActions } from "./ChatReference";
import { DeliveryReceipt } from "./DeliveryReceipt";
import { LiveActivityBar, PendingPill } from "./PendingPill";
import { maxFile, type AttachmentDrafts } from "../attachments";
import { noteCommand, type Observer } from "../observer";
import { ObserverNote } from "./ObserverNote";
import {
  AttachButton,
  AttachmentViewer,
  createFileViewer,
  DraftAttachments,
  MessageAttachments,
} from "./Attachments";

export function ThreadPanel(props: {
  room: () => Room | undefined;
  rooms: () => Room[];
  messages: () => Message[];
  label?: () => string;
  small?: () => boolean;
  historyId?: () => string;
  focusTarget: () => FocusTarget | null;
  onLocate: (target: FocusTarget) => void;
  onLatest?: () => void;
  submitting: () => boolean;
  draft: () => string;
  attachments: AttachmentDrafts;
  notes: Observer;
  onDraft: (text: string) => void;
  routing: DraftRouting;
  onSend: () => Promise<boolean>;
  actions: ChatActions;
  onQuote: import("../diffQuote").AddDiffQuote;
  onClose: () => void;
  onReview: () => void;
  onDetach?: () => void;
  onTerminal?: () => void;
  hasTerminal?: () => boolean;
  variant?: "tile" | "window";
  onOpen: (roomId: string, messageId?: string) => void;
  onPeek: (roomId: string, runId?: string) => void;
}) {
  const room = props.room;
  const id = computed(() => room()?.id);
  const fileRoom = () => id() ?? "";
  const viewer = createFileViewer();
  const composerInset = signal(144);
  const hasDraft = () => !!props.draft().trim() || props.attachments.has(fileRoom());
  const route = () => props.routing.read(id() ?? "");
  const target = () => route().target;
  const choose = (member: string) => props.routing.choose(id() ?? "", member);
  const issue = signal("");
  const expandedThinking = signal<Record<string, boolean>>({});
  const fullThinking = signal<Record<string, boolean>>({});
  const workspaceDiff = signal<string | null>(null);
  const chosen = computed(() => addressedRun(room(), target(), props.draft()));

  const label = () => props.label?.() ?? room()?.title ?? "";
  const suffix = () => " " + label();
  const small = () => !!props.small?.();
  const history = () => props.historyId?.() ?? "";
  const transcript = windowMessages(id, props.messages);
  const visible = computed(() => (history() ? runHistory(transcript(), history()) : transcript()));
  const timeline = computed(() => chatTimeline(visible(), props.focusTarget()?.message, room()));
  const turn = computed(() => conversationTurn(room(), visible(), history() || chosen()?.id));
  const owner = () => turn().speaker ?? room()?.members[0];
  const group = () => (room()?.members.length ?? 0) > 1;
  const subtitle = () => {
    if (history()) return word("historical");
    if (turn().active?.caller_alias) {
      return (
        (turn().active?.analysis_only ? word("readOnly") + " · " : "") + word("returnTo") + " " + turn().caller
      );
    }
    if (group()) {
      const count = tr().membersCount(room()!.members.length);
      const run = turn().active;
      return run ? count + " · " + run.alias + " · " + statusLabel(run.status) : count;
    }
    return (
      (turn().active || !room() ? statusLabel(turn().active?.status) : resultLabel(room()!)) +
      " · " +
      (owner()?.alias ?? "")
    );
  };
  const inputLabel = () => word("sendChat") + suffix();
  const enabled = computed(() =>
    noteCommand(props.draft())
      ? !props.notes.read(fileRoom()).pending
      : hasDraft() &&
        props.attachments.ready(fileRoom()) &&
        addressedMembers(room(), target(), props.draft()).length > 0 &&
        !props.submitting() &&
        chosen()?.status !== "stopping",
  );
  let input: InputRef | null = null;
  const mentions = createMentionMenu({
    room, target, draft: props.draft,
    onPick: (text) => {
      choose("");
      props.onDraft(text);
      input?.focus();
      input?.setSelection(text.length);
    },
  });
  let list: ListRef | null = null;

  effect(() => {
    const roomId = id();
    if (!roomId) return;
    history();
    issue.set("");
    const t = setTimeout(() => list?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(t);
  });
  const textHeight = signal(0);
  const textWidth = signal(0);
  effect(() => {
    if (props.variant === "window" || !id() || props.actions.focusDraft() !== id() || history()) return;
    const timer = setTimeout(() => {
      input?.focus();
      input?.setSelection(props.draft().length);
    }, 80);
    return () => clearTimeout(timer);
  });
  const located = computed(() => {
    const dest = props.focusTarget();
    const view = props.variant === "tile" ? "tiles" : props.variant || "side";
    return dest?.room === id() && dest?.view === view ? dest : null;
  });
  const position = computed(() => {
    const dest = located();
    return dest
      ? timeline().findIndex((m) => m.id === dest.message || m.assignments?.some((x) => x.id === dest.message))
      : -1;
  });
  effect(() => {
    const index = position();
    if (!located() || index < 0) return;
    const timer = setTimeout(() => list?.scrollToIndex({ index, viewPosition: 0.35, animated: false }), 60);
    return () => clearTimeout(timer);
  });

  const send = async () => {
    input?.commitComposition();
    if (!enabled()) return;
    issue.set("");
    const command = noteCommand(props.draft());
    await props.onSend();
    if (!command) list?.scrollToEnd({ animated: true });
  };

  return (
    <View
      style={props.variant === "tile" ? continuousSurface(18) : {}}
      class={`flex-1 w-full min-w-0 flex-col bg-background ${props.variant === "tile" ? "border border-border/80 overflow-hidden" : ""}`}
    >
      <View
          class={`shrink-0 ${small() ? "h-12" : "h-[58px]"} pl-3 pr-2 flex-row items-center gap-1 border-b border-border/80 bg-card`}
      >
        <View
          role="button"
          accessibilityLabel={word("openChat") + suffix()}
          tooltip={hint(word("openChat") + suffix())}
          onPress={() => props.onOpen(id() ?? "", history() ? visible()[0]?.id : undefined)}
          style={continuousSurface(10)}
          class="flex-1 min-w-0 flex-row items-center gap-2.5 px-1 py-0.5 hover:bg-muted active:bg-accent"
        >
          {group() ? (
            <ConversationAvatar room={() => room()!} busy={() => false} />
          ) : (
            <Avatar
              color={() => owner()?.avatar_color}
              glyph={() => owner()?.avatar_glyph}
              seedHint={() => owner()?.alias ?? ""}
              size={32}
            />
          )}
          <View class="flex-1 min-w-0 gap-0.5">
            <View class="flex-row items-center gap-1">
              <Text class="shrink text-sm font-semibold text-foreground line-clamp-1">{label()}</Text>
              <Icon name="chevron-right" size={12} tone="muted" />
            </View>
            <View class="flex-row items-center gap-1.5">
              {turn().active || room()?.status === "error" ? (
                <View
                  class={`w-1.5 h-1.5 rounded-full ${statusDotClass(turn().active?.status || (room() && resultStatus(room()!)))}`}
                />
              ) : null}
              <Text class="flex-1 text-xs text-muted-foreground line-clamp-1">{subtitle()}</Text>
            </View>
          </View>
        </View>
        {props.onTerminal && props.onDetach ? (
          <ActionMenu
            label={word("more") + suffix()}
            active={props.hasTerminal?.()}
            items={[
              {
                label: word(props.hasTerminal?.() ? "hideTerminal" : "terminals"),
                icon: "terminal",
                run: props.onTerminal,
              },
              { label: word("detach"), icon: "window", run: props.onDetach },
            ]}
          />
        ) : props.onDetach ? (
          <ToolbarAction label={word("detach") + suffix()} icon="window" onPress={props.onDetach} />
        ) : props.onTerminal ? (
          <ToolbarAction
            label={word("terminals") + suffix()}
            icon="terminal"
            onPress={props.onTerminal}
            active={props.hasTerminal?.()}
          />
        ) : null}
        {props.variant !== "window" ? (
          <ToolbarAction
            label={word(props.variant === "tile" ? "hideChat" : "closePane") + suffix()}
            icon="close"
            onPress={props.onClose}
          />
        ) : null}
      </View>
      {room()?.copy_base ? (
        <View class="shrink-0 flex-row gap-2 items-center justify-between px-4 py-2 border-b border-border/60">
          <Text class="text-xs font-mono text-muted-foreground">
            {word("copyMode")} · {room()?.copy_base?.slice(0, 8)}
          </Text>
          <ChangesButton onQuote={props.onQuote} room={room} />
        </View>
      ) : null}
      {room()?.context_count ? <ContextShelf room={room} onSource={props.onOpen} /> : null}
      {history() ? (
        <View class="shrink-0 bg-accent/70 px-4 py-2 flex-row items-center gap-2">
          <Text class="flex-1 text-xs text-muted-foreground">{word("showingTask")}</Text>
          <View
            role="button"
            onPress={props.onLatest}
            style={continuousSurface(8)}
            class="flex-row items-center gap-1 px-2.5 py-1 bg-background active:bg-muted"
          >
            <Text class="text-xs font-medium text-foreground">{word("latest")}</Text>
            <Icon name="arrow-down" size={11} tone="foreground" />
          </View>
        </View>
      ) : null}
      <View class="flex-1 min-h-0 relative">
        <List
          ref={(el) => {
            list = el;
          }}
          each={timeline()}
          keyExtractor={(m) => m.id}
          initialScrollAtEnd
          maintainVisibleContentPosition={{ autoscrollToBottomThreshold: 72 }}
          estimatedItemSize={90}
          class="flex-1 overflow-hidden"
          contentStyle={{
            paddingHorizontal: 16,
            paddingTop: small() ? 12 : 16,
            gap: small() ? 12 : 16,
            paddingBottom: history() ? 16 : composerInset(),
          }}
        >
          {(msg) => {
            const shape = messageShape(msg);
            return (
              <View
                class={
                  located()?.message === msg().id || msg().assignments?.some((m) => m.id === located()?.message)
                    ? "rounded-xl bg-amber-500/12 px-1.5 py-1"
                    : ""
                }
              >
                {shape.kind() === "system" ? (
                  <Text
                    class={`text-xs ${shape.status() === "error" ? "text-destructive" : "text-muted-foreground"}`}
                  >
                    {msg().content}
                  </Text>
                ) : shape.kind() === "user" ? (
                  <View class="items-end gap-1">
                    {msg().caller_alias ? (
                      <View class="flex-row gap-2 items-center">
                        <Text class="text-xs text-muted-foreground">
                          {word("lead")} · {msg().caller_alias}
                        </Text>
                        <SourceButton message={msg} actions={props.actions} />
                      </View>
                    ) : null}
                    <MessageAttachments message={msg} viewer={viewer} />
                    {shape.content() ? (
                      <View style={continuousSurface(16)} class="px-3.5 py-2 bg-accent max-w-[88%]">
                        <Text class="text-sm text-accent-foreground">{msg().content}</Text>
                      </View>
                    ) : null}
                    {msg().delivery || msg().deliveries ? <DeliveryReceipt message={msg} /> : null}
                  </View>
                ) : shape.assignment() ? (
                  <CollaborationCard
                    compact
                    message={msg}
                    open={(m) => props.onPeek(m.subthread_id!, m.run_id)}
                  />
                ) : (
                  <View
                    class={`gap-2 ${shape.kind() === "relay" ? "pl-3 border-l-2 border-foreground/20" : ""}`}
                  >
                    <View class="flex-row gap-1.5 items-center">
                      {msg().avatar_glyph || shape.kind() === "bot" ? (
                        <Avatar
                          color={() => msg().avatar_color}
                          glyph={() => msg().avatar_glyph}
                          seedHint={() => msg().author_name}
                          animate={false}
                          size={22}
                        />
                      ) : null}
                      <Text class="shrink min-w-0 text-[13px] font-semibold text-foreground line-clamp-1">
                        {msg().author_name}
                      </Text>
                      {shape.kind() === "relay" ? (
                        <>
                          <Text class="text-xs text-muted-foreground">
                            {word(
                              msg().delivery === "cancelled" ? "relayCancelled" : msg().caller_alias
                                ? "assignment"
                                : msg().peer_question
                                  ? "peerQuestion"
                                  : msg().in_reply_to
                                    ? "peerAnswer"
                                    : "relay",
                            )}
                          </Text>
                          <SourceButton message={msg} actions={props.actions} />
                        </>
                      ) : msg().step && msg().step! > 1 ? (
                        <Text class="text-[11px] text-muted-foreground">
                          {word("resumed")} · {msg().step}
                        </Text>
                      ) : null}
                      <View class="flex-1" />
                    </View>
                    {shape.kind() === "relay" ? <MessageAttachments message={msg} viewer={viewer} /> : null}
                    <ToolTrail
                      message={msg}
                      onInspectDiff={
                        room()?.work_dir ? (file) => workspaceDiff.set(file ?? "") : undefined
                      }
                    />
                    {shape.progress() ? (
                      <ProgressNote text={() => msg().progress!} live={() => shape.status() === "streaming"} />
                    ) : null}
                    {shape.thinking() ? (
                      <ThinkingBlock
                        thinking={() => msg().thinking ?? ""}
                        live={() =>
                          shape.status() === "streaming" &&
                          (!shape.content() || /思考|thinking/i.test(msg().stage ?? ""))
                        }
                        expanded={() => !!expandedThinking()[msg().id]}
                        full={() => !!fullThinking()[msg().id]}
                        onToggle={() =>
                          expandedThinking.update((prev) => ({
                            ...prev,
                            [msg().id]: !prev[msg().id],
                          }))
                        }
                        onToggleFull={() =>
                          fullThinking.update((prev) => ({
                            ...prev,
                            [msg().id]: !prev[msg().id],
                          }))
                        }
                      />
                    ) : null}
                    {shape.content() ? (
                      <TextView
                        markdown={msg().content}
                        selectable
                        options={{ streaming: shape.status() === "streaming" }}
                      />
                    ) : shape.status() === "waiting" || shape.status() === "streaming" ? (
                      <PendingPill
                        stage={() => msg().stage || tr().waitingDefault}
                        createdAt={() => msg().created_at}
                        tokens={() => msg().completion_tokens}
                      />
                    ) : null}
                    {shape.writing() ? <LiveActivityBar message={msg} /> : null}
                    {shape.status() === "done" && shape.content() ? (
                      <View class="flex-row items-center gap-2 pt-0.5">
                        <CopyButton text={() => msg().content} />
                        {formatMessageFooter(msg(), locale() === "en") ? (
                          <View
                            tooltip={hint(msg().usage ? usageDetails(msg().usage!) : formatMessageFooter(msg(), locale() === "en"))}
                            class="shrink min-w-0 py-1"
                          >
                            <Text class="text-xs font-mono text-muted-foreground/85 line-clamp-1">
                              {formatMessageFooter(msg(), locale() === "en")}
                            </Text>
                          </View>
                        ) : null}
                      </View>
                    ) : null}
                    {shape.status() === "cancelled" ? (
                      <Text class="text-xs text-muted-foreground">{msg().stage || word("cancelled")}</Text>
                    ) : null}
                    {msg().error ? (
                      <Text class="text-xs text-destructive">{failureText(msg().error, msg().task_issue)}</Text>
                    ) : null}
                  </View>
                )}
              </View>
            );
          }}
        </List>
        {!history() ? (
          <View
            style={{ position: "absolute", left: 0, right: 0, bottom: 0, pointerEvents: "box-none" }}
            onLayout={({ bounds }) => composerInset.set(Math.ceil(bounds.size.height) + 10)}
            class={`px-3.5 ${small() ? "pb-2.5 pt-1 gap-1" : "pb-3.5 pt-2 gap-1.5"}`}
          >
            {issue() ? (
              <View style={continuousSurface(10)} class="px-2.5 py-1.5 bg-destructive/10">
                <Text class="text-xs text-destructive">{issue()}</Text>
              </View>
            ) : null}
            <RunNotice messages={visible} onReview={props.onReview} run={chosen} />
            <ObserverNote
              compact
              id={fileRoom}
              notes={props.notes}
              focus={() => {
                input?.focus();
                input?.setSelection(props.draft().length);
              }}
              source={(message) =>
                props.onLocate({
                  room: fileRoom(),
                  view: props.variant === "tile" ? "tiles" : props.variant || "side",
                  message,
                })
              }
            />
            <MentionSuggestions menu={mentions} />
            {(room()?.members?.length ?? 0) > 1 ? (
              <View class="flex-row items-center px-1">
                <Recipients
                  room={room}
                  draft={props.draft}
                  target={target}
                  compact={() => true}
                  suffix={suffix}
                  onTarget={(id) => {
                    choose(id);
                    input?.focus();
                  }}
                />
              </View>
            ) : null}
            <View
              style={paneComposer(isDarkAppearance(), hasDraft())}
              onFileDrop={({ uris }) => props.attachments.drop(fileRoom(), uris)}
              class="px-2 py-2 gap-1.5"
            >
              <DraftAttachments id={fileRoom} drafts={props.attachments} viewer={viewer} />
              <View class="flex-row items-end gap-1.5">
                <AttachButton id={fileRoom} drafts={props.attachments} focus={() => input?.focus()} />
                <View class="flex-1 min-w-0 pb-1">
                  <Input
                    ref={(el) => {
                      input = el;
                    }}
                    value={props.draft()}
                    pasteBehavior="report"
                    pasteMaxSize={maxFile}
                    onPaste={(event) => props.attachments.paste(fileRoom(), event, input)}
                    onFocus={mentions.focus}
                    onBlur={mentions.blur}
                    onSelectionChange={mentions.selection}
                    onCompositionChange={mentions.composition}
                    onChange={({ value }) => {
                      mentions.reset();
                      props.routing.typed(room(), value);
                      props.onDraft(value);
                    }}
                    accessibilityLabel={inputLabel()}
                    multiline
                    submitBehavior="submit"
                    onSubmit={() => { if (!mentions.submit()) void send(); }}
                    placeholder={
                      chosen()?.question
                        ? word("awaitingHint")
                        : chosen()
                          ? word("feedbackHint")
                          : (room()?.members.length ?? 0) > 1
                            ? word("mentionHint")
                            : tr().composerPlaceholder(owner()?.alias || label())
                    }
                    onContentSizeChange={({ size }) => textHeight.set(size.height)}
                    onLayout={({ bounds }) => textWidth.set(bounds.size.width)}
                    style={{
                      placeholderColor: token("muted-foreground"),
                      height: composerHeight(
                        textHeight(),
                        small() ? "compact" : "pane",
                        props.draft(),
                        textWidth(),
                      ),
                    }}
                    class="text-sm text-foreground"
                  />
                </View>
                {chosen() && !hasDraft() ? (
                  <RunStopButton variant="pane" rooms={props.rooms} justSubmitted={props.routing.justSubmitted} run={chosen} onError={(s) => issue.set(s)} />
                ) : (
                  <View
                    role="button"
                    accessibilityLabel={word("sendMessageTo") + suffix()}
                    accessibilityState={{ disabled: !enabled() }}
                    onPress={() => void send()}
                    style={glassMainAction(isDarkAppearance(), !enabled(), "opaque")}
                    class="w-8 h-8 items-center justify-center"
                  >
                    <Icon
                      name="arrow-up"
                      size={17}
                      strokeWidth={2.2}
                      tone={enabled() ? "primary-foreground" : "muted"}
                    />
                  </View>
                )}
              </View>
            </View>
          </View>
        ) : null}
      </View>
      <AttachmentViewer viewer={viewer} />
      {workspaceDiff() !== null && room() ? (
        <ReviewDialog
          room={room()!}
          file={workspaceDiff() || undefined}
          workspace
          onQuote={props.onQuote}
          close={() => workspaceDiff.set(null)}
        />
      ) : null}
    </View>
  );
}
