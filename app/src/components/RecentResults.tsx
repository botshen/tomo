import { computed, effect, signal, Text, View } from "nsh";
import { fetchOutcomes } from "../api";
import { plainPreview } from "../collaboration";
import { failureText, word, statusDotClass } from "../collabText";
import { eventLabel, resultLabel, resultStatus } from "../activity";
import type { Outcome, Room } from "../types";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";
import { RunAvatar } from "./Avatar";

const localTime = (iso: string) => {
  const when = new Date(iso);
  const two = (n: number) => String(n).padStart(2, "0");
  return Number.isFinite(when.getTime())
    ? two(when.getMonth() + 1) +
        "/" +
        two(when.getDate()) +
        " " +
        two(when.getHours()) +
        ":" +
        two(when.getMinutes())
    : "";
};

export function RecentResults(props: {
  revision: () => number;
  roomName: (id: string) => string;
  rooms: () => Room[];
  onOpen: (row: Outcome, details: boolean) => void;
  onSeen: (ids: string[]) => void;
}) {
  const rows = signal<Outcome[]>([]);
  const failedOnly = signal(false);
  const dirty = signal(0);
  const error = signal("");
  const loading = signal(true);
  const selection = computed(() => rows().filter((r) => !failedOnly() || r.failures > 0));
  effect(() => {
    dirty();
    props.revision();
    const failures = failedOnly();
    const controller = new AbortController();
    error.set("");
    loading.set(true);
    void fetchOutcomes(failures, controller.signal)
      .then((items) => {
        if (controller.signal.aborted) return;
        rows.set(items);
        props.onSeen(items.map((item) => item.id));
      })
      .catch((err) => {
        if (!controller.signal.aborted) error.set(String(err));
      })
      .finally(() => {
        if (!controller.signal.aborted) loading.set(false);
      });
    return () => controller.abort();
  });
  return (
    <View class="gap-2">
      <View class="flex-row items-center gap-3">
        <Text class="flex-1 text-xs text-muted-foreground">{word("outcomesHint")}</Text>
        <View
          role="button"
          accessibilityLabel={word("issuesOnly")}
          accessibilityState={{ selected: failedOnly() }}
          onPress={() => {
            rows.set([]);
            failedOnly.update((on) => !on);
          }}
          class={`rounded-lg h-7 flex-row items-center px-2.5 gap-2 ${failedOnly() ? "bg-amber-500/15" : "bg-muted"}`}
        >
          <View
            class={`w-3 h-3 items-center justify-center border rounded ${failedOnly() ? "bg-primary border-primary" : "bg-background border-border"}`}
          >
            {failedOnly() ? <Icon name="check" size={10} strokeWidth={2} tone="primary-foreground" /> : null}
          </View>
          <Text class="text-xs font-medium text-foreground">{word("issuesOnly")}</Text>
        </View>
      </View>
      {error() ? (
        <View class="flex-row gap-2 items-center">
          <Text class="flex-1 text-xs text-destructive">{error()}</Text>
          <View role="button" onPress={() => dirty.update((n) => n + 1)} class="rounded-lg px-3 py-1 bg-muted">
            <Text class="text-sm text-foreground">{word("retry")}</Text>
          </View>
        </View>
      ) : null}
      {!selection().length && !error() ? (
        <View class="items-center h-48 justify-center gap-2">
          <Icon name="history" size={24} tone="muted" />
          <Text class="text-[13px] text-muted-foreground">
            {word(loading() ? "outcomesLoading" : failedOnly() ? "noIssues" : "recentEmpty")}
          </Text>
        </View>
      ) : null}
      <Each of={selection()} key={(row) => row.id}>
        {(row) => (
          <View style={continuousSurface(14)} class="border border-border/75 p-3 gap-2">
            <View class="flex-row items-center gap-2">
              <RunAvatar rooms={props.rooms} run={row} size={26} />
              <Text class="shrink text-[13px] font-medium text-foreground max-w-[40%] line-clamp-1">
                {row().alias}
              </Text>
              <Text class="flex-1 text-xs text-muted-foreground line-clamp-1">
                {props.roomName(row().room_id)}
              </Text>
              <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(resultStatus(row()))}`} />
              <Text class="text-xs text-muted-foreground">
                {resultLabel(row())} · {localTime(row().finished_at)}
              </Text>
            </View>
            <Text class="text-[14px] font-semibold text-foreground line-clamp-2">
              {plainPreview(row().title)}
            </Text>
            {row().preview && (!row().resolution || row().status === "done") ? (
              <Text
                class={`text-[13px] line-clamp-3 ${row().status === "error" ? "text-destructive" : "text-muted-foreground"}`}
              >
                {plainPreview(row().status === "error" ? failureText(row().preview) : row().preview)}
              </Text>
            ) : null}
            <View class="flex-row items-center gap-2 flex-wrap">
              {row().tasks ? (
                <Text class="text-xs text-muted-foreground">
                  {word("worker")} {row().tasks}
                </Text>
              ) : null}
              {row().jobs ? (
                <Text class="text-xs text-muted-foreground">
                  {word("terminals")} {row().jobs}
                </Text>
              ) : null}
              {row().failures ? (
                <Text class="text-xs font-semibold text-destructive">
                  {word("resultFailed")} {row().failures}
                </Text>
              ) : null}
              {row().recovered && !row().resolution ? (
                <Text class="text-xs font-medium text-emerald-600">
                  {eventLabel("retryDone")} {row().recovered}
                </Text>
              ) : null}
              {row().recovering && !row().resolution ? (
                <Text class="text-xs font-medium text-sky-600">
                  {eventLabel("recovering")} {row().recovering}
                </Text>
              ) : null}
              {row().declined ? (
                <Text class="text-xs text-muted-foreground">
                  {word("declined")} {row().declined}
                </Text>
              ) : null}
              <View class="flex-1" />
              {row().message_id ? (
                <View
                  role="button"
                  accessibilityLabel={word("resultJump") + " " + row().title}
                  onPress={() => props.onOpen(row(), false)}
                  class="rounded-lg h-7 justify-center px-2 hover:bg-muted active:bg-accent"
                >
                  <Text class="text-xs font-medium text-muted-foreground">{word("resultJump")}</Text>
                </View>
              ) : null}
              <View
                role="button"
                accessibilityLabel={word("resultDetail") + " " + row().title}
                onPress={() => props.onOpen(row(), true)}
                class="rounded-lg h-7 flex-row items-center gap-1 px-2 bg-muted hover:bg-accent active:bg-foreground/10"
              >
                <Text class="text-xs font-medium text-foreground">{word("resultDetail")}</Text>
                <Icon name="chevron-right" size={12} tone="muted" />
              </View>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}
