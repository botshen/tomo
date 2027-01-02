import { computed, effect, signal, Text, View } from "nsh";
import { local, locale } from "../i18n";
import type { Message } from "../types";
import { motionInWindow, onElapsedSecond } from "../ui/motion";
import {
  cleanToolTarget,
  foldToolRuns,
  formatByteSize,
  formatToolDuration,
  summarizeRunTargets,
  turnDurationLabel,
  type RequestTrace,
  type ToolRecord,
  type ToolRun,
} from "../ui/toolTrail";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { issueLabel } from "../activity";

function phase(r: RequestTrace) {
  switch (r.phase) {
    case "connect":
      return local("建立连接", "Connecting");
    case "sent":
      return local("请求已发出，等待响应头", "Sent, awaiting headers");
    case "headers":
      return local("已收到响应头，尚无模型输出", "Headers received, no output");
    case "output":
      return local("已收到模型活动", "Model activity received");
    default:
      return local("等待引擎响应", "Waiting for engine");
  }
}

function actionLabel(name: string): { label: string; tone: "neutral" | "accent" | "warn" } {
  const n = (name || "").replace(/^mcp__tomo__/, "").toLowerCase();
  if (n === "read" || n === "tomo_files" || n === "view" || n === "list" || n === "ls") {
    return { label: local("读取", "Read"), tone: "neutral" };
  }
  if (n === "grep" || n === "search" || n === "find" || n === "glob") {
    return { label: local("搜索", "Search"), tone: "neutral" };
  }
  if (n === "execute" || n === "bash" || n === "shell" || n === "tomo_terminal" || n === "run") {
    return { label: local("命令", "Run"), tone: "accent" };
  }
  if (n === "edit" || n === "write" || n === "patch" || n === "replace") {
    return { label: local("修改", "Edit"), tone: "warn" };
  }
  if (n === "tomo_delegate") return { label: local("委派", "Delegate"), tone: "accent" };
  if (n === "tomo_verify") return { label: local("复核", "Verify"), tone: "accent" };
  if (n === "tomo_checkpoint") return { label: local("快照", "Checkpoint"), tone: "neutral" };
  if (n === "tomo_send") return { label: local("消息", "Relay"), tone: "neutral" };
  if (n === "tomo_ask_user") return { label: local("询问", "Ask"), tone: "warn" };
  return { label: n.replace(/^tomo_/, "") || local("工具", "Tool"), tone: "neutral" };
}

function dotClass(state: string): string {
  switch (state) {
    case "completed":
      return "bg-emerald-500/85";
    case "failed":
      return "bg-destructive";
    case "running":
      return "bg-sky-500";
    default:
      return "bg-muted-foreground/45";
  }
}

function diagnosticMeta(r: RequestTrace) {
  const head = [
    local("第 ", "Attempt ") + r.attempt + local(" 次 · 第 ", " · Round ") + r.round + local(" 轮", ""),
    r.engine,
    r.model,
    r.gateway,
  ].filter(Boolean);
  const timings = [
    r.sent_ms != null && local("发出 ", "Sent ") + formatToolDuration(r.sent_ms),
    r.headers_ms != null && local("首包 ", "Headers ") + formatToolDuration(r.headers_ms),
    r.first_ms != null && local("首字 ", "First ") + formatToolDuration(r.first_ms),
    r.elapsed_ms != null && local("总计 ", "Total ") + formatToolDuration(r.elapsed_ms),
  ].filter(Boolean);
  const reason =
    r.issue === "idle_timeout"
      ? local("连续 5 分钟无新输出或工具活动", "No output or tools for 5 min")
      : r.issue === "step_limit"
        ? local("达到 30 分钟执行上限", "30 min limit")
        : r.issue === "limit"
          ? local("达到执行上限", "Execution limit")
          : r.issue
            ? issueLabel(r.issue) || local("请求异常", "Request failed")
            : "";
  return {
    head: head.join(" · "),
    timings: timings.join(" · "),
    status: [phase(r), reason].filter(Boolean).join(" · "),
  };
}

