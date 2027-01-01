import { effect, signal, Text, View } from "nsh";
import { stageLabel } from "../activity";
import { motionInWindow, onElapsedSecond, pendingDot } from "../ui/motion";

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
