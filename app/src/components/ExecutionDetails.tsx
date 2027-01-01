import { computed, signal, Text, View } from "nsh";
import { local } from "../i18n";
import type { Message } from "../types";
import type { RequestTrace, ToolRecord } from "../ui/toolTrail";
import { Icon } from "../ui/Icon";
import { issueLabel } from "../activity";

function elapsed(ms: number) {
  return ms < 1000 ? ms + " ms" : (ms / 1000).toFixed(1) + " s";
}

function phase(r: RequestTrace) {
  switch (r.phase) {
    case "connect": return local("建立连接", "Connecting");
    case "sent": return local("请求已发出，等待响应头", "Sent, awaiting headers");
    case "headers": return local("已收到响应头，尚无模型输出", "Headers received, no model output");
    case "output": return local("已收到模型活动", "Model activity received");
    default: return local("等待引擎响应", "Waiting for engine");
  }
}

function diagnostic(r: RequestTrace) {
  const detail = [local("尝试 ", "Attempt ") + r.attempt + " · " + local("第 ", "Round ") + r.round + local(" 轮", ""),
    r.started.slice(11, 19), r.engine, r.model, r.gateway, r.status && "HTTP " + r.status].filter(Boolean);
  const times = [
    r.sent_ms != null && local("发出 ", "Sent ") + elapsed(r.sent_ms),
    r.headers_ms != null && local("响应头 ", "Headers ") + elapsed(r.headers_ms),
    r.first_ms != null && local("首次活动 ", "First activity ") + elapsed(r.first_ms),
    r.elapsed_ms != null && local("耗时 ", "Elapsed ") + elapsed(r.elapsed_ms),
  ].filter(Boolean);
  const reason = r.issue === "idle_timeout" ? local("连续 5 分钟无新输出或工具活动", "No output or tools for 5 min")
    : r.issue === "step_limit" ? local("达到 30 分钟执行上限", "30 min limit")
    : r.issue === "limit" ? local("达到执行上限", "Execution limit")
    : r.issue ? issueLabel(r.issue) || local("请求异常", "Request failed") : "";
  return [detail.join(" · "), times.join(" · "), [phase(r), reason].filter(Boolean).join(" · ")].filter(Boolean).join("\n");
}

function toolLine(t: ToolRecord) {
  const status = t.state === "completed" ? local("已完成", "Completed") :
    t.state === "failed" ? local("失败", "Failed") :
    t.state === "running" ? local("执行中", "Running") :
    t.state === "cancelled" ? local("已取消", "Cancelled") : local("未返回状态", "No status");
  return [t.started.slice(11,19), t.name || local("工具", "Tool"), t.target, status,
    t.elapsed_ms != null && elapsed(t.elapsed_ms),
    t.exit_code != null && local("退出码 ", "Exit ") + t.exit_code,
    t.result_bytes != null && local("结果 ", "Result ") + t.result_bytes + " B",
  ].filter(Boolean).join(" · ");
}

const pageSize = 8;
export function ExecutionDetails(props: { message: () => Message }) {
  const trace = computed(() => props.message().trace);
  const tools = computed(() => trace()?.tools ?? []);
  const requests = computed(() => trace()?.requests ?? []);
  const last = computed(() => requests()[requests().length - 1]);
  const live = computed(() => ["waiting","streaming"].includes(props.message().status));
  const open = signal(false);
  const page = signal(0);
  const older = () => (page() + 1) * pageSize < tools().length;
  const rows = computed(() => {
    if (!open()) return live() ? tools().slice(-3) : [];
    const end = Math.max(0, tools().length - page() * pageSize);
    return tools().slice(Math.max(0,end - pageSize),end);
  });
  const total = computed(() => props.message().usage?.tool_calls ?? (tools().length + (trace()?.dropped ?? 0)));
  const label = () => total() ? local("工具调用 " + total() + " 次", total() + " tool calls") : local("请求详情", "Request details");
  return (
    <View class="gap-1 min-w-0">
      <View role="button" accessibilityLabel={local("查看执行记录", "Show activity")}
        onPress={() => { page.set(0); open.update(v => !v); }}
        class="self-start flex-row items-center gap-1.5 py-0.5 rounded-md hover:bg-muted">
        <Icon name="history" size={13} tone="muted" />
        <Text class="text-xs text-muted-foreground">{label()}</Text>
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>
      {last()?.issue === "idle_timeout" ? (
        <Text class="text-xs text-destructive">{local("连续 5 分钟无活动 · ", "Idle for 5 min · ") + phase(last())}</Text>
      ) : null}
      {open() || rows().length ? (
        <View class="ml-1.5 pl-3 border-l border-border gap-1.5">
          {open() && (trace()?.dropped ?? 0) > 0 ? <Text class="text-xs text-muted-foreground">{local("只保留最近 512 条操作", "Latest 512 actions retained")}</Text> : null}
          {open() && tools().length > pageSize ? (
            <View class="flex-row items-center gap-3">
              {older() ? <View role="button" onPress={() => page.update(n => n+1)}><Text class="text-xs text-muted-foreground">{local("更早", "Older")}</Text></View> : null}
              <Text class="text-xs text-muted-foreground">{page()+1} / {Math.ceil(tools().length/pageSize)}</Text>
              {page() > 0 ? <View role="button" onPress={() => page.update(n => n-1)}><Text class="text-xs text-muted-foreground">{local("更新", "Newer")}</Text></View> : null}
            </View>
          ) : null}
          <Each of={rows()} key={row => row.id}>
            {(row) => <Text class={row().state === "failed" ? "text-xs text-destructive" : "text-xs text-foreground"}>{toolLine(row())}</Text>}
          </Each>
          {open() && requests().length ? (
            <View class="gap-2 p-2 rounded-lg bg-muted/50">
              <Text class="text-xs font-medium text-foreground">{local("请求诊断", "Request diagnostics")}</Text>
              <Each of={requests()} key={r => r.attempt + "/" + r.round}>
                {(r) => <Text class="text-xs text-muted-foreground">{diagnostic(r())}</Text>}
              </Each>
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
