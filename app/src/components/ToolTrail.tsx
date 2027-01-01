import { ExecutionDetails } from "./ExecutionDetails";
import { computed, signal, Text, View } from "nsh";
import type { Message } from "../types";
import { usageDetails } from "../usage";
import { local } from "../i18n";
import { Icon } from "../ui/Icon";
import { toolTrail } from "../ui/toolTrail";

export function ToolTrail(props: { message: () => Message }) {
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
    <>{hasTrace() ? <ExecutionDetails message={props.message} /> : hasFallback() ? <View class="gap-1 min-w-0">
      <View role="button" accessibilityLabel={rows().length ? local("查看执行记录", "Show activity") : local("查看调用统计", "Show usage")}
        onPress={() => open.update(v => !v)}
        class="self-start flex-row items-center gap-1.5 py-0.5 rounded-md hover:bg-muted">
        <Icon name={rows().length ? "history" : "terminal"} size={13} tone="muted" />
        <Text class="text-xs text-muted-foreground">{label()}</Text>
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>
      {open() && !rows().length ? (
        <View class="ml-1.5 pl-3 border-l border-border gap-1">
          <Text class="text-xs text-muted-foreground">{local("旧消息只保存了统计，无法还原逐条操作。", "Only usage totals were saved for this older message.")}</Text>
          <Text class="text-xs text-muted-foreground">{props.message().usage ? usageDetails(props.message().usage!) : ""}</Text>
        </View>
      ) : null}
      {visible().length ? (
        <View class="ml-1.5 pl-3 border-l border-border gap-1">
          {open() ? <Text class="text-xs text-muted-foreground">{local("本窗口最近收到的操作", "Recent activity observed in this window")}</Text> : null}
          <Each of={visible()} key={(_, i) => String(i)}>
            {(row) => (
              <View class="flex-row items-center gap-2 min-w-0">
                <Text class="text-xs text-muted-foreground">{row().at}</Text>
                <Text class="text-xs text-foreground shrink line-clamp-1">{row().title}</Text>
              </View>
            )}
          </Each>
        </View>
      ) : null}
    </View> : null}</>
  );
}
