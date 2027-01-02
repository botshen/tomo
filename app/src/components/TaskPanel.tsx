import { computed, effect, List, Scroll, signal, Text, View, type ListRef } from "nsh";
import { budgetUsage } from "../budget";
import { RunAvatar } from "./Avatar";
import { ToolbarAction, hint } from "../ui/Actions";
import { TextView } from "nsh/base";
import { fetchRoomPolicy, fetchRunHistory, fetchRunTree, resumeRun, type RepoPolicy } from "../api";
import { terminalAPI, type LocalTerminal } from "../terminal";
import { idleCallers, plainPreview } from "../collaboration";
import { failureText, statusDotClass, statusLabel, word } from "../collabText";
import { local } from "../i18n";
import type { Message, Room, RunListItem, RunRecord } from "../types";
import { activityClock, eventLabel, progressLabel, resultLabel, resultStatus } from "../activity";
import { TaskTrail } from "./TaskTrail";
import { ChangesButton } from "./Changes";
import { ExecutionDetails } from "./ExecutionDetails";
import { ReviewCommand, RunStopButton } from "./RunControls";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { engineShortBadge, isDirectApiEngine, summarizeRoomTraces } from "../workflows";

type WorkbenchTab = "tasks" | "changes" | "trace";

function formatCompactCount(n: number): string {
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + "M";
  if (n >= 1_000) return (n / 1_000).toFixed(1) + "k";
  return String(n);
}

