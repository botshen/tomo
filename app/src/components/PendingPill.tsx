import { computed, effect, signal, Text, View } from "nsh";
import { stageLabel } from "../activity";
import { locale } from "../i18n";
import type { Message } from "../types";
import { motionInWindow, onElapsedSecond, pendingDot } from "../ui/motion";
import { describeLiveActivity, formatToolDuration } from "../ui/toolTrail";

interface PendingPillProps {
  stage: () => string;
  createdAt: () => string;
}

export function PendingPill(props: PendingPillProps) {
  const motion = motionInWindow();
  const sec = signal(0);
  const opacity = (index: number) => pendingDot(index, sec(), motion.active());

  effect(() => {
    if (!motion.visible()) return;
    const start = Date.parse(props.createdAt());
    if (!Number.isFinite(start)) {
      sec.set(0);
      return;
    }
    return onElapsedSecond(now => sec.set(Math.max(0, Math.floor((now - start) / 1000))));
  });

  return (
    <View class="flex-row items-center gap-2 py-0.5">
      <View class="flex-row items-center gap-1">
        <View style={{ opacity: opacity(0) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
        <View style={{ opacity: opacity(1) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
        <View style={{ opacity: opacity(2) }} class="w-1.5 h-1.5 rounded-full bg-foreground" />
      </View>
      <Text class="text-xs text-muted-foreground">
        {stageLabel(props.stage())}
        {sec() ? ` · ${sec()}s` : ""}
      </Text>
    </View>
  );
}

/**
 * Shown below partially-streamed replies to reflect the true live activity
 * (active command/tool with its own timer, thinking pass, retry, or writing).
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

  const dotColor = () => {
    switch (activity().kind) {
      case "tool":
        return "bg-sky-500";
      case "thinking":
        return "bg-amber-500";
      case "connecting":
        return "bg-muted-foreground";
      default:
        return "bg-indigo-500";
    }
  };

  const dotOpacity = () => pendingDot(0, Math.floor(now() / 1000), motion.active());

  return (
    <View class="flex-row items-center gap-1.5 py-0.5 min-w-0">
      <View style={{ opacity: dotOpacity() }} class={`shrink-0 w-1.5 h-1.5 rounded-full ${dotColor()}`} />
      <Text class="shrink text-[11px] font-medium text-muted-foreground line-clamp-1">
        {activity().label}
      </Text>
      {elapsed() ? (
        <Text class="shrink-0 text-[11px] font-mono text-muted-foreground/80">
          · {elapsed()}
        </Text>
      ) : null}
    </View>
  );
}
