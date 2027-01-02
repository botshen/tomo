import { computed, effect, signal, Text, View } from "nsh";
import { fetchToolDetail } from "../api";
import { local, locale } from "../i18n";
import type { Message } from "../types";
import { motionInWindow, onElapsedSecond } from "../ui/motion";
import {
  buildInterleavedTimeline,
  cleanToolTarget,
  fileTypeBadge,
  foldToolRuns,
  formatToolDuration,
  parseDiffLines,
  summarizeChangedFiles,
  summarizePlanProgress,
  summarizeRunTargets,
  toolKind,
  turnDurationLabel,
  type FileTypeBadge,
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

function actionVerb(name: string, running: boolean): { label: string; groupLabel: string; warn?: boolean } {
  const n = (name || "").replace(/^mcp__tomo__/, "").toLowerCase();
  if (n === "read" || n === "tomo_files" || n === "view" || n === "list" || n === "ls") {
    return {
      label: running ? local("正在读取", "Reading") : local("已查看", "Analyzed"),
      groupLabel: local("读取", "Read"),
    };
  }
  if (n === "grep" || n === "search" || n === "find" || n === "glob" || n === "websearch") {
    return {
      label: running ? local("正在搜索", "Searching") : local("已搜索", "Searched"),
      groupLabel: local("搜索", "Search"),
    };
  }
  if (n === "execute" || n === "bash" || n === "shell" || n === "tomo_terminal" || n === "run" || n === "commandexecution") {
    return {
      label: running ? local("正在执行", "Running") : local("已运行", "Ran"),
      groupLabel: local("执行", "Run"),
    };
  }
  if (n === "edit" || n === "write" || n === "patch" || n === "replace" || n === "filechange" || n === "edit_file" || n === "write_file" || n === "multiedit") {
    return {
      label: running ? local("正在修改", "Editing") : local("已修改", "Edited"),
      groupLabel: local("修改", "Edit"),
      warn: true,
    };
  }
  if (n === "tomo_delegate") return { label: local("已委派", "Delegated"), groupLabel: local("委派", "Delegate") };
  if (n === "tomo_verify") return { label: local("已复核", "Verified"), groupLabel: local("复核", "Verify") };
  if (n === "tomo_checkpoint") return { label: local("已记录快照", "Checkpointed"), groupLabel: local("快照", "Checkpoint") };
  if (n === "tomo_send") return { label: local("已转发", "Relayed"), groupLabel: local("消息", "Relay") };
  if (n === "tomo_ask_user") return { label: local("已询问", "Asked"), groupLabel: local("询问", "Ask"), warn: true };
  const clean = n.replace(/^tomo_/, "") || local("工具", "Tool");
  return { label: clean, groupLabel: clean };
}

function fileBadgeColor(tone: FileTypeBadge["tone"]): string {
  switch (tone) {
    case "blue":
      return "text-blue-600";
    case "sky":
      return "text-sky-600";
    case "cyan":
      return "text-cyan-600";
    case "emerald":
      return "text-emerald-600";
    case "amber":
      return "text-amber-600";
    case "indigo":
      return "text-indigo-600";
    default:
      return "text-muted-foreground";
  }
}

function stripLeadingVerb(target: string): string {
  return target.replace(/^(read|search|grep|find|list|edit|write)\s+/i, "").trim() || target;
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

export function ExecutionDetails(props: {
  message: () => Message;
  onInspectDiff?: (file?: string) => void;
}) {
  const trace = computed(() => props.message().trace);
  const tools = computed(() => trace()?.tools ?? []);
  const requests = computed(() => trace()?.requests ?? []);
  const multiple = computed(() => requests().length > 1);
  const last = computed(() => requests()[requests().length - 1]);
  const live = computed(() => ["waiting", "streaming"].includes(props.message().status));
  const open = signal(false);
  const page = signal(0);
  const filesOpen = signal(false);
  const diagOpen = signal(false);
  const diagAutoOpen = computed(
    () => requests().length > 1 || requests().some((r) => !!r.issue || (r.status ?? 0) >= 400),
  );
  const older = () => (page() + 1) * pageSize < tools().length;
  const dropped = computed(() => trace()?.dropped ?? 0);
  const plan = computed(() => trace()?.plan ?? []);
  const planStats = computed(() => summarizePlanProgress(plan()));
  const changedFiles = computed(() => summarizeChangedFiles(tools()));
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
  const toggleToolDetail = (toolId: string) => {
    const isOpen = expandedTools().includes(toolId);
    expandedTools.update((list) => (isOpen ? list.filter((k) => k !== toolId) : [...list, toolId]));
    if (!isOpen && detailCache()[toolId] === undefined) {
      const m = props.message();
      detailCache.update((prev) => ({ ...prev, [toolId]: "loading" }));
      void fetchToolDetail(m.room_id, m.id, toolId).then((det) => {
        detailCache.update((prev) => ({ ...prev, [toolId]: det }));
      });
    }
  };
  const total = computed(() => props.message().usage?.tool_calls ?? tools().length + dropped());
  const failedCount = computed(() => tools().filter((t) => t.state === "failed").length);
  const runningTool = computed(() => tools().find((t) => t.state === "running"));
  const motion = motionInWindow();
  const now = signal(Date.now());
  effect(() => {
    if (!motion.visible() || !live()) return;
    return onElapsedSecond((ts) => now.set(ts));
  });
  const hasPendingPill = computed(() => live() && !(props.message().content ?? "").trim());
  const visible = computed(() =>
    !live() || tools().length > 0 || plan().length > 0 || !!last()?.issue || total() > 0,
  );
  const showHeaderDuration = computed(() => !hasPendingPill());
  const duration = computed(() =>
    showHeaderDuration() ? turnDurationLabel(props.message(), now(), locale() === "en") : "",
  );
  const runningElapsed = (started?: string) => {
    const start = Date.parse(started ?? "");
    if (!Number.isFinite(start)) return "";
    const ms = Math.max(0, now() - start);
    return ms >= 1000 ? formatToolDuration(ms) : "";
  };

  const renderDetailBox = (toolId: () => string, diffFile?: () => string | undefined) => {
    const detailState = () => detailCache()[toolId()];
    const hasAbove = () => !!(detailState() && detailState() !== "loading" && ((detailState() as ToolDetail).summary || (detailState() as ToolDetail).diff));
    return (
      <View
        style={continuousSurface(10)}
        class="mt-1 px-3 py-2 bg-muted/40 border border-border/60 gap-1.5 min-w-0 w-full"
      >
        {detailState() === "loading" ? (
          <Text class="text-xs text-muted-foreground">{local("正在读取详情…", "Loading details…")}</Text>
        ) : detailState() && detailState() !== "loading" ? (
          <>
            {(detailState() as ToolDetail).summary ? (
              <Text class="text-xs font-mono text-foreground/90 leading-4">
                {(detailState() as ToolDetail).summary}
              </Text>
            ) : null}
            {(detailState() as ToolDetail).diff ? (
              <View class="gap-1 min-w-0">
                {props.onInspectDiff ? (
                  <View class="flex-row items-center justify-end">
                    <View
                      role="button"
                      onPress={() => props.onInspectDiff?.(diffFile?.())}
                      style={continuousSurface(6)}
                      class="px-2 py-0.5 flex-row items-center gap-1 hover:bg-muted active:bg-accent"
                    >
                      <Icon name="diff" size={11} tone="muted" />
                      <Text class="text-[11px] font-medium text-muted-foreground">
                        {local("完整对比", "Full diff")}
                      </Text>
                    </View>
                  </View>
                ) : null}
                <View class="min-w-0 rounded-md overflow-hidden border border-border/45 bg-background/70">
                  <Each of={parseDiffLines((detailState() as ToolDetail).diff!)} key={(_, i) => String(i)}>
                    {(line) => (
                      <View
                        class={`px-2 py-0 ${
                          line().kind === "add"
                            ? "bg-emerald-500/12 border-l-2 border-emerald-500/70"
                            : line().kind === "del"
                              ? "bg-destructive/10 border-l-2 border-destructive/65"
                              : line().kind === "meta"
                                ? "bg-muted/60 py-0.5"
                                : "border-l-2 border-transparent"
                        }`}
                      >
                        <Text
                          class={`text-[11px] font-mono leading-[18px] ${
                            line().kind === "add"
                              ? "text-emerald-700"
                              : line().kind === "del"
                                ? "text-destructive"
                                : line().kind === "meta"
                                  ? "text-muted-foreground/75"
                                  : "text-foreground/75"
                          }`}
                        >
                          {line().text}
                        </Text>
                      </View>
                    )}
                  </Each>
                </View>
              </View>
            ) : null}
            {(detailState() as ToolDetail).output ? (
              <View class={hasAbove() ? "pt-1 border-t border-border/45" : ""}>
                <Text class="text-[11px] font-mono text-muted-foreground leading-4">
                  {(detailState() as ToolDetail).output}
                </Text>
              </View>
            ) : null}
          </>
        ) : (
          <View class="flex-row items-center justify-between gap-2">
            <Text class="text-xs text-muted-foreground">
              {local("该操作详情仅保留在本次会话内存中。", "Detailed preview is kept in memory for the active session only.")}
            </Text>
            {props.onInspectDiff && diffFile?.() ? (
              <View
                role="button"
                onPress={() => props.onInspectDiff?.(diffFile?.())}
                style={continuousSurface(6)}
                class="shrink-0 px-2 py-0.5 bg-background/80 border border-border/60 hover:bg-muted"
              >
                <Text class="text-[11px] font-medium text-foreground">{local("查看文件 Diff", "View file diff")}</Text>
              </View>
            ) : null}
          </View>
        )}
      </View>
    );
  };

  const renderRow = (row: () => ToolRecord) => {
    const running = () => row().state === "running";
    const failed = () => row().state === "failed";
    const kind = () => toolKind(row().name);
    const verb = () => actionVerb(row().name, running());
    const rawTarget = () => cleanToolTarget(row().target) || row().name || local("操作", "Action");
    const displayTarget = () => stripLeadingVerb(rawTarget());
    const ext = () => fileTypeBadge(displayTarget());
    const dur = () => formatToolDuration(row().elapsed_ms);
    const showSlowDuration = () => kind() === "run" && (row().elapsed_ms ?? 0) >= 1000;
    const canOpenWorkspaceDiff = () => kind() === "edit" && !!props.onInspectDiff;
    const inspectable = () => !!row().has_detail || canOpenWorkspaceDiff();
    const isExpanded = () => expandedTools().includes(row().id);
    const hasDiffStats = () => (row().added ?? 0) > 0 || (row().removed ?? 0) > 0;
    const handleRowPress = () => {
      if (row().has_detail) {
        toggleToolDetail(row().id);
      } else if (canOpenWorkspaceDiff()) {
        props.onInspectDiff?.(displayTarget());
      }
    };

    const rowInner = (
      <View
        style={inspectable() ? continuousSurface(7) : undefined}
        class={`w-full flex-row items-center gap-1.5 py-0.5 min-w-0 ${
          inspectable() ? "px-1.5 -mx-1.5 hover:bg-muted/60 active:bg-accent/70" : ""
        }`}
      >
        {running() ? (
          <View class="shrink-0 w-1.5 h-1.5 rounded-full bg-sky-500" />
        ) : failed() ? (
          <Icon name="close" size={11} tone="amber" />
        ) : null}
        <Text class={`shrink-0 text-[13px] ${failed() ? "text-amber-600" : "text-muted-foreground"}`}>
          {verb().label}
        </Text>
        {ext() ? (
          <Text class={`shrink-0 text-[10px] font-mono font-semibold ${fileBadgeColor(ext()!.tone)}`}>
            {ext()!.label}
          </Text>
        ) : null}
        <Text
          class={`shrink min-w-0 text-[13px] font-medium line-clamp-1 ${
            failed() ? "text-foreground/80" : "text-foreground/90"
          }`}
        >
          {displayTarget()}
        </Text>
        {row().lines ? (
          <Text class="shrink-0 text-xs font-mono text-muted-foreground/75">#{row().lines}</Text>
        ) : null}
        {hasDiffStats() ? (
          <View class="shrink-0 flex-row items-center gap-1 pl-0.5">
            {(row().added ?? 0) > 0 ? (
              <Text class="text-xs font-mono font-medium text-emerald-600">+{row().added}</Text>
            ) : null}
            {(row().removed ?? 0) > 0 ? (
              <Text class="text-xs font-mono font-medium text-destructive">-{row().removed}</Text>
            ) : null}
          </View>
        ) : null}
        {row().exit_code != null && row().exit_code !== 0 ? (
          <View style={continuousSurface(4)} class="shrink-0 px-1 py-0.5 bg-amber-500/12">
            <Text class="text-[10px] font-mono text-amber-700">exit {row().exit_code}</Text>
          </View>
        ) : null}
        {running() ? (
          <Text class="shrink-0 text-xs font-mono text-sky-600">
            {runningElapsed(row().started) || local("运行中", "Running")}
          </Text>
        ) : showSlowDuration() ? (
          <Text class="shrink-0 text-[11px] font-mono text-muted-foreground/65">{dur()}</Text>
        ) : null}
        {inspectable() ? (
          <Icon name={isExpanded() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
        ) : null}
      </View>
    );

    return (
      <View class="w-full min-w-0">
        {inspectable() ? (
          <View
            role="button"
            accessibilityLabel={local("查看工具详情 " + rawTarget(), "Inspect " + rawTarget())}
            accessibilityState={{ expanded: isExpanded() }}
            onPress={handleRowPress}
            class="w-full min-w-0"
          >
            {rowInner}
          </View>
        ) : (
          rowInner
        )}
        {isExpanded() ? renderDetailBox(() => row().id, () => (kind() === "edit" ? displayTarget() : undefined)) : null}
      </View>
    );
  };

  const renderThought = (entry: () => Extract<TimelineEntry, { type: "thought" }>) => {
    const isOpen = () => expandedThoughts().includes(entry().key);
    const title = () => {
      const secs = entry().durationSec;
      if (secs && secs >= 1) {
        return local("思考了 " + secs + " 秒", "Thought for " + secs + "s");
      }
      return local("思考", "Thought");
    };
    return (
      <View class="min-w-0">
        <View
          role="button"
          accessibilityLabel={local("展开思考片段", "Expand reasoning step")}
          accessibilityState={{ expanded: isOpen() }}
          onPress={() => toggleThought(entry().key)}
          style={continuousSurface(7)}
          class="w-full flex-row items-center gap-1.5 py-0.5 px-1.5 -mx-1.5 hover:bg-muted/60 active:bg-accent/70 min-w-0"
        >
          <Text class="shrink-0 text-[13px] text-muted-foreground">{title()}</Text>
          {!entry().durationSec && entry().snippet ? (
            <Text class="shrink min-w-0 text-xs text-muted-foreground/75 line-clamp-1">
              {entry().snippet}
            </Text>
          ) : null}
          <Icon name={isOpen() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
        </View>
        {isOpen() ? (
          <View class="mt-1 pl-3 border-l border-border/65 w-full">
            <Text class="text-[13px] leading-[20px] text-muted-foreground/90">
              {entry().text}
            </Text>
          </View>
        ) : null}
      </View>
    );
  };

  const renderRun = (run: () => ToolRun) => {
    const first = () => run().items[0];
    const verb = () => actionVerb(first().name, false);
    const count = () => run().items.length;
    const targets = () => summarizeRunTargets(run().items) || first().name;
    const isOpen = () => expandedRuns().includes(run().key);
    return (
      <View class="min-w-0">
        <View
          role="button"
          accessibilityLabel={local("展开连续" + verb().groupLabel + " " + count() + " 次", "Expand " + count() + " " + verb().groupLabel + " calls")}
          onPress={() => toggleRun(run().key)}
          style={continuousSurface(7)}
          class="w-full flex-row items-center gap-1.5 py-0.5 px-1.5 -mx-1.5 hover:bg-muted/60 active:bg-accent/70 min-w-0"
        >
          <Text class="shrink-0 text-[13px] text-muted-foreground">{verb().label}</Text>
          <Text class="shrink min-w-0 text-[13px] font-medium text-foreground/90 line-clamp-1">
            {stripLeadingVerb(targets())}
          </Text>
          <Text class="shrink-0 text-xs text-muted-foreground/75">{local(count() + " 次", "×" + count())}</Text>
          <Icon name={isOpen() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
        </View>
        {isOpen() ? (
          <View class="mt-1 pl-3 border-l border-border/60 gap-1 min-w-0">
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
    <>{visible() ? <View class="gap-2 min-w-0 w-full max-w-[640px]">
      <View
        role="button"
        accessibilityLabel={local("查看执行记录", "Show activity")}
        accessibilityState={{ expanded: open() }}
        onPress={() => {
          page.set(0);
          open.update((v) => !v);
        }}
        style={continuousSurface(8)}
        class="self-start max-w-full flex-row items-center gap-1.5 -ml-1.5 px-1.5 py-0.5 hover:bg-muted/65 active:bg-accent"
      >
        <Text class="text-[13px] font-medium text-muted-foreground">{label()}</Text>
        {duration() ? (
          <Text class="text-xs font-mono text-muted-foreground/75">{duration()}</Text>
        ) : null}
        {planStats().total > 0 ? (
          <Text class="text-xs font-mono text-muted-foreground/80">
            {local("计划 ", "Plan ") + planStats().completed + "/" + planStats().total}
          </Text>
        ) : null}
        {live() && runningTool() ? (
          <View class="w-1.5 h-1.5 rounded-full bg-sky-500" />
        ) : null}
        {failedCount() > 0 ? (
          <Text class="text-xs font-medium text-amber-600/90">
            {local("失败 " + failedCount(), failedCount() + " failed")}
          </Text>
        ) : null}
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>

      {last()?.issue === "idle_timeout" ? (
        <Text class="text-xs text-destructive">
          {local("连续 5 分钟无活动 · ", "Idle for 5 min · ") + phase(last())}
        </Text>
      ) : null}

      {plan().length > 0 && (open() || live()) ? (
        <View
          style={continuousSurface(12)}
          class="px-3.5 py-2.5 bg-background/85 border border-border/75 gap-1.5 w-full"
        >
          <View class="flex-row items-center justify-between">
            <Text class="text-xs font-medium text-muted-foreground">
              {local("执行计划", "Plan")}
            </Text>
            <Text class="text-[11px] font-mono text-muted-foreground/75">
              {planStats().completed}/{planStats().total}
            </Text>
          </View>
          <Each of={plan()} key={(_, i) => String(i)}>
            {(step) => (
              <View class="flex-row items-center gap-2 min-w-0">
                {step().status === "completed" ? (
                  <Icon name="check" size={12} tone="muted" />
                ) : step().status === "in_progress" ? (
                  <View class="w-3 items-center justify-center">
                    <View class="w-1.5 h-1.5 rounded-full bg-foreground" />
                  </View>
                ) : (
                  <View class="w-3 items-center justify-center">
                    <View class="w-1.5 h-1.5 rounded-full bg-muted-foreground/35" />
                  </View>
                )}
                <Text
                  class={`flex-1 min-w-0 text-[13px] line-clamp-1 ${
                    step().status === "completed"
                      ? "text-muted-foreground"
                      : step().status === "in_progress"
                        ? "text-foreground font-medium"
                        : "text-muted-foreground/75"
                  }`}
                >
                  {step().label}
                </Text>
              </View>
            )}
          </Each>
        </View>
      ) : null}

      {open() || rows().length ? (
        <View class="pl-2.5 gap-1.5 min-w-0">
          {open() && dropped() > 0 ? (
            <Text class="text-[11px] text-muted-foreground/75">
              {local("只保留最近 512 条操作", "Latest 512 actions retained")}
            </Text>
          ) : null}

          {open() && tools().length > pageSize ? (
            <View class="flex-row items-center gap-2.5 pb-0.5">
              <Text class="text-[11px] text-muted-foreground/65">
                {local("第 ", "") + (page() + 1) + "/" + Math.ceil(tools().length / pageSize) + local(" 页", "")}
              </Text>
              {older() ? (
                <View
                  role="button"
                  onPress={() => page.update((n) => n + 1)}
                  style={continuousSurface(6)}
                  class="px-1.5 py-0.5 hover:bg-muted/70 active:bg-accent"
                >
                  <Text class="text-[11px] font-medium text-muted-foreground">{local("更早", "Older")}</Text>
                </View>
              ) : null}
              {page() > 0 ? (
                <View
                  role="button"
                  onPress={() => page.update((n) => n - 1)}
                  style={continuousSurface(6)}
                  class="px-1.5 py-0.5 hover:bg-muted/70 active:bg-accent"
                >
                  <Text class="text-[11px] font-medium text-muted-foreground">{local("更新", "Newer")}</Text>
                </View>
              ) : null}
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
            <View class={tools().length ? "pt-1.5 mt-0.5 gap-1.5" : "gap-1.5"}>
              {tools().length && !diagAutoOpen() ? (
                <View
                  role="button"
                  onPress={() => diagOpen.update((v) => !v)}
                  style={continuousSurface(6)}
                  class="self-start flex-row items-center gap-1 px-1.5 -ml-1.5 py-0.5 hover:bg-muted/60"
                >
                  <Text class="text-[11px] text-muted-foreground/70">
                    {local("请求诊断", "Request diagnostics")}
                  </Text>
                  <Icon name={diagOpen() ? "chevron-down" : "chevron-right"} size={10} tone="muted" />
                </View>
              ) : tools().length || multiple() ? (
                <Text class="text-[11px] font-medium text-muted-foreground/80">
                  {local("请求诊断", "Request diagnostics")}
                </Text>
              ) : null}
              {!tools().length || diagAutoOpen() || diagOpen() ? (
                <Each of={requests()} key={(r) => r.attempt + "/" + r.round}>
                  {(r) => {
                    const info = () => diagnosticMeta(r(), multiple());
                    return (
                      <View class="gap-0.5 min-w-0">
                        <View class="flex-row items-center gap-2">
                          <Text class="shrink min-w-0 text-xs text-foreground/85">
                            {info().head}
                          </Text>
                          {r().status ? (
                            <Text class={`shrink-0 text-[11px] font-mono ${r().status! >= 400 ? "text-destructive" : "text-emerald-600"}`}>
                              HTTP {r().status}
                            </Text>
                          ) : null}
                        </View>
                        {info().timings ? (
                          <Text class="text-[11px] font-mono text-muted-foreground/75">{info().timings}</Text>
                        ) : null}
                        {info().status ? (
                          <Text class={`text-[11px] ${r().issue ? "text-destructive" : "text-muted-foreground/75"}`}>
                            {info().status}
                          </Text>
                        ) : null}
                      </View>
                    );
                  }}
                </Each>
              ) : null}
            </View>
          ) : null}
        </View>
      ) : null}

      {changedFiles().count > 0 ? (
        <View
          style={continuousSurface(12)}
          class="px-3.5 py-2 bg-background/85 border border-border/75 gap-1.5 w-full"
        >
          <View class="flex-row items-center gap-2 min-w-0">
            <View
              role="button"
              accessibilityLabel={local("查看已更改文件", "Show changed files")}
              accessibilityState={{ expanded: filesOpen() }}
              onPress={() => filesOpen.update((v) => !v)}
              class="flex-1 flex-row items-center gap-2 min-w-0"
            >
              <Text class="text-[13px] font-medium text-foreground/90">
                {local("已更改 " + changedFiles().count + " 个文件", changedFiles().count + (changedFiles().count === 1 ? " file changed" : " files changed"))}
              </Text>
              {changedFiles().added > 0 ? (
                <Text class="text-xs font-mono font-medium text-emerald-600">+{changedFiles().added}</Text>
              ) : null}
              {changedFiles().removed > 0 ? (
                <Text class="text-xs font-mono font-medium text-destructive">-{changedFiles().removed}</Text>
              ) : null}
              <Icon name={filesOpen() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
            </View>
            {props.onInspectDiff ? (
              <View
                role="button"
                accessibilityLabel={local("审查全部改动", "Review all changes")}
                onPress={() => props.onInspectDiff?.()}
                style={continuousSurface(8)}
                class="shrink-0 flex-row items-center gap-1.5 px-2.5 h-7 border border-border/80 bg-muted/40 hover:bg-muted active:bg-accent"
              >
                <Icon name="diff" size={12} tone="foreground" />
                <Text class="text-xs font-medium text-foreground">{local("审查", "Review")}</Text>
              </View>
            ) : null}
          </View>
          {filesOpen() ? (
            <View class="pt-1 border-t border-border/50 gap-1 min-w-0">
              <Each of={changedFiles().files} key={(f) => f.target}>
                {(f) => {
                  const ext = () => fileTypeBadge(f().target);
                  const cleanName = () => stripLeadingVerb(f().target);
                  const isExp = () => expandedTools().includes(f().id);
                  const clickable = () => f().has_detail || !!props.onInspectDiff;
                  return (
                    <View class="min-w-0">
                      <View
                        role={clickable() ? "button" : undefined}
                        onPress={
                          clickable()
                            ? () => (f().has_detail ? toggleToolDetail(f().id) : props.onInspectDiff?.(cleanName()))
                            : undefined
                        }
                        style={clickable() ? continuousSurface(6) : undefined}
                        class={`w-full flex-row items-center gap-1.5 py-0.5 min-w-0 ${
                          clickable() ? "px-1.5 -mx-1.5 hover:bg-muted/60 active:bg-accent/70" : ""
                        }`}
                      >
                        {ext() ? (
                          <Text class={`shrink-0 text-[10px] font-mono font-semibold ${fileBadgeColor(ext()!.tone)}`}>
                            {ext()!.label}
                          </Text>
                        ) : null}
                        <Text class="shrink min-w-0 text-[13px] font-medium text-foreground/90 line-clamp-1">
                          {cleanName()}
                        </Text>
                        {f().added > 0 ? (
                          <Text class="shrink-0 text-xs font-mono text-emerald-600">+{f().added}</Text>
                        ) : null}
                        {f().removed > 0 ? (
                          <Text class="shrink-0 text-xs font-mono text-destructive">-{f().removed}</Text>
                        ) : null}
                        {clickable() ? (
                          <Icon name={isExp() ? "chevron-down" : "chevron-right"} size={11} tone="muted" />
                        ) : null}
                      </View>
                      {isExp() ? renderDetailBox(() => f().id, cleanName) : null}
                    </View>
                  );
                }}
              </Each>
            </View>
          ) : null}
        </View>
      ) : null}
    </View> : null}</>
  );
}