const pageSize = 8;

export function ExecutionDetails(props: { message: () => Message }) {
  const trace = computed(() => props.message().trace);
  const tools = computed(() => trace()?.tools ?? []);
  const requests = computed(() => trace()?.requests ?? []);
  const last = computed(() => requests()[requests().length - 1]);
  const live = computed(() => ["waiting", "streaming"].includes(props.message().status));
  const open = signal(false);
  const page = signal(0);
  const older = () => (page() + 1) * pageSize < tools().length;
  const rows = computed(() => {
    if (!open()) return live() ? tools().slice(-3) : [];
    const end = Math.max(0, tools().length - page() * pageSize);
    return tools().slice(Math.max(0, end - pageSize), end);
  });
  // Consecutive successful calls of one tool fold into a single row. The
  // expanded set is keyed by the run's first call, so streaming updates never
  // collapse a run the user opened.
  const runs = computed(() => foldToolRuns(rows()));
  const expandedRuns = signal<string[]>([]);
  const toggleRun = (key: string) =>
    expandedRuns.update((list) => (list.includes(key) ? list.filter((k) => k !== key) : [...list, key]));
  const total = computed(() => props.message().usage?.tool_calls ?? tools().length + (trace()?.dropped ?? 0));
  const failedCount = computed(() => tools().filter((t) => t.state === "failed").length);
  const runningTool = computed(() => tools().find((t) => t.state === "running"));
  const motion = motionInWindow();
  const now = signal(Date.now());
  effect(() => {
    if (!motion.visible() || !live()) return;
    return onElapsedSecond((ts) => now.set(ts));
  });
  const duration = computed(() => turnDurationLabel(props.message(), now(), locale() === "en"));
  const runningElapsed = (started?: string) => {
    const start = Date.parse(started ?? "");
    if (!Number.isFinite(start)) return "";
    const ms = Math.max(0, now() - start);
    return ms >= 1000 ? formatToolDuration(ms) : "";
  };
  const renderRow = (row: () => ToolRecord) => {
    const badge = () => actionLabel(row().name);
    const target = () => cleanToolTarget(row().target) || row().name || local("操作", "Action");
    const dur = () => formatToolDuration(row().elapsed_ms);
    const size = () => formatByteSize(row().result_bytes);
    const failed = () => row().state === "failed";
    return (
      <View class="flex-row items-center gap-2 py-0.5 min-w-0">
        <View class={`shrink-0 w-1.5 h-1.5 rounded-full ${dotClass(row().state)}`} />
        <View
          style={continuousSurface(5)}
          class={`shrink-0 px-1.5 py-0.5 ${
            failed()
              ? "bg-destructive/12"
              : badge().tone === "accent"
                ? "bg-foreground/8"
                : badge().tone === "warn"
                  ? "bg-amber-500/12"
                  : "bg-foreground/5"
          }`}
        >
          <Text
            class={`text-[10px] font-medium ${
              failed()
                ? "text-destructive"
                : badge().tone === "warn"
                  ? "text-amber-600"
                  : "text-muted-foreground"
            }`}
          >
            {badge().label}
          </Text>
        </View>
        <Text
          class={`flex-1 min-w-0 text-xs font-mono line-clamp-1 ${
            failed() ? "text-destructive" : "text-foreground/90"
          }`}
        >
          {target()}
        </Text>
        <View class="shrink-0 flex-row items-center gap-2">
          {row().exit_code != null && row().exit_code !== 0 ? (
            <View style={continuousSurface(4)} class="px-1 py-0.5 bg-destructive/12">
              <Text class="text-[10px] font-mono text-destructive">exit {row().exit_code}</Text>
            </View>
          ) : null}
          {open() && size() ? (
            <Text class="text-[11px] font-mono text-muted-foreground/80">{size()}</Text>
          ) : null}
          {dur() ? (
            <Text class="text-[11px] font-mono text-muted-foreground">{dur()}</Text>
          ) : row().state === "running" ? (
            <Text class="text-[11px] font-mono text-sky-600">
              {runningElapsed(row().started)
                ? local("运行中 ", "Running ") + runningElapsed(row().started)
                : local("运行中", "Running")}
            </Text>
          ) : null}
          {open() && row().started ? (
            <Text class="text-[10px] font-mono text-muted-foreground/65">
              {row().started.slice(11, 19)}
            </Text>
          ) : null}
        </View>
      </View>
    );
  };
  const renderRun = (run: () => ToolRun) => {
    const first = () => run().items[0];
    const badge = () => actionLabel(first().name);
    const count = () => run().items.length;
    const totalMs = () => run().items.reduce((sum, item) => sum + (item.elapsed_ms ?? 0), 0);
    const isOpen = () => expandedRuns().includes(run().key);
    return (
      <View class="gap-0.5 min-w-0">
        <View
          role="button"
          accessibilityLabel={local("展开连续" + badge().label + " " + count() + " 次", "Expand " + count() + " " + badge().label + " calls")}
          onPress={() => toggleRun(run().key)}
          class="flex-row items-center gap-2 py-0.5 min-w-0 active:opacity-70"
        >
          <View class={`shrink-0 w-1.5 h-1.5 rounded-full ${dotClass("completed")}`} />
          <View style={continuousSurface(5)} class={`shrink-0 px-1.5 py-0.5 ${badge().tone === "accent" ? "bg-foreground/8" : badge().tone === "warn" ? "bg-amber-500/12" : "bg-foreground/5"}`}>
            <Text class={`text-[10px] font-medium ${badge().tone === "warn" ? "text-amber-600" : "text-muted-foreground"}`}>
              {badge().label}
            </Text>
          </View>
          <Text class="flex-1 min-w-0 text-xs font-mono line-clamp-1 text-foreground/90">
            {summarizeRunTargets(run().items) || first().name}
          </Text>
          <View class="shrink-0 flex-row items-center gap-2">
            <View style={continuousSurface(4)} class="px-1.5 py-0.5 bg-foreground/5">
              <Text class="text-[10px] font-medium text-muted-foreground">{local(count() + " 次", "×" + count())}</Text>
            </View>
            {formatToolDuration(totalMs()) ? (
              <Text class="text-[11px] font-mono text-muted-foreground">{formatToolDuration(totalMs())}</Text>
            ) : null}
            <Icon name={isOpen() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
          </View>
        </View>
        {isOpen() ? (
          <View class="ml-0.5 pl-3 border-l border-border/50 gap-0.5">
            <Each of={run().items} key={(item) => item.id}>
              {(item) => renderRow(item)}
            </Each>
          </View>
        ) : null}
      </View>
    );
  };
  const label = () =>
    total() ? local("工具调用 " + total() + " 次", total() + " tool calls") : local("请求详情", "Request details");

  return (
    <View class="gap-1.5 min-w-0">
      <View
        role="button"
        accessibilityLabel={local("查看执行记录", "Show activity")}
        onPress={() => {
          page.set(0);
          open.update((v) => !v);
        }}
        style={continuousSurface(8)}
        class="self-start flex-row items-center gap-1.5 px-1.5 py-1 hover:bg-muted/70 active:bg-accent"
      >
        <Icon name="terminal" size={13} tone="muted" />
        {duration() ? (
          <Text class="text-xs font-medium text-foreground/80">{duration()} ·</Text>
        ) : null}
        <Text class="text-xs font-medium text-muted-foreground">{label()}</Text>
        {live() && runningTool() ? (
          <View class="w-1.5 h-1.5 rounded-full bg-sky-500" />
        ) : null}
        {failedCount() > 0 ? (
          <View style={continuousSurface(5)} class="px-1.5 py-0.5 bg-destructive/12">
            <Text class="text-[10px] font-medium text-destructive">
              {local("失败 " + failedCount(), failedCount() + " failed")}
            </Text>
          </View>
        ) : null}
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>

      {last()?.issue === "idle_timeout" ? (
        <Text class="text-xs text-destructive px-1.5">
          {local("连续 5 分钟无活动 · ", "Idle for 5 min · ") + phase(last())}
        </Text>
      ) : null}

      {open() || rows().length ? (
        <View
          style={continuousSurface(12)}
          class="bg-muted/30 border border-border/55 px-3 py-2 gap-1.5"
        >
          {open() && (trace()?.dropped ?? 0) > 0 ? (
            <Text class="text-[11px] text-muted-foreground">
              {local("只保留最近 512 条操作", "Latest 512 actions retained")}
            </Text>
          ) : null}

          {open() && tools().length > pageSize ? (
            <View class="flex-row items-center justify-between pb-1 border-b border-border/45">
              <Text class="text-[11px] text-muted-foreground">
                {local("最新记录", "Latest first")} · {page() + 1} / {Math.ceil(tools().length / pageSize)}
              </Text>
              <View class="flex-row items-center gap-2">
                {older() ? (
                  <View
                    role="button"
                    onPress={() => page.update((n) => n + 1)}
                    style={continuousSurface(6)}
                    class="px-2 py-0.5 bg-background/80 hover:bg-muted"
                  >
                    <Text class="text-[11px] font-medium text-foreground">{local("更早", "Older")}</Text>
                  </View>
                ) : null}
                {page() > 0 ? (
                  <View
                    role="button"
                    onPress={() => page.update((n) => n - 1)}
                    style={continuousSurface(6)}
                    class="px-2 py-0.5 bg-background/80 hover:bg-muted"
                  >
                    <Text class="text-[11px] font-medium text-foreground">{local("更新", "Newer")}</Text>
                  </View>
                ) : null}
              </View>
            </View>
          ) : null}

          <Each of={runs()} key={(run) => run.key}>
            {(run) => (run().key.startsWith("run:") ? renderRun(run) : renderRow(() => run().items[0]))}
          </Each>

          {open() && requests().length ? (
            <View class="pt-2 mt-1 border-t border-border/50 gap-1.5">
              <Text class="text-[11px] font-semibold text-muted-foreground">
                {local("请求诊断", "Request diagnostics")}
              </Text>
              <Each of={requests()} key={(r) => r.attempt + "/" + r.round}>
                {(r) => {
                  const info = () => diagnosticMeta(r());
                  return (
                    <View
                      style={continuousSurface(8)}
                      class="px-2.5 py-1.5 bg-background/75 border border-border/45 gap-0.5"
                    >
                      <View class="flex-row items-center justify-between gap-2">
                        <Text class="flex-1 text-[11px] font-medium text-foreground line-clamp-1">
                          {info().head}
                        </Text>
                        {r().status ? (
                          <View
                            style={continuousSurface(4)}
                            class={`px-1.5 py-0.5 ${r().status! >= 400 ? "bg-destructive/12" : "bg-emerald-500/12"}`}
                          >
                            <Text
                              class={`text-[10px] font-mono ${r().status! >= 400 ? "text-destructive" : "text-emerald-600"}`}
                            >
                              HTTP {r().status}
                            </Text>
                          </View>
                        ) : null}
                      </View>
                      {info().timings ? (
                        <Text class="text-[11px] font-mono text-muted-foreground">{info().timings}</Text>
                      ) : null}
                      <Text
                        class={`text-[11px] ${r().issue ? "text-destructive" : "text-muted-foreground"}`}
                      >
                        {info().status}
                      </Text>
                    </View>
                  );
                }}
              </Each>
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
