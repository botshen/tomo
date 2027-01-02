import { computed, effect, signal, Text, View } from "nsh";
import { stageLabel } from "../activity";
import { locale, tr } from "../i18n";
import type { Message } from "../types";
import { hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { motionInWindow, onElapsedSecond, pendingDot } from "../ui/motion";
import { describeLiveActivity, formatLiveMetrics, formatToolDuration, type LiveActivity } from "../ui/toolTrail";

function liveOutput(message: () => Message, activity: () => LiveActivity, now: () => number) {
  const paused = computed(() => activity().kind === "tool" || activity().kind === "connecting");
  const metrics = computed(() => formatLiveMetrics(message(), now(), paused()));
  const description = computed(() => {
    if (!metrics()) return "";
    if (paused()) return locale() === "en" ? "Estimated output so far. Speed pauses while waiting." : "已输出的估算量。等待响应或工具执行时暂停测速。";
    return locale() === "en" ? "Estimated total output and rate over the last 3 seconds. Speed appears after 2 seconds." : "累计输出量和近 3 秒的估算速度。采样满 2 秒后显示速度。";
  });
  return { metrics, description };
}

interface PendingPillProps {
  message: () => Message;
}

export function PendingPill(props: PendingPillProps) {
  const motion = motionInWindow();
  const now = signal(Date.now());
  const activity = computed(() => describeLiveActivity(props.message(), locale() === "en", stageLabel));
  const sec = computed(() => {
    const start = Date.parse(activity().since ?? props.message().created_at);
    if (!Number.isFinite(start)) return 0;
    return Math.max(0, Math.floor((now() - start) / 1000));
  });
  const { metrics, description } = liveOutput(props.message, activity, now);
  const opacity = (index: number) => pendingDot(index, sec(), motion.active());

  effect(() => {
    if (!motion.visible()) return;
    return onElapsedSecond((ts) => now.set(ts));
  });

  const summary = computed(() => {
    const rawStage = (activity().kind === "tool" ? activity().label : stageLabel(props.message().stage || tr().waitingDefault))
      .replace(/\.{2,}…|…\.{2,}|\.{4,}/g, "…")
      .replace(/\s+File\s+(?:\.\.\/)+[^\s…]*\//g, " ");
    const parts = [rawStage];
    const s = sec();
    if (s) parts.push(`${s}s`);
    const m = metrics();
    if (m) parts.push(m);
    return parts.join(" · ");
  });

  return (
    <View
      tooltip={description() ? hint(description()) : undefined}
      style={continuousSurface(9)}
      class="self-start max-w-full flex-row items-center gap-2 px-2.5 py-1 bg-muted/65 border border-border/75 min-w-0"
    >
      <View class="shrink-0 flex-row items-center gap-1">
        <View style={{ opacity: opacity(0) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
        <View style={{ opacity: opacity(1) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
        <View style={{ opacity: opacity(2) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
      </View>
      <Text class="shrink text-[13px] font-medium text-foreground/90 line-clamp-1">
        {summary()}
      </Text>
    </View>
  );
}

/**
 * Shown below partially-streamed replies to reflect the true live activity
 * (active command/tool with its own timer, thinking pass, retry, or writing)
 * along with live token count and tok/s throughput.
 */
export function LiveActivityBar(props: { message: () => Message }) {
  const motion = motionInWindow();
  const now = signal(Date.now());
  const activity = computed(() =>
    describeLiveActivity(props.message(), locale() === "en", stageLabel),
  );

  effect(() => {
    if (!motion.visible()) return;
    return onElapsedSecond((ts) => now.set(ts));
  });

  const elapsed = computed(() => {
    const start = Date.parse(activity().since ?? "");
    if (!Number.isFinite(start)) return "";
    const ms = Math.max(0, now() - start);
    return ms >= 1000 ? formatToolDuration(ms) : "";
  });

  const { metrics, description } = liveOutput(props.message, activity, now);

  const dotColor = () => {
    switch (activity().kind) {
      case "tool":
        return "bg-sky-500";
      case "thinking":
        return "bg-amber-500";
      case "connecting":
        return "bg-foreground/70";
      default:
        return "bg-indigo-500";
    }
  };

  const dotOpacity = () => pendingDot(0, Math.floor(now() / 1000), motion.active());

  return (
    <View
      tooltip={description() ? hint(description()) : undefined}
      style={continuousSurface(9)}
      class="self-start max-w-full flex-row items-center gap-2 px-2.5 py-1 bg-muted/70 border border-border/80 min-w-0"
    >
      <View style={{ opacity: dotOpacity() }} class={`shrink-0 w-[7px] h-[7px] rounded-full ${dotColor()}`} />
      <Text class="shrink text-[12.5px] font-medium text-foreground line-clamp-1">
        {activity().label}
      </Text>
      {elapsed() ? (
        <Text class="shrink-0 text-[12.5px] font-mono font-semibold text-foreground/90">
          · {elapsed()}
        </Text>
      ) : null}
      {metrics() ? (
        <Text class="shrink-0 text-[12.5px] font-mono font-medium text-foreground/80">
          · {metrics()}
        </Text>
      ) : null}
    </View>
  );
}
