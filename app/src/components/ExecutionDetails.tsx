import { computed, effect, signal, Text, View } from "nsh";
import { fetchToolDetail } from "../api";
import { local, locale } from "../i18n";
import type { Message } from "../types";
import { motionInWindow, onElapsedSecond } from "../ui/motion";
import {
  buildInterleavedTimeline,
  cleanToolTarget,
  foldToolRuns,
  formatByteSize,
  formatToolDuration,
  parseDiffLines,
  summarizePlanProgress,
  summarizeRunTargets,
  turnDurationLabel,
  type RequestTrace,
  type TimelineEntry,
  type ToolDetail,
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
  if (n === "grep" || n === "search" || n === "find" || n === "glob" || n === "websearch") {
    return { label: local("搜索", "Search"), tone: "neutral" };
  }
  if (n === "execute" || n === "bash" || n === "shell" || n === "tomo_terminal" || n === "run" || n === "commandexecution") {
    return { label: local("命令", "Run"), tone: "accent" };
  }
  if (n === "edit" || n === "write" || n === "patch" || n === "replace" || n === "filechange" || n === "edit_file" || n === "write_file" || n === "multiedit") {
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

function diagnosticMeta(r: RequestTrace, multiple: boolean) {
  const head = [
    (multiple || r.attempt > 1 || r.round > 1) && local("第 ", "Attempt ") + r.attempt + local(" 次 · 第 ", " · Round ") + r.round + local(" 轮", ""),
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
  const showPhase = head.length > 0 && (r.phase !== "output" || !r.status || !!reason);
  return {
    head: head.join(" · ") || phase(r),
    timings: timings.join(" · "),
    status: [showPhase && phase(r), reason].filter(Boolean).join(" · "),
  };
}

const pageSize = 8;

export function ExecutionDetails(props: { message: () => Message }) {
  const trace = computed(() => props.message().trace);
  const tools = computed(() => trace()?.tools ?? []);
  const requests = computed(() => trace()?.requests ?? []);
  const multiple = computed(() => requests().length > 1);
  const last = computed(() => requests()[requests().length - 1]);
  const live = computed(() => ["waiting", "streaming"].includes(props.message().status));
  const open = signal(false);
  const page = signal(0);
  const older = () => (page() + 1) * pageSize < tools().length;
  const dropped = computed(() => trace()?.dropped ?? 0);
  const plan = computed(() => trace()?.plan ?? []);
  const planStats = computed(() => summarizePlanProgress(plan()));
  const windowBounds = computed(() => {
    if (!open()) {
      if (!live()) return { start: 0, end: 0 };
      const end = tools().length;
      return { start: Math.max(0, end - 3), end };
    }
    const end = Math.max(0, tools().length - page() * pageSize);
    return { start: Math.max(0, end - pageSize), end };
  });
  const rows = computed(() => {
    const { start, end } = windowBounds();
    return tools().slice(start, end);
  });
  // Consecutive successful calls of one tool fold into a single row. The
  // expanded sets are keyed by stable IDs, so streaming updates never
  // collapse a run, thought pass, or tool detail the user opened.
  const runs = computed(() => foldToolRuns(rows()));
  const timeline = computed<TimelineEntry[]>(() => {
    if (!open()) {
      return runs().map((run) => ({ type: "run", key: run.key, run }));
    }
    const { start, end } = windowBounds();
    const base = dropped();
    return buildInterleavedTimeline(
      runs(),
      trace()?.thoughts,
      props.message().thinking,
      base + start,
      base + end,
      page() === 0,
    );
  });
  const expandedRuns = signal<string[]>([]);
  const expandedTools = signal<string[]>([]);
  const expandedThoughts = signal<string[]>([]);
  const detailCache = signal<Record<string, ToolDetail | null | "loading">>({});
  const toggleRun = (key: string) =>
    expandedRuns.update((list) => (list.includes(key) ? list.filter((k) => k !== key) : [...list, key]));
  const toggleThought = (key: string) =>
    expandedThoughts.update((list) => (list.includes(key) ? list.filter((k) => k !== key) : [...list, key]));
  const toggleToolDetail = (tool: ToolRecord) => {
    const id = tool.id;
    const isOpen = expandedTools().includes(id);
    expandedTools.update((list) => (isOpen ? list.filter((k) => k !== id) : [...list, id]));
    if (!isOpen && detailCache()[id] === undefined) {
      const m = props.message();
      detailCache.update((prev) => ({ ...prev, [id]: "loading" }));
      void fetchToolDetail(m.room_id, m.id, id).then((det) => {
        detailCache.update((prev) => ({ ...prev, [id]: det }));
      });
    }
  };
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
    const inspectable = () => !!row().has_detail;
    const isExpanded = () => expandedTools().includes(row().id);
    const detailState = () => detailCache()[row().id];
    const hasDiffStats = () => (row().added ?? 0) > 0 || (row().removed ?? 0) > 0;
    const rowContent = (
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
        <View class="shrink-0 flex-row items-center gap-1.5">
          {row().lines ? (
            <Text class="text-[10px] font-mono text-muted-foreground/75">{row().lines}</Text>
          ) : null}
          {hasDiffStats() ? (
            <View class="flex-row items-center gap-1">
              {(row().added ?? 0) > 0 ? (
                <Text class="text-[10px] font-mono font-medium text-emerald-600">+{row().added}</Text>
              ) : null}
              {(row().removed ?? 0) > 0 ? (
                <Text class="text-[10px] font-mono font-medium text-destructive">-{row().removed}</Text>
              ) : null}
            </View>
          ) : null}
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
          {inspectable() ? (
            <Icon name={isExpanded() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
          ) : null}
        </View>
      </View>
    );
    return (
      <View class="gap-1 min-w-0">
        {inspectable() ? (
          <View
            role="button"
            accessibilityLabel={local("查看工具详情 " + target(), "Inspect " + target())}
            accessibilityState={{ expanded: isExpanded() }}
            onPress={() => toggleToolDetail(row())}
            class="min-w-0 active:opacity-70"
          >
            {rowContent}
          </View>
        ) : (
          rowContent
        )}
        {isExpanded() ? (
          <View
            style={continuousSurface(8)}
            class="ml-3 px-2.5 py-2 bg-muted/45 border border-border/55 gap-1.5 min-w-0"
          >
            {detailState() === "loading" ? (
              <Text class="text-[11px] text-muted-foreground">{local("正在读取详情…", "Loading details…")}</Text>
            ) : detailState() && detailState() !== "loading" ? (
              <>
                {(detailState() as ToolDetail).summary ? (
                  <Text class="text-[11px] font-mono text-foreground/90 leading-4">
                    {(detailState() as ToolDetail).summary}
                  </Text>
                ) : null}
                {(detailState() as ToolDetail).diff ? (
                  <View class="gap-0.5 min-w-0">
                    <Each of={parseDiffLines((detailState() as ToolDetail).diff!)} key={(_, i) => String(i)}>
                      {(line) => (
                        <View
                          class={`px-1.5 py-0.5 rounded-sm ${
                            line().kind === "add"
                              ? "bg-emerald-500/12"
                              : line().kind === "del"
                                ? "bg-destructive/12"
                                : ""
                          }`}
                        >
                          <Text
                            class={`text-[11px] font-mono leading-4 ${
                              line().kind === "add"
                                ? "text-emerald-700"
                                : line().kind === "del"
                                  ? "text-destructive"
                                  : line().kind === "meta"
                                    ? "text-muted-foreground/75"
                                    : "text-foreground/80"
                            }`}
                          >
                            {line().text}
                          </Text>
                        </View>
                      )}
                    </Each>
                  </View>
                ) : null}
                {(detailState() as ToolDetail).output ? (
                  <View class="pt-1 border-t border-border/45">
                    <Text class="text-[11px] font-mono text-muted-foreground leading-4">
                      {(detailState() as ToolDetail).output}
                    </Text>
                  </View>
                ) : null}
              </>
            ) : (
              <Text class="text-[11px] text-muted-foreground">
                {local("该操作详情仅保留在本次会话内存中。", "Detailed preview is kept in memory for the active session only.")}
              </Text>
            )}
          </View>
        ) : null}
      </View>
    );
  };
  const renderThought = (entry: () => Extract<TimelineEntry, { type: "thought" }>) => {
    const isOpen = () => expandedThoughts().includes(entry().key);
    return (
      <View class="gap-1 min-w-0">
        <View
          role="button"
          accessibilityLabel={local("展开思考片段", "Expand reasoning step")}
          accessibilityState={{ expanded: isOpen() }}
          onPress={() => toggleThought(entry().key)}
          class="flex-row items-center gap-2 py-0.5 min-w-0 active:opacity-70"
        >
          <View class="shrink-0 w-1.5 h-1.5 rounded-full bg-amber-500/80" />
          <View style={continuousSurface(5)} class="shrink-0 px-1.5 py-0.5 bg-amber-500/10">
            <Text class="text-[10px] font-medium text-amber-700">{local("思考", "Thought")}</Text>
          </View>
          <Text class="flex-1 min-w-0 text-xs text-muted-foreground line-clamp-1">
            {entry().snippet}
          </Text>
          <Icon name={isOpen() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
        </View>
        {isOpen() ? (
          <View style={continuousSurface(8)} class="ml-3 px-2.5 py-1.5 bg-amber-500/6 border border-amber-500/20">
            <Text class="text-xs leading-5 text-foreground/85">
              {entry().text}
            </Text>
          </View>
        ) : null}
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
    <View class="gap-1 min-w-0">
      <View
        role="button"
        accessibilityLabel={local("查看执行记录", "Show activity")}
        accessibilityState={{ expanded: open() }}
        onPress={() => {
          page.set(0);
          open.update((v) => !v);
        }}
        style={continuousSurface(8)}
        class="self-start max-w-full flex-row items-center gap-1.5 px-1.5 py-1 hover:bg-muted/70 active:bg-accent"
      >
        <Icon name="terminal" size={13} tone="muted" />
        <Text class="text-xs font-medium text-muted-foreground">{label()}</Text>
        {duration() ? (
          <Text class="text-[11px] font-mono text-muted-foreground/75">{duration()}</Text>
        ) : null}
        {planStats().total > 0 ? (
          <View style={continuousSurface(5)} class="px-1.5 py-0.5 bg-foreground/6">
            <Text class="text-[10px] font-mono text-muted-foreground">
              {local("计划 ", "Plan ") + planStats().completed + "/" + planStats().total}
            </Text>
          </View>
        ) : null}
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
        <View class="ml-3 pl-3.5 pr-1 py-1 border-l border-border gap-1.5 min-w-0">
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

          {open() && plan().length > 0 ? (
            <View style={continuousSurface(8)} class="px-2.5 py-2 bg-muted/35 border border-border/50 gap-1">
              <View class="flex-row items-center justify-between">
                <Text class="text-[11px] font-semibold text-foreground/85">
                  {local("执行计划", "Plan")}
                </Text>
                <Text class="text-[10px] font-mono text-muted-foreground">
                  {planStats().completed}/{planStats().total}
                </Text>
              </View>
              <Each of={plan()} key={(_, i) => String(i)}>
                {(step) => (
                  <View class="flex-row items-center gap-2 min-w-0">
                    <View
                      class={`shrink-0 w-1.5 h-1.5 rounded-full ${
                        step().status === "completed"
                          ? "bg-emerald-500"
                          : step().status === "in_progress"
                            ? "bg-sky-500"
                            : "bg-muted-foreground/40"
                      }`}
                    />
                    <Text
                      class={`flex-1 min-w-0 text-xs line-clamp-1 ${
                        step().status === "completed"
                          ? "text-muted-foreground line-through"
                          : step().status === "in_progress"
                            ? "text-foreground font-medium"
                            : "text-foreground/75"
                      }`}
                    >
                      {step().label}
                    </Text>
                  </View>
                )}
              </Each>
            </View>
          ) : null}

          <Each of={timeline()} key={(entry) => entry.key}>
            {(entry) =>
              entry().type === "thought"
                ? renderThought(entry as () => Extract<TimelineEntry, { type: "thought" }>)
                : (entry() as Extract<TimelineEntry, { type: "run" }>).run.key.startsWith("run:")
                  ? renderRun(() => (entry() as Extract<TimelineEntry, { type: "run" }>).run)
                  : renderRow(() => (entry() as Extract<TimelineEntry, { type: "run" }>).run.items[0])
            }
          </Each>

          {open() && requests().length ? (
            <View class={tools().length ? "pt-2 mt-1 border-t border-border/50 gap-2" : "gap-2"}>
              {tools().length || multiple() ? (
                <Text class="text-[11px] font-semibold text-muted-foreground">
                  {local("请求诊断", "Request diagnostics")}
                </Text>
              ) : null}
              <Each of={requests()} key={(r) => r.attempt + "/" + r.round}>
                {(r) => {
                  const info = () => diagnosticMeta(r(), multiple());
                  return (
                    <View class="gap-1 min-w-0">
                      <View class="flex-row items-center gap-2">
                        <Text class="shrink min-w-0 text-xs leading-[18px] text-foreground/85">
                          {info().head}
                        </Text>
                        {r().status ? (
                          <View
                            style={continuousSurface(4)}
                            class={`shrink-0 px-1.5 py-0.5 ${r().status! >= 400 ? "bg-destructive/12" : "bg-emerald-500/12"}`}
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
                      {info().status ? (
                        <Text class={`text-[11px] ${r().issue ? "text-destructive" : "text-muted-foreground"}`}>
                          {info().status}
                        </Text>
                      ) : null}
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
