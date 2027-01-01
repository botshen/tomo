import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Icon } from "../ui/Icon";
import { activityClock, progressLabel } from "../activity";
import { fetchContext, stopRun } from "../api";
import { countLabel, statusDotClass, statusLabel, word } from "../collabText";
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

export function RunControls(props: {
  run: () => RunSummary | undefined;
  onError: (e: string) => void;
  compact?: boolean;
  messages?: () => Message[];
  actionsOnly?: boolean;
  onOpenTasks?: () => void;
  onReview?: () => void;
}) {
  const run = props.run;
  const stopping = signal(false);
  const confirming = signal("");
  let timer: ReturnType<typeof setTimeout> | undefined;
  effect(() => () => clearTimeout(timer));
  const stop = async () => {
    const r = run();
    if (!r || r.status === "stopping" || stopping()) return;
    if (r.remaining && confirming() !== r.id) {
      confirming.set(r.id);
      clearTimeout(timer);
      timer = setTimeout(() => confirming.set(""), 3500);
      return;
    }
    stopping.set(true);
    try {
      await stopRun(r.id);
    } catch (e) {
      props.onError(String(e));
    } finally {
      stopping.set(false);
      confirming.set("");
    }
  };
  const stopLabel = () =>
    confirming() && confirming() === run()?.id
      ? word("stopConfirm")
      : run()?.remaining
        ? word("stopTree")
        : word("stop");
  const showQuestion = () => {
    const r = run();
    if (!r?.question || props.actionsOnly) return false;
    return !props.messages?.().some((msg) =>
      msg.run_id === r.id && msg.step === r.step && msg.author_kind === "bot" &&
      msg.content.includes(r.question!));
  };
  const clock = activityClock(() => run()?.status === "running");
  const progress = () => {
    const r = run();
    if (!r) return "";
    const fraction = r.total ? ` · ${r.total - (r.remaining ?? 0)}/${r.total}` : "";
    const label =
      r.status === "waiting_dependencies" && r.awaiting_peer
        ? word("peerWaiting") + " · " + (r.peer_label ?? r.awaiting_peer)
        : r.status === "waiting_children" && r.job_count && r.job_count === r.total
          ? word("waitingJobs")
          : progressLabel(r, clock());
    return label + fraction + (r.pending ? ` · ${word("queuedNote")} ${r.pending}` : "");
  };
  return (
    <View class="gap-1.5">
      <View class="flex-row items-center gap-2">
        {!props.actionsOnly ? (
          <View
            class="flex-1 min-w-0 flex-row gap-1.5 items-center"
            role={props.onOpenTasks ? "button" : undefined}
            onPress={props.onOpenTasks}
          >
            <View class={`w-2 h-2 rounded-full ${statusDotClass(run()?.question ? "waiting_input" : run()?.status)}`} />
            {!props.compact ? (
              <Text class="text-xs font-semibold text-foreground line-clamp-1 max-w-[45%]">
                {run()?.alias ?? ""}
              </Text>
            ) : null}
            <Text class="flex-1 min-w-0 text-xs text-muted-foreground line-clamp-1">{progress()}</Text>
          </View>
        ) : null}
        {run()?.approval_count && props.onReview ? (
          <View
            role="button"
            accessibilityLabel={word("reviewCommand")}
            onPress={props.onReview}
            class="h-7 rounded-lg px-2 justify-center bg-amber-500/20 active:bg-amber-500/30"
          >
            <Text class="text-xs font-semibold text-foreground">
              {word("reviewCommand")} · {run()?.approval_count}
            </Text>
          </View>
        ) : null}
        <View
          role="button"
          accessibilityLabel={stopLabel()}
          onPress={() => void stop()}
          class="h-6 rounded-lg px-2 flex-row gap-1.5 items-center active:bg-destructive/10"
        >
          <View class="w-2 h-2 rounded-sm bg-destructive" />
          <Text class="text-xs font-medium text-destructive">{stopLabel()}</Text>
        </View>
      </View>
      {showQuestion() ? (
        <Text class="text-sm font-medium text-foreground line-clamp-3">{run()?.question}</Text>
      ) : !props.compact && !run()?.question && (run()?.progress || run()?.total || run()?.prior_alias) ? (
        <Text class="text-xs text-muted-foreground pl-4 line-clamp-1">
          {run()?.progress || run()?.title}
        </Text>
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
