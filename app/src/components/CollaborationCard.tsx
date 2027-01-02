import { computed, effect, signal, Text, View } from "nsh";
import { activityClock, eventLabel, quietLabel, quietMinutes, verdictLabel } from "../activity";
import { plainPreview } from "../collaboration";
import { failureText, legacyIssue, statusDotClass, word } from "../collabText";
import { locale } from "../i18n";
import type { Message, Room } from "../types";
import { Avatar } from "./Avatar";
import { hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { motionInWindow, onElapsedSecond } from "../ui/motion";
import { formatTaskCardTelemetry } from "../ui/toolTrail";
import { engineShortBadge, isDirectApiEngine } from "../workflows";

export type TimelineMessage = Message & { assignments?: Message[] };

// NSH re-evaluates a conditional subtree when its inputs change. Keep the
// row mounted while tokens arrive, updating the text and not the surrounding
// avatar, actions, attachment views or Markdown renderer.
export function messageShape(message: () => Message) {
  const content = computed(() => !!message().content);
  const status = computed(() => message().status);
  return {
    content, status,
    kind: computed(() => message().author_kind),
    assignment: computed(() => !!message().subthread_id),
    progress: computed(() => !!message().progress),
    thinking: computed(() => !!message().thinking),
    writing: computed(() => status() === "streaming" && content()),
  };
}

// Providers sometimes reformat Chinese prose when relaying the same answer.
// Ignore spacing at Chinese/Latin boundaries and a trailing word-count note,
// but keep whitespace inside words, numbers, quoted code and multiline data.
function comparableReport(text: string) {
  const s = text.trim();
  if (/[\x60\n\r]/.test(s)) return s;
  return s
    .replace(/([。！？])\s*[（(]\d+\s*字[）)]$/, "$1")
    .replace(/([\u3400-\u9fff]) +([a-zA-Z])/g, "$1$2")
    .replace(/([a-zA-Z]) +([\u3400-\u9fff])/g, "$1$2");
}

// Group only adjacent assignments of one initiating run. A later round, a
// message between batches or a different initiator always starts a new row.
// SSE reconciliation, quoting and model history continue using raw messages.
export function chatTimeline(messages: Message[], reveal = "", room?: Room): TimelineMessage[] {
  // A native opening notice repeats both the pane title and the source link
  // of its first assignment. Keep the record intact for explicit navigation.
  const [notice, prompt] = messages;
  if (room?.parent_id && notice?.author_kind === "system" && notice.author_name === "Tomo" &&
      notice.status === "done" && !notice.error && notice.id !== reveal &&
      notice.content.startsWith("来自「") && notice.content.endsWith("」 · " + room.title) &&
      (prompt?.author_kind === "relay" || prompt?.author_kind === "user") &&
      prompt.caller_alias && prompt.source_room_id === room.parent_id) {
    messages = messages.slice(1);
  }
  // Plain conversations need no assignment, retry or relay indexes. Returning
  // the immutable rows also avoids copying history on every streamed update.
  if (!messages.some(m => m.author_kind === "subthread" || m.task_resolution ||
    (m.author_kind === "bot" && m.content?.startsWith("已交给 ")))) return messages;
  const rows: TimelineMessage[] = [];
  const callers = new Map<string, string>();
  const returned = new Map<string, Message>();
  // Derive recovery from the linked attempt, never by matching titles.
  // Keep the interrupted record intact for navigation and audit.
  const replacement = new Map<string, string>();
  for (let i = messages.length - 1; i >= 0; i--) {
    const t = messages[i];
    if (t.author_kind === "subthread" && t.task_retry_of && t.run_id) {
      replacement.set(t.task_retry_of, replacement.get(t.run_id) || t.subthread_status || "working");
    }
  }
  for (const [index, raw] of messages.entries()) {
    // Empty provider turns receive a default handoff receipt. Prefer the
    // durable, two-party transfer notice unless opening the receipt itself.
    if (raw.author_kind === "bot" && raw.run_id && raw.id !== reveal && raw.content?.startsWith("已交给 ")) {
      const next = messages[index + 1];
      const target = raw.content.match(/^已交给 (.+) 继续。$/)?.[1];
      if (target && !raw.progress && next?.author_kind === "system" && next.run_id === raw.run_id &&
          next.content === target + " 已接手 " + raw.author_name + " 的工作") continue;
    }
    const later = raw.task_resolution === "recovered" ? "done" : raw.task_resolution === "recovering" ? "working"
      : !raw.task_resolution && raw.author_kind === "subthread" && raw.run_id ? replacement.get(raw.run_id) : "";
    const m = later ? { ...raw, replacement_status: later } : raw;
    if (m.author_kind === "bot" && m.run_id) callers.set(m.run_id, m.author_name);
    // Some providers relay their final answer as well as returning it. Keep
    // the underlying message (including direct navigation), and show a single
    // copy when the content matches its own completed card. Never fold a Q&A.
    if (
      m.author_kind === "relay" &&
      m.id !== reveal &&
      m.source_run_id &&
      m.run_id &&
      !m.peer_question &&
      !m.in_reply_to &&
      !m.reply_message_id &&
      !m.caller_alias &&
      m.delivery !== "queued"
    ) {
      const task = returned.get(m.source_run_id);
      if (
        task &&
        task.source_run_id === m.run_id &&
        task.subthread_id === m.source_room_id &&
        comparableReport(task.content) === comparableReport(m.content) &&
        cardPreview(task)
      )
        continue;
    }
    if (m.author_kind !== "subthread" || !m.source_run_id || !m.run_id || !m.subthread_id) {
      rows.push(m);
      continue;
    }
    if (m.subthread_status === "done") returned.set(m.run_id, m);
    const prev = rows[rows.length - 1];
    if (
      prev?.assignments &&
      prev.source_run_id === m.source_run_id &&
      !prev.assignments.some((task) => task.subthread_id === m.subthread_id)
    ) {
      prev.assignments.push(m);
    } else {
      rows.push({ ...m, caller_alias: m.caller_alias || callers.get(m.source_run_id), assignments: [m] });
    }
  }
  return rows;
}

export function cardTitle(msg: Message) {
  const label = msg.subthread_title;
  return !label || label === msg.author_name + " 子区" ? msg.author_name : label;
}

export function cardPreview(msg: Message) {
  if (!msg.run_id && (!msg.content || msg.content.startsWith("子区已就绪"))) return word("newBranch");
  if (restored(msg) || msg.task_no_answer || msg.subthread_status === "cancelled" && msg.content === "已停止") return "";
  if (msg.subthread_status === "working" && msg.task_activity === "retry") return "";
  const text = plainPreview(msg.subthread_status === "error" ? failureText(msg.content, msg.task_issue) : msg.content);
  if (text === cardTitle(msg) || text === "任务：" + cardTitle(msg)) return "";
  return text;
}

const restored = (m: Message) => !!m.replacement_status && !["error", "interrupted", "cancelled"].includes(m.replacement_status);
const problem = (m: Message) => !restored(m) && (m.subthread_status === "error" || m.subthread_status === "interrupted");
const finished = (m: Message) =>
  ["done", "cancelled", "interrupted", "error"].includes(m.subthread_status || "");

export function CollaborationCard(props: {
  message: () => TimelineMessage;
  selected?: (item: Message) => boolean;
  compact?: boolean;
  open: (item: Message) => void;
  tile?: (items: Message[]) => void;
  canTile?: () => boolean;
}) {
  const tasks = computed(() => props.message().assignments ?? [props.message()]);
  const caller = () => props.message().caller_alias;
  const done = computed(() => tasks().filter(finished).length);
  const issues = computed(() => tasks().filter(problem).length);
  const returned = computed(() => tasks().filter((m) =>
    (m.subthread_status === "done" && !m.task_no_answer) || m.replacement_status === "done").length);
  const clock = activityClock(() => tasks().some((task) => !!task.task_activity_at && !finished(task)));
  const hasWorking = computed(() => tasks().some((task) => task.subthread_status === "working"));
  const motion = motionInWindow();
  const liveNow = signal(Date.now());
  effect(() => {
    if (!motion.visible() || !hasWorking()) return;
    return onElapsedSecond((ts) => liveNow.set(ts));
  });
  const settled = computed(() => tasks().every((m) =>
    m.subthread_status === "done" && (!m.task_verdict || m.task_verdict === "pass" || m.task_forwarded)));
  const attention = computed(() => tasks()
    .filter((m) => problem(m) || m.subthread_status === "waiting_input" || m.subthread_status === "waiting_approval")
    .map((m) => m.id + ":" + m.subthread_status).join(","));
  // A late question or failure must surface even if the running group was folded earlier.
  const collapsed = signal<{ folded: boolean; seen: string } | undefined>(undefined);
  const folded = computed(() => {
    const state = collapsed();
    if (state) return state.folded && (!attention() || state.seen === attention());
    return settled() && tasks().length > 3 && !tasks().some((m) => props.selected?.(m));
  });
  return (
    <View class={props.compact ? "" : "pl-[48px]"}>
      <View
        style={continuousSurface(14)}
        class={`w-full border border-border/80 overflow-hidden ${settled() ? "bg-muted/40" : "bg-card"}`}
      >
        {props.message().run_id ? (
          <View class={`flex-row items-center pl-3 pr-2 py-1 gap-1.5 ${settled() ? "" : "bg-muted/65"}`}>
            <View
              role="button"
              accessibilityLabel={word(folded() ? "expand" : "minimize")}
              accessibilityState={{expanded: !folded()}}
              onPress={() => collapsed.set({ folded: !folded(), seen: attention() })}
              class="flex-1 min-w-0 flex-row items-center h-7 gap-2"
            >
              <Icon name={folded() ? "chevron-right" : "chevron-down"} size={12} tone="muted" />
              {folded() && !props.compact ? (
                <View class="flex-row items-center gap-0.5">
                  <Each of={tasks().slice(0, 3)} key={(m) => m.id}>
                    {(item) => <Avatar color={() => item().avatar_color} glyph={() => item().avatar_glyph}
                      seedHint={() => item().author_name} size={19} animate={false} />}
                  </Each>
                </View>
              ) : null}
              <Text class="text-xs font-medium text-foreground">
                {issues() || done() > returned()
                  ? word("returnedCount") + " " + returned() + "/" + tasks().length
                  : word("progress") + " " + done() + "/" + tasks().length}
              </Text>
              {issues() ? (
                <Text class="text-xs font-medium text-destructive">
                  {word("resultFailed")} {issues()}
                </Text>
              ) : null}
              {caller() && (!props.compact || !issues()) ? (
                <Text class="flex-1 text-xs text-muted-foreground line-clamp-1">
                  {word("lead")} · {caller()}
                </Text>
              ) : null}
            </View>
            {props.canTile?.() && props.tile ? (
              <View
                role="button"
                accessibilityLabel={word("taskTiles")}
                onPress={() => props.tile?.(tasks())}
                style={continuousSurface(8)}
                class="px-2 h-7 flex-row items-center gap-1.5 hover:bg-foreground/5 active:bg-accent"
              >
                <Icon name="columns" size={14} tone="muted" />
                <Text class="text-xs font-medium text-foreground">{word("tiles")}</Text>
              </View>
            ) : null}
          </View>
        ) : null}
        {!folded() && tasks().length > 1 && done() < tasks().length ? (
          <View class="flex-row gap-0.5">
            <Each of={tasks()} key={(m) => m.id}>
              {(task) => (
                <View class={`flex-1 h-0.5 ${task().task_forwarded ? "bg-slate-300" : task().task_verdict === "revise" ? "bg-amber-500" : statusDotClass(task().replacement_status || task().subthread_status)}`} />
              )}
            </Each>
          </View>
        ) : null}
        {!folded() ? (
          <Each of={tasks()} key={(m) => m.id}>
            {(item) => {
              const needsAnswer = () => item().subthread_status === "waiting_input";
              const branch = () => !item().run_id;
              const issue = () => problem(item());
              const preview = () => cardPreview(item());
              const telemetry = () =>
                branch() ? { elapsed: "", summary: "" } : formatTaskCardTelemetry(item(), liveNow(), locale() === "en");
              const quiet = () => {
                const m = item();
                return m.task_activity === "queued" || m.task_activity === "stopping"
                  ? 0 : quietMinutes(m.subthread_status, m.task_activity_at, clock());
              };
              const note = () => {
                const m = item();
                if (quiet()) return quietLabel(quiet());
                if (m.prior_alias) return m.prior_alias + " → " + m.author_name;
                if (m.task_recoveries && problem(m)) return eventLabel("retry") + " × " + m.task_recoveries;
                return "";
              };
              const status = () => {
                const m = item();
                if (branch()) return word("openChat");
                if (restored(m)) return eventLabel(m.replacement_status === "done" ? "recovered" : "recovering");
                if (m.task_no_answer) return word("noOpinion");
                if (m.task_retry_of && m.subthread_status === "done") return eventLabel("retryDone");
                if (m.task_recoveries && !m.task_phase && m.subthread_status === "done") return eventLabel("reconnected");
                if (needsAnswer()) return word("reply");
                if (m.subthread_status === "working") {
                  if (m.task_activity === "retry") return eventLabel("reconnecting");
                  if (m.task_activity === "queued" || m.task_activity === "stopping") return eventLabel(m.task_activity);
                  if (m.task_phase === "review") return eventLabel("inReview");
                  if (m.task_phase === "revision") return eventLabel("inRevision");
                }
                if (!finished(m) && m.subthread_status === "working" && m.task_activity &&
                    ["writing", "thinking", "handoff_pending"].includes(m.task_activity)) return eventLabel(m.task_activity);
                const cause = m.subthread_status === "error" ? m.task_issue || legacyIssue(m.content) : undefined;
                return verdictLabel(m.task_verdict, m.subthread_status, m.task_round, m.task_forwarded, cause);
              };
              const warm = () => needsAnswer() || !!quiet() || (item().task_verdict === "revise" && !item().task_forwarded);
              const ordinary = () => !branch() && !item().task_no_answer && item().subthread_status === "done" && !item().task_verdict && !item().task_retry_of && !item().task_recoveries && !item().task_forwarded && !restored(item());
              const success = () => item().task_verdict === "pass" || item().replacement_status === "done" || ((!!item().task_retry_of || !!item().task_recoveries) && item().subthread_status === "done");
              return (
                <View
                  role="button"
                  accessibilityLabel={cardTitle(item())}
                  accessibilityDescription={item().author_name + " · " + status()}
                  tooltip={hint(() => [cardTitle(item()) + " · " + item().author_name + " · " + status(), telemetry().summary].filter(Boolean).join("\n"))}
                  onPress={() => props.open(item())}
                  class={`flex-row items-center ${props.compact ? "px-2.5 py-2 gap-2" : "px-3.5 py-2.5 gap-2.5"} hover:bg-foreground/5 active:bg-foreground/10 ${branch() ? "" : "border-t border-border/60"} ${
                    needsAnswer()
                      ? "bg-amber-500/10"
                      : issue()
                        ? props.selected?.(item())
                          ? "bg-destructive/10"
                          : "bg-destructive/5"
                        : props.selected?.(item())
                          ? "bg-accent"
                          : ""
                  }`}
                >
                  <Avatar
                    color={() => item().avatar_color}
                    glyph={() => item().avatar_glyph}
                    seedHint={() => item().author_name}
                    size={props.compact ? 26 : 30}
                    mood={() => (item().subthread_status === "working" ? "thinking" : "idle")}
                  />
                  <View class="flex-1 min-w-0 gap-0.5">
                    <View class="flex-row items-center gap-2">
                      <Text class="shrink text-[13px] font-medium text-foreground line-clamp-1">
                        {cardTitle(item())}
                      </Text>
                      {!props.compact && !branch() && cardTitle(item()) !== item().author_name ? (
                        <Text class="shrink text-xs text-muted-foreground line-clamp-1">
                          {item().author_name}
                        </Text>
                      ) : null}
                      {!props.compact && !branch() && engineShortBadge(item().engine) ? (
                        <View
                          style={continuousSurface(5)}
                          class={`shrink-0 px-1.5 py-0.5 ${isDirectApiEngine(item().engine) ? "bg-amber-500/12" : "bg-foreground/6"}`}
                        >
                          <Text
                            class={`text-[10px] font-medium ${isDirectApiEngine(item().engine) ? "text-amber-600" : "text-muted-foreground"}`}
                          >
                            {engineShortBadge(item().engine)}
                          </Text>
                        </View>
                      ) : null}
                    </View>
                    {note() ? (
                      <Text class={`text-xs line-clamp-1 ${quiet() ? "text-amber-600" : "text-sky-600"}`}>{note()}</Text>
                    ) : null}
                    {preview() ? (
                      <Text
                        class={`text-xs ${issue() ? "text-destructive line-clamp-2" : needsAnswer() ? "text-foreground line-clamp-2" : "text-muted-foreground line-clamp-1"}`}
                      >
                        {preview()}
                      </Text>
                    ) : null}
                    {telemetry().summary && (item().subthread_status === "working" || !preview()) ? (
                      <Text class="text-xs font-mono text-foreground/75 line-clamp-1">
                        {telemetry().summary}
                      </Text>
                    ) : null}
                  </View>
                  <View class="shrink-0 flex-row items-center gap-1.5">
                    {ordinary() ? (
                      <>
                        {telemetry().elapsed ? (
                          <Text class="text-xs font-mono text-muted-foreground">{telemetry().elapsed}</Text>
                        ) : null}
                        <Icon name="check" size={15} tone="emerald" strokeWidth={2.1} />
                      </>
                    ) : (
                      <>
                        {!branch() ? (
                          <View class={`w-1.5 h-1.5 rounded-full ${item().task_forwarded ? "bg-slate-300" : warm() ? "bg-amber-500" : statusDotClass(item().replacement_status || item().subthread_status)}`} />
                        ) : null}
                        <Text class={`text-xs font-medium ${issue() ? "text-destructive" : warm() ? "text-amber-600" : success() ? "text-emerald-600" : "text-muted-foreground"}`}>
                          {status()}
                        </Text>
                        {telemetry().elapsed && !needsAnswer() && !issue() ? (
                          <Text class="text-xs font-mono font-medium text-foreground/85">
                            {telemetry().elapsed}
                          </Text>
                        ) : null}
                      </>
                    )}
                    <Icon name="chevron-right" size={13} tone="muted" />
                  </View>
                </View>
              );
            }}
          </Each>
        ) : null}
      </View>
    </View>
  );
}
