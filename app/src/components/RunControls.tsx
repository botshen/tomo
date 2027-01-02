import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Icon } from "../ui/Icon";
import { hint } from "../ui/Actions";
import { glassMainAction, isDarkAppearance } from "../ui/glass";
import { profileHint, defaultProfile, profileName, profiles } from "../budget";
import { fetchContext, stopRun, resolveBudget } from "../api";
import { shortTitle, stopScope } from "../collaboration";
import { local } from "../i18n";
import { countLabel, word } from "../collabText";
import type { ContextReference, Message, Room, RunSummary } from "../types";

export function ContextShelf(props: {
  room: () => Room | undefined;
  onSource: (roomId: string, messageId: string) => void;
}) {
  const expanded = signal(false);
  const refs = signal<ContextReference[]>([]);
  const error = signal("");
  const id = computed(() => props.room()?.id);
  effect(() => {
    const roomId = id();
    expanded.set(false);
    refs.set([]);
    error.set("");
    if (!roomId) return;
  });
  effect(() => {
    const roomId = id();
    if (!expanded() || !roomId) return;
    error.set("");
    let alive = true;
    void fetchContext(roomId)
      .then((items) => {
        if (alive) refs.set(items);
      })
      .catch((e) => {
        if (alive) error.set(String(e));
      });
    return () => {
      alive = false;
    };
  });
  return (
    <View class="shrink-0 border-b border-border/70 bg-muted/40">
      <View
        role="button"
        accessibilityLabel={word("refs")}
        onPress={() => expanded.update((v) => !v)}
        class="h-9 px-4 items-center flex-row gap-2 active:bg-accent"
      >
        <Icon name={expanded() ? "chevron-down" : "chevron-right"} size={13} tone="muted" />
        <Text class="text-xs font-semibold text-foreground">{word("refs")}</Text>
        <Text class="flex-1 text-xs text-muted-foreground line-clamp-1">
          {word(props.room()?.context_mode ?? "relevant")} · {countLabel(props.room()?.context_count ?? 0)}
        </Text>
        {props.room()?.delegated && !props.room()?.shared_tools && !props.room()?.copy_base ? (
          <Text class="text-xs text-muted-foreground">{word("readOnly")}</Text>
        ) : null}
      </View>
      {expanded() ? (
        <Scroll class="max-h-[196px] px-4 overflow-hidden" contentClass="gap-2.5 pb-3">
          {error() ? <Text class="text-xs text-destructive">{error()}</Text> : null}
          <Each of={refs()} key={(r) => r.message_id}>
            {(r) => (
              <View class="gap-1 py-1.5 border-t border-border/70">
                <View class="flex-row items-center justify-between">
                  <Text class="text-xs font-semibold text-foreground">{r().author}</Text>
                  <View
                    role="button"
                    onPress={() => props.onSource(r().room_id, r().message_id)}
                    accessibilityLabel={word("source")}
                    class="px-1.5 py-1 rounded-md flex-row items-center gap-1 hover:bg-accent active:bg-foreground/10"
                  >
                    <Text class="text-xs text-muted-foreground">{word("source")}</Text>
                    <Icon name="external" size={12} tone="muted" />
                  </View>
                </View>
                <Text class="text-xs text-foreground">{r().text}</Text>
              </View>
            )}
          </Each>
        </Scroll>
      ) : null}
    </View>
  );
}

type RunTarget = {
  run: () => RunSummary | undefined;
};

// Only actionable requests belong above the composer. Ongoing progress lives
// on the reply and in task history, with no additional clock or layout inset.
export function RunNotice(props: RunTarget & {
  messages: () => Message[];
  onReview: () => void;
}) {
  const pending = signal(false);
  const error = signal("");
  const adjusting = signal(false);
  const current = () => props.run()?.budget_profile || defaultProfile;
  effect(() => {
    props.run()?.budget_choice;
    adjusting.set(false);
    error.set("");
  });
  const decide = async (action: string) => {
    const r = props.run();
    if (!r?.budget_choice || pending()) return;
    pending.set(true);
    try { await resolveBudget(r.id, r.step, r.budget_choice, action); }
    catch (e) { error.set(String(e)); }
    finally { pending.set(false); }
  };
  const question = computed(() => {
    const r = props.run();
    if (!r?.question) return "";
    const prompt = r.question;
    return props.messages().some(msg =>
      msg.run_id === r.id && msg.step === r.step && msg.author_kind === "bot" &&
      msg.content.includes(prompt)) ? "" : prompt;
  });
  return (
    <>
      {props.run()?.budget_choice ? (
        <View class="gap-2 px-3 py-2 rounded-xl border border-border bg-card">
          <Text class="text-sm font-medium text-foreground">{props.run()?.question}</Text>
          <Text class="text-xs text-muted-foreground">{local("追加额度可能增加费用", "Extra work may incur charges")} · {profileHint(current())}</Text>
          <View class="flex-row flex-wrap gap-2">
            <View role="button" onPress={() => void decide(current())} class="rounded-lg bg-primary px-3 py-1.5">
              <Text class="text-xs font-medium text-primary-foreground">{local("追加预算并继续", "Extend and continue")}</Text>
            </View>
            <View role="button" onPress={() => adjusting.update(v => !v)} class="rounded-lg bg-muted px-3 py-1.5">
              <Text class="text-xs text-foreground">{local("调整预算", "Change budget")}</Text>
            </View>
            <View role="button" onPress={() => void decide("finish")} class="rounded-lg bg-muted px-3 py-1.5">
              <Text class="text-xs text-foreground">{local("结束并汇总", "Finish with results")}</Text>
            </View>
          </View>
          {adjusting() ? profiles.map(key => (
            <View role="button" class="rounded-lg bg-muted p-2" onPress={() => void decide(key)}>
              <Text class="text-xs text-foreground">{profileName(key)} · {profileHint(key)}</Text>
            </View>
          )) : null}
          {error() ? <Text class="text-xs text-destructive">{error()}</Text> : null}
        </View>
      ) : question() ? (
        <View class="self-start max-w-full bg-card border border-border rounded-xl px-3 py-2">
          <Text class="text-sm font-medium text-foreground line-clamp-3">{question()}</Text>
        </View>
      ) : null}
      <ReviewCommand run={props.run} onReview={props.onReview} />
    </>
  );
}

