import { computed, Text, View } from "nsh";
import { eventLabel, eventLine, eventTime, issueLabel } from "../activity";
import { statusDotClass, word } from "../collabText";
import type { RunEvent, RunRecord } from "../types";

// One compact reading order. A busy runner normally queues for only a few
// milliseconds, so leave the queue entry out when it adds no information.
export function meaningfulEvents(events: RunEvent[]) {
  return events.filter((e, i) => {
    const next = events[i + 1];
    if (e.kind === "queued" && next?.kind === "running" &&
        Date.parse(next.at) - Date.parse(e.at) < 2000) return false;
    if (e.kind === "update" && ["steered", "delivered", "restarted"].includes(next?.kind)) return false;
    if (e.kind === "failed_step" && next?.kind === "error") return false;
    return e.kind !== "done" || events[i - 1]?.kind !== "verified";
  });
}

type Proof = NonNullable<RunRecord["evidence"]>[number];

// Most source reviews cite several lines of the same file. Keep that file
// legible in the narrow panel and retain every checked quote on expansion.
export function evidenceRows(evidence: Proof[], expanded: boolean) {
  const rows: { proof: Proof; lines: number[] }[] = [];
  const grouped = new Map<string, number[]>();
  for (const proof of evidence) {
    if (!expanded && proof.path && proof.line) {
      let lines = grouped.get(proof.path);
      if (!lines) {
        lines = [];
        grouped.set(proof.path, lines);
        rows.push({ proof, lines });
      }
      if (!lines.includes(proof.line)) lines.push(proof.line);
    } else {
      rows.push({ proof, lines: proof.line ? [proof.line] : [] });
    }
  }
  return rows.map(({ proof, lines }) => ({
    ...proof,
    location: proof.path ? proof.path + ":" + lines.sort((a, b) => a - b).join(", ") : "",
  }));
}

export function TaskTrail(props: { run: () => RunRecord; expanded: () => boolean }) {
  const r = props.run;
  const events = computed(() => meaningfulEvents(r().events || []));
  const trail = computed(() => props.expanded() ? events() : []);
  const citations = computed(() => evidenceRows(r().evidence ?? [], props.expanded()));
  const accent = (event: RunEvent) => {
    const kind = event.kind;
    if (kind === "verified" && event.detail !== "pass") return event.detail === "revise" ? "bg-amber-500" : "bg-red-500";
    if (kind === "handoff" || kind === "checkpoint") return "bg-sky-500";
    if (kind === "retry" || kind === "revise" || kind === "failed_step") return "bg-amber-500";
    if (kind === "verified" || kind === "job_done") return "bg-emerald-500";
    return statusDotClass(kind);
  };
  return (
    <View class="gap-1.5">
      {r().prior_alias ? (
        <Text class="text-sky-600 text-xs font-medium line-clamp-2">{r().prior_alias} → {r().alias}</Text>
      ) : null}
      {r().replaced_by && !r().resolution ? (
        <Text class="text-xs text-muted-foreground">{eventLabel("previous")}</Text>
      ) : null}
      {r().issue && !r().resolution && (r().verdict || r().status !== "error" || !issueLabel(r().issue)) ? (
        <Text class="text-xs text-destructive font-medium">{eventLabel(r().issue!)}</Text>
      ) : null}
      {r().checkpoint && (!r().result || props.expanded()) ? (
        <View class="gap-1 border-l-2 border-sky-500/40 px-2 py-0.5">
          <Text class={`text-xs text-foreground ${props.expanded() ? "" : "line-clamp-3"}`}>
            {r().checkpoint?.summary}
          </Text>
          {r().checkpoint?.next && r().status !== "done" ? (
            <Text class="text-xs text-muted-foreground line-clamp-3">
              {word("nextStep")} · {r().checkpoint?.next}
            </Text>
          ) : null}
        </View>
      ) : null}
      {trail().length ? (
        <View class="gap-2.5 pt-2 border-t border-border/65">
          <Text class="text-xs font-semibold text-muted-foreground">{eventLabel("trail")}</Text>
          <Each of={trail()}>
            {(ev) => (
              <View class="flex-row items-start gap-2">
                <Text class="font-mono text-xs text-muted-foreground">{eventTime(ev().at)}</Text>
                <View class={`h-1.5 w-1.5 mt-1.5 rounded-full ${accent(ev())}`} />
                <Text class="text-xs text-foreground flex-1 min-w-0">
                  {ev().alias !== r().alias && ev().kind !== "handoff" ? ev().alias + " · " : ""}{eventLine(ev())}
                </Text>
              </View>
            )}
          </Each>
        </View>
      ) : null}
      {r().evidence?.length ? (
        <View class="gap-1.5 bg-muted/50 rounded-lg p-2">
          <Text class="text-xs font-medium text-muted-foreground">
            {eventLabel("evidenceTitle")} · {r().evidence!.length}
          </Text>
          <Each of={citations()}>
            {(proof) => (
              <View class="gap-0.5">
                <Text class={`text-xs font-mono text-foreground ${props.expanded() ? "" : "line-clamp-2"}`}>
                  {proof().path ? proof().location
                    : proof().job_id ? eventLabel("command") + " · " + proof().job_id
                    : "“" + proof().contains + "”"}
                </Text>
                {proof().path && (props.expanded() || r().evidence?.length === 1) ? (
                  <Text class={`text-xs text-muted-foreground font-mono ${props.expanded() ? "" : "line-clamp-2"}`}>{proof().contains}</Text>
                ) : null}
              </View>
            )}
          </Each>
        </View>
      ) : null}
    </View>
  );
}
