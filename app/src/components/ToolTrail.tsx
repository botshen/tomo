import { ExecutionDetails } from "./ExecutionDetails";
import { computed, signal, Text, View } from "nsh";
import type { Message } from "../types";
import { usageDetails } from "../usage";
import { local, locale } from "../i18n";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { toolTrail } from "../ui/toolTrail";

export function ToolTrail(props: {
  message: () => Message;
  onInspectDiff?: (file?: string) => void;
}) {
  const rows = computed(() => toolTrail.read(props.message()));
  const total = computed(() => props.message().usage?.tool_calls ?? 0);
  const live = computed(() => props.message().status === "streaming");
  const open = signal(false);
  const visible = computed(() => open() ? rows() : live() ? rows().slice(-3) : []);
  const label = () => total() ? local("工具调用 " + total() + " 次", total() + " tool calls")
    : local("最近操作", "Recent activity");
  const hasTrace = computed(() => !!props.message().trace);
  const hasFallback = computed(() => !hasTrace() && (rows().length > 0 || total() > 0));
  return (
    <>{hasTrace() ? <ExecutionDetails message={props.message} onInspectDiff={props.onInspectDiff} /> : hasFallback() ? <View class="gap-1 min-w-0 max-w-[640px]">
      <View role="button" accessibilityLabel={rows().length ? local("查看执行记录", "Show activity") : local("查看调用统计", "Show usage")}
        accessibilityState={{ expanded: open() }}
        onPress={() => open.update(v => !v)}
        style={continuousSurface(8)}
        class="self-start max-w-full flex-row items-center gap-1.5 -ml-1.5 px-1.5 py-1 hover:bg-muted/70 active:bg-accent">
        <Icon name={rows().length ? "history" : "terminal"} size={13} tone="muted" />
        <Text class="text-xs font-medium text-muted-foreground">{label()}</Text>
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>
      {open() && !rows().length ? (
        <View class="ml-[5px] pl-3.5 pr-1 py-1 border-l border-border/75 gap-1 min-w-0">
          <Text class="text-xs text-muted-foreground">{local("旧消息只保存了统计，无法还原逐条操作。", "Only usage totals were saved for this older message.")}</Text>
          <Text class="text-xs font-mono text-muted-foreground">{props.message().usage ? usageDetails(props.message().usage!, locale() === "en") : ""}</Text>
        </View>
      ) : null}
      {visible().length ? (
        <View class="ml-[5px] pl-3.5 pr-1 py-1 border-l border-border/75 gap-1 min-w-0">
          {open() ? <Text class="text-[11px] text-muted-foreground pb-0.5">{local("本窗口最近收到的操作", "Recent activity observed in this window")}</Text> : null}
          <Each of={visible()} key={(_, i) => String(i)}>
            {(row) => (
              <View class="flex-row items-center gap-2 py-0.5 min-w-0">
                <Icon name="terminal" size={11} tone="muted" />
                <Text class="text-xs text-foreground/90 flex-1 min-w-0 line-clamp-1">{row().title}</Text>
                <Text class="shrink-0 text-[10px] font-mono text-muted-foreground/70">{row().at}</Text>
              </View>
            )}
          </Each>
        </View>
      ) : null}
    </View> : null}</>
  );
}