export function ReviewCommand(props: RunTarget & { onReview: () => void }) {
  return (
    <>
      {props.run()?.approval_count ? (
        <View
          role="button"
          accessibilityLabel={word("reviewCommand")}
          onPress={props.onReview}
          class="h-7 self-start rounded-lg px-2 justify-center bg-amber-500/20 active:bg-amber-500/30"
        >
          <Text class="text-xs font-semibold text-foreground">
            {word("reviewCommand")} · {props.run()?.approval_count}
          </Text>
        </View>
      ) : null}
    </>
  );
}

export function RunStopButton(props: RunTarget & {
  onError: (e: string) => void;
  variant: "main" | "pane" | "task";
  rooms: () => Room[];
  justSubmitted?: (id: string) => boolean;
}) {
  const run = props.run;
  const id = computed(() => run()?.id);
  const stopping = signal("");
  const confirming = signal("");
  let timer: ReturnType<typeof setTimeout> | undefined;
  effect(() => {
    id();
    confirming.set("");
    return () => clearTimeout(timer);
  });
  const busy = () => !id() || run()?.status === "stopping" || stopping() === id();
  const confirm = () => !!run()?.remaining && confirming() === id();
  const scope = computed(() => confirm() ? stopScope(run()!, props.rooms()) : undefined);
  const label = () => busy() ? word("stopping")
    : confirm() ? word("stopConfirm") : run()?.remaining ? word("stopTree") : word("stop");
  const description = () => {
    if (busy() || !run()?.remaining) return label();
    const list = scope()?.titles.slice(0, 3).map(title => shortTitle(title, 30));
    return [word("stopRelated"), ...(list || [])].join("\n");
  };
  const caption = () => {
    const n = scope()?.count;
    return n ? local(`确认停止 ${n} 项`, `Stop all ${n}?`) : label();
  };
  const stop = async () => {
    const r = run();
    if (!r || busy() || props.justSubmitted?.(r.room_id)) return;
    if (r.remaining && !confirm()) {
      confirming.set(r.id);
      clearTimeout(timer);
      timer = setTimeout(() => confirming.set(""), 3500);
      return;
    }
    clearTimeout(timer);
    confirming.set("");
    stopping.set(r.id);
    try {
      await stopRun(r.id);
    } catch (e) {
      if (id() === r.id) props.onError(String(e));
    } finally {
      if (stopping() === r.id) stopping.set("");
    }
  };
  const inTask = props.variant === "task";
  const size = props.variant === "main" ? "h-[34px] min-w-[34px]" : "h-8 min-w-8";
  return (
    <View
      role="button"
      accessibilityLabel={label()}
      accessibilityDescription={description()}
      accessibilityState={{ disabled: busy() }}
      tooltip={hint(description())}
      onPress={() => void stop()}
      style={inTask ? undefined : glassMainAction(isDarkAppearance(), busy(), "opaque")}
      class={inTask
        ? "h-6 rounded-lg px-2 flex-row gap-1.5 items-center active:bg-destructive/10"
        : `shrink-0 flex-row items-center justify-center ${size} ${confirm() ? "px-3 gap-1.5" : ""}`}
    >
      {inTask ? (
        <View class="w-2 h-2 rounded-sm bg-destructive" />
      ) : (
        <View class={`w-[12px] h-[12px] rounded-[3px] ${busy() ? "bg-muted-foreground" : "bg-primary-foreground"}`} />
      )}
      {inTask || confirm() ? (
        <Text class={`text-xs font-medium ${inTask ? "text-destructive" : "text-primary-foreground"}`}>{caption()}</Text>
      ) : null}
    </View>
  );
}

export function ProgressNote(props: { text: () => string; live: () => boolean }) {
  const expanded = signal(false);
  return (
    <View class="gap-1">
      {props.live() ? null : (
        <View
          role="button"
          accessibilityLabel={word("updates")}
          onPress={() => expanded.update((v) => !v)}
          class="self-start h-6 px-2 bg-muted rounded-md flex-row gap-1 items-center hover:bg-accent active:bg-foreground/10"
        >
          <Text class="text-xs text-muted-foreground">{word("updates")}</Text>
          <Icon name={expanded() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
        </View>
      )}
      {props.live() || expanded() ? <Text class="text-xs text-muted-foreground">{props.text()}</Text> : null}
    </View>
  );
}