export function TaskPanel(props: {
  room: () => Room | undefined;
  rooms: () => Room[];
  messages?: () => Message[];
  onPeek: (id: string, runId?: string) => void;
  onDetach: (id: string) => void;
  onQuote: import("../diffQuote").AddDiffQuote;
  onClose: () => void;
  onReview: () => void;
  onTerminal: (item: LocalTerminal) => void;
  canTile: () => boolean;
  onTile: (runs: RunRecord[]) => void;
  initialRun?: () => string;
  terminalRevision: () => number;
}) {
  let list: ListRef | null = null;
  const tab = signal<WorkbenchTab>("tasks");
  const policy = signal<RepoPolicy>({ active: false });
  const roots = signal<RunListItem[]>([]);
  const historyError = signal("");
  const treeError = signal("");
  const loaded = signal(false);
  const tree = signal<RunRecord[]>([]);
  const selected = signal(props.initialRun?.() ?? "");
  effect(() => {
    const requested = props.initialRun?.();
    if (requested) selected.set(requested);
  });
  const expanded = signal<Record<string, boolean>>({});
  const toggle = (id: string) => expanded.update((all) => ({ ...all, [id]: !all[id] }));
  const live = (run: RunRecord) => !["done", "error", "interrupted", "cancelled"].includes(run.status);
  const now = activityClock(() => tree().some(live));
  const details = (run: RunRecord) =>
    (run.room_id !== props.room()?.id && run.question) || failureText(run.error, run.issue) || run.result || "";
  const label = (r: RunRecord) => {
    // Heartbeats refresh the room summary without adding a history event.
    // Use them for the clock instead of refetching the tree on every pulse.
    const latest = live(r)
      ? (props
          .rooms()
          .find((room) => room.id === r.room_id)
          ?.active_runs?.find((x) => x.id === r.id) ?? r)
      : r;
    const progress = progressLabel(latest, now());
    const total = latest.total ?? 0;
    return total ? progress + " · " + (total - (latest.remaining ?? 0)) + "/" + total : progress;
  };
  const long = (run: RunRecord) =>
    !!run.resolution ||
    !!run.events?.length ||
    run.title.length > 42 ||
    details(run).length > 60 ||
    details(run).split("\n").length > 3;
  const issue = signal("");
  const refreshing = signal(false);
  const terminals = signal<LocalTerminal[]>([]);
  const hasJobs = computed(() => tree().some((r) => r.jobs?.length));
  effect(() => {
    if (!hasJobs()) return;
    props.terminalRevision();
    let live = true;
    void terminalAPI
      .list("")
      .then((out) => {
        if (live) terminals.set(out.terminals);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  });
  const id = computed(() => props.room()?.id ?? "");
  const focus = computed(() => roots().find((r) => r.id === selected()) ?? roots()[0]);
  const rootId = computed(() => focus()?.root_id ?? "");
  // Separate list changes from the selected task's events. A tool call
  // elsewhere on the desktop must not reload this room's entire history.
  const historyRevision = computed(() => {
    const room = props.room();
    return [
      room?.last_run_id,
      room?.resolution,
      room?.status,
      ...(room?.active_runs ?? []).map((x) => [x.id, x.member_id, x.status].join()),
    ].join("|");
  });
  const treeRevision = computed(() => {
    const root = rootId();
    if (!root) return "";
    const ticks: string[] = [];
    for (const room of props.rooms()) {
      for (const x of room.active_runs ?? []) {
        if (x.root_id !== root) continue;
        ticks.push(
          [
            x.id,
            x.member_id,
            x.activity_seq,
            x.status,
            x.step,
            x.remaining,
            x.job_count,
            x.approval_count,
            x.pending,
            x.question,
          ].join(),
        );
      }
    }
    return ticks.sort().join("|");
  });
  const repairRevision = computed(() =>
    props
      .rooms()
      .filter((r) => r.resolution)
      .map((r) => [r.id, r.last_run_id, r.resolution].join())
      .sort()
      .join("|"),
  );
  effect(() => {
    id();
    roots.set([]);
    loaded.set(false);
    issue.set("");
    expanded.set({});
    policy.set({ active: false });
  });
  effect(() => {
    const roomId = id();
    const wd = props.room()?.work_dir;
    if (!roomId || !wd) {
      policy.set({ active: false });
      return;
    }
    const ctrl = new AbortController();
    void fetchRoomPolicy(roomId, ctrl.signal)
      .then((p) => {
        if (!ctrl.signal.aborted) policy.set(p);
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const memberEngine = (run: RunRecord) => {
    const rm = props.rooms().find((r) => r.id === run.room_id) ?? props.room();
    return rm?.members.find((m) => m.id === run.member_id || m.alias === run.alias)?.engine;
  };
  const copyRooms = computed(() => {
    const rid = id();
    if (!rid) return [];
    const treeRooms = new Set(tree().map((r) => r.room_id));
    return props.rooms().filter(
      (r) => !!r.copy_base && (r.id === rid || r.parent_id === rid || treeRooms.has(r.id)),
    );
  });
  const traceSummary = computed(() => summarizeRoomTraces(props.messages?.() ?? []));
  effect(() => {
    const roomId = id();
    historyRevision();
    repairRevision();
    if (!roomId) return;
    const request = new AbortController();
    void fetchRunHistory(roomId, request.signal)
      .then((runs) => {
        if (request.signal.aborted) return;
        historyError.set("");
        roots.set(runs);
        loaded.set(true);
      })
      .catch((e) => {
        if (!request.signal.aborted) historyError.set(String(e));
      });
    return () => request.abort();
  });
  effect(() => {
    const root = rootId();
    tree.set([]);
    treeError.set("");
    if (root) list?.scrollToOffset({ offset: 0, animated: false });
  });
  effect(() => {
    const root = rootId();
    if (!root) return;
    treeRevision();
    repairRevision();
    const request = new AbortController();
    void fetchRunTree(root, request.signal)
      .then((runs) => {
        if (request.signal.aborted) return;
        const byId = new Map(runs.map((r) => [r.id, r]));
        const flat: RunRecord[] = [];
        const add = (id: string) => {
          const item = byId.get(id);
          if (!item) return;
          byId.delete(id);
          flat.push(item);
          for (const child of item.children ?? []) add(child);
        };
        add(root);
        treeError.set("");
        tree.set(flat);
      })
      .catch((e) => {
        if (!request.signal.aborted) treeError.set(String(e));
      });
    return () => request.abort();
  });
  const resume = async (run: RunRecord) => {
    if (refreshing()) return;
    refreshing.set(true);
    try {
      await resumeRun(run.id);
      selected.set("");
      props.onClose();
    } catch (e) {
      issue.set(String(e));
    } finally {
      refreshing.set(false);
    }
  };

  return (
    <View class="flex-1 w-full bg-sidebar border-l border-sidebar-border">
      <View class="shrink-0 h-[58px] pl-4 pr-3 flex-row items-center justify-between border-b border-border/80 bg-card">
        <Text class="flex-1 text-sm font-semibold text-foreground">{word("history")}</Text>
        <ToolbarAction label={word("closePane")} icon="close" onPress={props.onClose} />
      </View>
      <View class="shrink-0 px-3 py-2 border-b border-border/60 bg-card/70 flex-row gap-1">
        {(["tasks", "changes", "trace"] as WorkbenchTab[]).map((key) => {
          const active = () => tab() === key;
          const badge = () =>
            key === "changes"
              ? copyRooms().length
              : key === "trace"
                ? traceSummary().toolCalls
                : 0;
          const labelText = () =>
            key === "tasks"
              ? local("进度", "Tasks")
              : key === "changes"
                ? local("改动", "Changes")
                : local("轨迹与策略", "Trace");
          return (
            <View
              role="button"
              accessibilityLabel={labelText()}
              accessibilityState={{ selected: active() }}
              onPress={() => tab.set(key)}
              style={continuousSurface(8)}
              class={`flex-1 h-7 px-2 flex-row items-center justify-center gap-1 ${
                active() ? "bg-foreground/10" : "hover:bg-foreground/5 active:bg-accent"
              }`}
            >
              <Text class={`text-xs font-medium line-clamp-1 ${active() ? "text-foreground" : "text-muted-foreground"}`}>
                {labelText()}
              </Text>
              {badge() > 0 ? (
                <View style={continuousSurface(5)} class="px-1 py-0.5 bg-foreground/8">
                  <Text class="text-[10px] font-mono text-muted-foreground">{badge()}</Text>
                </View>
              ) : null}
            </View>
          );
        })}
      </View>
      {tab() === "changes" ? (
        <Scroll class="flex-1 overflow-hidden" contentClass="p-3.5 gap-3">
          {copyRooms().length === 0 ? (
            <View class="items-center justify-center py-14 px-4 gap-2.5">
              <Icon name="diff" size={22} tone="muted" />
              <Text class="text-[13px] font-medium text-foreground">
                {local("当前暂无隔离改动副本", "No isolated Git copies yet")}
              </Text>
              <Text class="text-xs text-muted-foreground text-center">
                {local(
                  "开启「隔离副本」权限并委派写代码任务后，所有文件 Diff 与一键审阅卡片会集中汇总在这里。",
                  "Enable Isolated Copies in room settings to inspect file diffs and review changes side-by-side here.",
                )}
              </Text>
            </View>
          ) : (
            <Each of={copyRooms()} key={(r) => r.id}>
              {(copy) => (
                <View
                  style={continuousSurface(14)}
                  class="bg-card border border-border/75 p-3 gap-2"
                >
                  <View class="flex-row items-center gap-2">
                    <Icon name="branch" size={14} tone="foreground" />
                    <Text class="flex-1 text-[13px] font-semibold text-foreground line-clamp-1">
                      {copy().title}
                    </Text>
                    <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(copy().status)}`} />
                  </View>
                  <Text class="text-xs font-mono text-muted-foreground line-clamp-1">
                    {word("copyMode")} · {copy().copy_base?.slice(0, 8)}
                  </Text>
                  <View class="flex-row items-center gap-2 pt-0.5">
                    <ChangesButton onQuote={props.onQuote} room={copy} />
                    {copy().id !== id() ? (
                      <View
                        role="button"
                        onPress={() => props.onPeek(copy().id)}
                        style={continuousSurface(8)}
                        class="h-7 px-2.5 bg-muted flex-row items-center gap-1 hover:bg-accent"
                      >
                        <Text class="text-xs font-medium text-foreground">{word("peek")}</Text>
                        <Icon name="chevron-right" size={12} tone="muted" />
                      </View>
                    ) : null}
                  </View>
                </View>
              )}
            </Each>
          )}
        </Scroll>
      ) : tab() === "trace" ? (
        <Scroll class="flex-1 overflow-hidden" contentClass="p-3.5 gap-3">
          <View style={continuousSurface(14)} class="bg-card border border-border/75 p-3 gap-2">
            <View class="flex-row items-center justify-between">
              <Text class="text-xs font-semibold text-foreground">
                {local("仓库策略门禁 (.tomo/policy.json)", "Repo Policy (.tomo/policy.json)")}
              </Text>
              <View
                style={continuousSurface(6)}
                class={`px-1.5 py-0.5 ${
                  policy().parse_error
                    ? "bg-destructive/15"
                    : policy().active
                      ? "bg-emerald-500/12"
                      : "bg-muted"
                }`}
              >
                <Text
                  class={`text-[10px] font-medium ${
                    policy().parse_error
                      ? "text-destructive"
                      : policy().active
                        ? "text-emerald-600"
                        : "text-muted-foreground"
                  }`}
                >
                  {policy().parse_error
                    ? local("配置异常", "Invalid")
                    : policy().active
                      ? policy().deny_commands?.length || policy().ask_first?.length || policy().protected_paths?.length
                        ? local("已生效 · 命令门禁", "Active · Command Gates")
                        : local("已生效 · 策略规则", "Active · Rules")
                      : local("未配置", "Off")}
                </Text>
              </View>
            </View>
            {policy().parse_error ? (
              <Text class="text-xs text-destructive">{policy().parse_error}</Text>
            ) : policy().active ? (
              <View class="gap-1">
                {policy().deny_commands?.length ? (
                  <Text class="text-xs text-destructive">
                    {local("禁止命令：", "Deny: ")}
                    {policy().deny_commands!.join(" · ")}
                  </Text>
                ) : null}
                {policy().ask_first?.length ? (
                  <Text class="text-xs text-amber-600">
                    {local("需审批：", "Ask-first: ")}
                    {policy().ask_first!.join(" · ")}
                  </Text>
                ) : null}
                {policy().protected_paths?.length ? (
                  <Text class="text-xs text-muted-foreground">
                    {local("受保护路径：", "Protected: ")}
                    {policy().protected_paths!.join(" · ")}
                  </Text>
                ) : null}
                {policy().rules?.length ? (
                  <Text class="text-xs text-muted-foreground">
                    {local("注入规则：", "Rules: ")}
                    {policy().rules!.length}
                  </Text>
                ) : null}
                {policy().max_repeat_steps ? (
                  <Text class="text-xs text-muted-foreground">
                    {local("重复步数上限：", "Max repeat steps: ")}
                    {policy().max_repeat_steps}
                  </Text>
                ) : null}
                <Text class="text-[11px] text-muted-foreground/80 pt-0.5">
                  {local(
                    "命令门禁强制拦截 tomo_terminal；规则同步注入各引擎提示词。",
                    "Command gates enforce tomo_terminal; rules are also injected into engine prompts.",
                  )}
                </Text>
              </View>
            ) : (
              <Text class="text-xs text-muted-foreground">
                {local(
                  "在项目根目录创建 .tomo/policy.json 可配置 ask_first / deny_commands / protected_paths / rules 自动门禁。",
                  "Add .tomo/policy.json in your workspace to enforce ask_first, deny_commands, and repo rules.",
                )}
              </Text>
            )}
          </View>

          <View style={continuousSurface(14)} class="bg-card border border-border/75 p-3 gap-2">
            <Text class="text-xs font-semibold text-foreground">
              {local("本会话执行统计", "Session Execution Metrics")}
            </Text>
            <View class="flex-row flex-wrap gap-2">
              <View style={continuousSurface(8)} class="px-2.5 py-1.5 bg-muted/70">
                <Text class="text-[10px] text-muted-foreground">{local("输入 / 输出", "In / Out")}</Text>
                <Text class="text-xs font-mono font-medium text-foreground">
                  {formatCompactCount(traceSummary().inputTokens)} / {formatCompactCount(traceSummary().outputTokens)}
                </Text>
              </View>
              <View style={continuousSurface(8)} class="px-2.5 py-1.5 bg-muted/70">
                <Text class="text-[10px] text-muted-foreground">{local("工具调用", "Tools")}</Text>
                <Text class="text-xs font-mono font-medium text-foreground">
                  {traceSummary().toolCalls}
                </Text>
              </View>
              {traceSummary().cachedTokens > 0 ? (
                <View style={continuousSurface(8)} class="px-2.5 py-1.5 bg-muted/70">
                  <Text class="text-[10px] text-muted-foreground">{local("缓存命中", "Cached")}</Text>
                  <Text class="text-xs font-mono font-medium text-emerald-600">
                    {formatCompactCount(traceSummary().cachedTokens)}
                  </Text>
                </View>
              ) : null}
              {traceSummary().compactions > 0 ? (
                <View style={continuousSurface(8)} class="px-2.5 py-1.5 bg-muted/70">
                  <Text class="text-[10px] text-muted-foreground">{local("上下文折叠", "Compactions")}</Text>
                  <Text class="text-xs font-mono font-medium text-foreground">
                    {traceSummary().compactions}
                  </Text>
                </View>
              ) : null}
            </View>
          </View>

          {traceSummary().tracedMessages.length === 0 ? (
            <View class="items-center justify-center py-8 gap-2">
              <Icon name="history" size={20} tone="muted" />
              <Text class="text-xs text-muted-foreground">
                {local("暂无工具调用或请求诊断轨迹", "No tool or request traces yet")}
              </Text>
            </View>
          ) : (
            <Each of={traceSummary().tracedMessages.slice(0, 12)} key={(m) => m.id}>
              {(msg) => (
                <View style={continuousSurface(14)} class="bg-card border border-border/75 p-3 gap-1.5">
                  <View class="flex-row items-center gap-1.5">
                    <Text class="flex-1 text-xs font-semibold text-foreground line-clamp-1">
                      {msg().author_name}
                    </Text>
                    {engineShortBadge(msg().engine) ? (
                      <View
                        style={continuousSurface(5)}
                        class={`px-1.5 py-0.5 ${isDirectApiEngine(msg().engine) ? "bg-amber-500/12" : "bg-foreground/6"}`}
                      >
                        <Text
                          class={`text-[10px] font-medium ${isDirectApiEngine(msg().engine) ? "text-amber-600" : "text-muted-foreground"}`}
                        >
                          {engineShortBadge(msg().engine)}
                        </Text>
                      </View>
                    ) : null}
                    <Text class="text-[10px] font-mono text-muted-foreground">
                      {msg().created_at.slice(11, 19)}
                    </Text>
                  </View>
                  {msg().error ? (
                    <Text class="text-xs text-destructive line-clamp-2">{msg().error}</Text>
                  ) : null}
                  {msg().trace ? <ExecutionDetails message={msg} /> : null}
                </View>
              )}
            </Each>
          )}
        </Scroll>
      ) : (
      <List
        ref={(el) => {
          list = el;
        }}
        testID="task-history"
        each={roots().length > 1 ? roots() : []}
        keyExtractor={(run) => run.id}
        estimatedItemSize={52}
        class="flex-1 overflow-hidden"
        contentStyle={{ paddingHorizontal: 14, paddingVertical: 12, gap: 4 }}
        header={() => (
          <View class="gap-3 pb-1">
            {historyError() || treeError() || issue() ? (
              <Text class="text-xs text-destructive">{historyError() || treeError() || issue()}</Text>
            ) : null}
            {!focus() ? (
              loaded() && !historyError() ? (
                <View class="items-center justify-center h-56 gap-3">
                  <Icon name="history" size={24} tone="muted" />
                  <Text class="text-[13px] text-muted-foreground">{word("emptyTasks")}</Text>
                </View>
              ) : null
            ) : (
              <View class="gap-2">
                <View class="flex-row items-center justify-between">
                  <Text class="text-xs font-medium text-muted-foreground">{word("progress")}</Text>
                  {props.canTile() && tree().length > 1 && tree()[0].id === focus()?.root_id ? (
                    <View
                      role="button"
                      accessibilityLabel={word("taskTiles")}
                      onPress={() => props.onTile(tree())}
                      style={continuousSurface(8)}
                      class="h-7 px-2.5 flex-row items-center gap-1.5 bg-sidebar-accent justify-center active:bg-accent"
                    >
                      <Icon name="columns" size={12} tone="foreground" />
                      <Text class="text-xs font-medium text-foreground">{word("taskTiles")}</Text>
                    </View>
                  ) : null}
                </View>
                <Each of={tree()} key={(x) => x.id}>
                  {(run) => (
                    <View
                      style={{ ...continuousSurface(14), marginLeft: Math.min(3, run().depth) * 11 }}
                      class="gap-2 bg-card border border-border/75 p-3"
                    >
                      <View class="flex-row items-center gap-1">
                        <View
                          role={long(run()) ? "button" : undefined}
                          accessibilityLabel={
                            long(run())
                              ? (expanded()[run().id] ? word("showLess") : eventLabel("trail")) +
                                " " +
                                run().title
                              : undefined
                          }
                          onPress={() => {
                            if (long(run())) toggle(run().id);
                          }}
                          style={continuousSurface(8)}
                          class={`flex-row flex-1 min-w-0 gap-1.5 items-center py-0.5 ${long(run()) ? "hover:bg-muted active:bg-accent" : ""}`}
                        >
                          <RunAvatar rooms={props.rooms} run={run} size={24} />
                          <Text class="shrink min-w-0 text-[13px] text-foreground font-medium line-clamp-1">
                            {run().alias}
                          </Text>
                          {engineShortBadge(memberEngine(run())) ? (
                            <View
                              style={continuousSurface(5)}
                              class={`shrink-0 px-1.5 py-0.5 ${isDirectApiEngine(memberEngine(run())) ? "bg-amber-500/12" : "bg-foreground/6"}`}
                            >
                              <Text
                                class={`text-[10px] font-medium ${isDirectApiEngine(memberEngine(run())) ? "text-amber-600" : "text-muted-foreground"}`}
                              >
                                {engineShortBadge(memberEngine(run()))}
                              </Text>
                            </View>
                          ) : null}
                          <View class="flex-1" />
                          <View
                            class={`w-1.5 h-1.5 rounded-full ${run().next_phase_id ? "bg-slate-300" : run().proof_stale || run().host_outcome === "needs_verification" || run().verdict === "revise" ? "bg-amber-500" : statusDotClass(run().question ? "waiting_input" : resultStatus(run()))}`}
                          />
                          <Text
                            class={`text-xs max-w-[54%] line-clamp-1 font-medium ${run().proof_stale || run().host_outcome === "needs_verification" ? "text-amber-600" : run().resolution === "recovering" ? "text-sky-600" : run().resolution === "recovered" || run().verdict === "pass" ? "text-emerald-600" : run().verdict === "revise" && !run().next_phase_id ? "text-amber-600" : run().error ? "text-destructive" : "text-muted-foreground"}`}
                          >
                            {run().proof_stale
                              ? local("证据已失效", "Proof stale")
                              : run().host_outcome === "needs_verification" && run().status === "done"
                                ? local("待核实", "Needs verification")
                                : label(run())}
                          </Text>
                          {long(run()) ? (
                            <Icon
                              name={expanded()[run().id] ? "chevron-down" : "chevron-right"}
                              size={12}
                              tone="muted"
                            />
                          ) : null}
                        </View>
                        {live(run()) ? (
                          <View class="flex-row items-center gap-1.5">
                            <ReviewCommand run={run} onReview={props.onReview} />
                            <RunStopButton variant="task" rooms={props.rooms} run={run} onError={(s) => issue.set(s)} />
                          </View>
                        ) : null}
                      </View>
                      {run().room_id !== id() ? (
                        <View class="flex-row items-center gap-1.5">
                          <View
                            role="button"
                            accessibilityLabel={word("peek") + " " + run().title}
                            onPress={() => props.onPeek(run().room_id, run().id)}
                            style={continuousSurface(8)}
                            class="flex-1 min-w-0 flex-row items-center gap-1 hover:bg-muted active:bg-accent"
                          >
                            <Text
                              class={`flex-1 text-[13px] text-foreground font-medium ${expanded()[run().id] ? "" : "line-clamp-2"}`}
                            >
                              {run().title}
                            </Text>
                            <Icon name="chevron-right" size={13} tone="muted" />
                          </View>
                          {props.rooms().find((r) => r.id === run().room_id)?.last_run_id === run().id ? (
                            <View
                              role="button"
                              accessibilityLabel={word("detach") + " " + run().title}
                              onPress={() => props.onDetach(run().room_id)}
                              style={continuousSurface(8)}
                              tooltip={hint(word("detach"))}
                              class="w-7 h-7 items-center justify-center hover:bg-muted active:bg-accent"
                            >
                              <Icon name="window" size={13} tone="muted" />
                            </View>
                          ) : null}
                        </View>
                      ) : (
                        <Text class="text-[13px] font-medium text-foreground line-clamp-2">{run().title}</Text>
                      )}
                      {!expanded()[run().id] && !run().resolution && details(run()) ? (
                        <Text
                          class={`text-[13px] line-clamp-3 ${run().error ? "text-destructive" : "text-muted-foreground"}`}
                        >
                          {plainPreview(details(run()))}
                        </Text>
                      ) : null}
                      {run().events?.length ? (
                        <TaskTrail run={run} expanded={() => !!expanded()[run().id]} />
                      ) : null}
                      {expanded()[run().id] && !run().parent_id && run().goal && run().goal !== run().title ? (
                        <View class="gap-1 pt-2 border-t border-border/60">
                          <Text class="text-xs text-muted-foreground font-medium">
                            {eventLabel("originalRequest")}
                          </Text>
                          <Text class="text-[13px] text-foreground">{run().goal}</Text>
                        </View>
                      ) : null}
                      {expanded()[run().id] && details(run()) ? (
                        <View class="gap-1 pt-2 border-t border-border/60">
                          <Text class="text-xs text-muted-foreground font-medium">
                            {run().error
                              ? eventLabel("failure")
                              : run().question
                                ? statusLabel("waiting_input")
                                : eventLabel("outcome")}
                          </Text>
                          <TextView markdown={details(run())} selectable />
                        </View>
                      ) : null}
                      {!run().parent_id && (run().token_limit || run().budget_reason) ? (
                        <View class="gap-1 border-l border-border pl-2">
                          <Text class="text-[11px] leading-[17px] text-muted-foreground">{budgetUsage(run())}</Text>
                          {run().budget_reason ? <Text class="text-xs text-amber-600">{run().budget_reason}</Text> : null}
                        </View>
                      ) : null}
                      <Each of={run().jobs ?? []} key={(job) => job.id}>
                        {(job) => {
                          const item = () =>
                            terminals().find((t) => t.id === job().id && t.owner_run === run().id);
                          const status = () =>
                            job().status === "done" || job().status === "error"
                              ? word("exitLabel") + " " + job().exit_code
                              : statusLabel(job().status);
                          return (
                            <View
                              role={item() ? "button" : undefined}
                              accessibilityLabel={word("openJob") + " " + job().title}
                              onPress={() => {
                                const current = item();
                                if (current) props.onTerminal(current);
                              }}
                              style={continuousSurface(10)}
                              class="flex-row items-center gap-2 py-2 px-2.5 bg-muted active:bg-accent"
                            >
                              <Icon name="terminal" size={12} tone="foreground" />
                              <Text class="text-xs flex-1 text-foreground line-clamp-1">{job().title}</Text>
                              <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(job().status)}`} />
                              <Text class="text-xs font-mono text-muted-foreground">{status()}</Text>
                              {item() ? <Icon name="chevron-right" size={12} tone="muted" /> : null}
                            </View>
                          );
                        }}
                      </Each>
                      {props.rooms().find((r) => r.id === run().room_id)?.copy_base ? (
                        <View class="self-start">
                          <ChangesButton
                            onQuote={props.onQuote}
                            room={() => props.rooms().find((r) => r.id === run().room_id)}
                          />
                        </View>
                      ) : null}
                      {run().room_id === id() &&
                      run().status === "interrupted" &&
                      !run().resolution &&
                      !run().replaced_by &&
                      !run().phase &&
                      !run().children?.length &&
                      props.room()?.last_run_id === run().id &&
                      idleCallers(props.room()).some((m) => m.id === run().member_id) ? (
                        <View
                          role="button"
                          onPress={() => void resume(run())}
                          style={continuousSurface(8)}
                          class="py-1.5 px-2.5 self-start bg-primary"
                        >
                          <Text class="text-xs font-medium text-primary-foreground">{word("resume")}</Text>
                        </View>
                      ) : null}
                    </View>
                  )}
                </Each>
              </View>
            )}
            {roots().length > 1 ? (
              <View class="pt-3 border-t border-sidebar-border">
                <Text class="text-xs font-medium text-muted-foreground">
                  {word("history")} · {roots().length}
                </Text>
              </View>
            ) : null}
          </View>
        )}
      >
        {(run) => (
          <View
            role="button"
            accessibilityLabel={word("history") + " " + run().title}
            accessibilityState={{ selected: focus()?.id === run().id }}
            onPress={() => {
              selected.set(run().id);
              list?.scrollToOffset({ offset: 0, animated: false });
            }}
            style={continuousSurface(10)}
            class={`flex-row items-center gap-2 px-2 h-[50px] ${focus()?.id === run().id ? "bg-sidebar-accent" : "hover:bg-sidebar-accent/65 active:bg-sidebar-accent"}`}
          >
            <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(resultStatus(run()))}`} />
            <View class="flex-1 min-w-0 gap-0.5">
              <Text class="text-xs font-medium text-foreground line-clamp-1">{run().title}</Text>
              <Text class="text-xs text-muted-foreground line-clamp-1">
                {run().alias} · {run().created_at.slice(0, 10)}
                {run().resolution || run().failures ? " · " + resultLabel(run()) : ""}
              </Text>
            </View>
            <Icon name="chevron-right" size={12} tone="muted" />
          </View>
        )}
      </List>
      )}
    </View>
  );
}
