import { computed, effect, signal } from "nsh";
import { motionInWindow, onActivityTick } from "./ui/motion";
import { locale } from "./i18n";
import { statusLabel, word } from "./collabText";
import type { RunSummary, RunEvent, Verdict, RunStatus, Resolution } from "./types";

const terms = {
  thinking: ["思考中", "Thinking"],
  writing: ["正在回复", "Writing"],
  working: ["处理中", "Working"],
  checkpoint: ["记录进度", "Progress saved"],
  review: ["独立复核", "Independent review"],
  revision: ["修订", "Revision"],
  pass: ["复核通过", "Verified"],
  revise: ["需修订", "Changes needed"],
  blocked: ["待核实", "Unverified"],
  update: ["收到补充", "Update received"],
  stop_loss: ["预算暂停", "Budget paused"],
  handoff: ["接手", "Handoff"],
  handoff_pending: ["交接中", "Transferring"],
  resume: ["继续上次任务", "Resumed"],
  retry: ["恢复任务", "Retry"],
  reconnecting: ["等待重连", "Reconnecting"],
  reconnected: ["已恢复", "Recovered"],
  peer_reply: ["收到同伴答复", "Peer replied"],
  failed_step: ["执行中断", "Step failed"],
  sent: ["传话给", "Sent to"],
  received: ["收到消息", "Heard from"],
  engine_action: ["引擎调用工具", "Engine tool call"],
  job_started: ["命令已启动", "Command started"],
  job_done: ["命令执行成功", "Command succeeded"],
  job_cancelled: ["命令已停止", "Command stopped"],
  job_error: ["命令执行失败", "Command failed"],
  quiet: ["无新进度", "No updates"],
  renewed: ["重新核对", "Rechecked"],
  verifiedAgain: ["复验通过", "Recheck passed"],
  returned: ["已退回修订", "Sent back"],
  checkingSource: ["正在核对依据", "Checking evidence"],
  saving: ["正在记录进度", "Saving progress"],
  sending: ["正在联系同伴", "Contacting a teammate"],
  assigning: ["正在安排协作", "Delegating"],
  asking: ["正在提问", "Preparing a question"],
  answered: ["已收到答复", "Answer received"],
  evidenceTitle: ["已核对依据", "Evidence checked"],
  trail: ["执行记录", "Activity log"],
  originalRequest: ["原始要求", "Original request"],
  outcome: ["任务结果", "Result"],
  failure: ["停止原因", "Stopped because"],
  auth: ["需要重新登录", "Sign-in required"],
  permission: ["权限受限", "Permission denied"],
  missing: ["找不到本地引擎", "Engine unavailable"],
  catalog: ["模型列表暂不可用", "Model list unavailable"],
  model: ["所选模型不可用", "Selected model unavailable"],
  provider: ["模型服务异常", "Provider error"],
  capacity: ["模型额度或速率受限", "Usage or rate limit"],
  timeout: ["等待输出超时", "Activity timed out"],
  limit: ["执行时间或上下文到达上限", "Time or context limit"],
  transport: ["连接中断", "Connection lost"],
  evidence: ["依据不足或已失效", "Evidence missing or out of date"],
  empty: ["没有收到有效回复", "No answer received"],
  review_stopped: ["复核未完成", "Review incomplete"],
  unknown: ["执行失败", "Execution failed"],
  inReview: ["复核中", "Reviewing"],
  inRevision: ["修订中", "Revising"],
  previous: ["已有后续尝试", "Retried separately"],
  recovered: ["中断后已恢复", "Recovered"],
  recovering: ["恢复中", "Recovering"],
  retryDone: ["已恢复", "Recovered"],
  partialFailure: ["部分异常", "Needs attention"],
  source: ["源码", "Source"],
  quote: ["原文", "Quote"],
  command: ["命令", "Command"],
} as const;

export function eventLabel(kind: string) {
  if (kind === "restarted" || kind === "steered" || kind === "delivered") return word(kind);
  return terms[kind as keyof typeof terms]?.[locale() === "zh" ? 0 : 1] || statusLabel(kind);
}

export function stageLabel(stage: string) {
  const retry = stage.match(/^稍后重连 · (catalog|transport|timeout|empty)$/);
  if (retry) return eventLabel(retry[1]) + " · " + eventLabel("reconnecting");
  if (stage === "正在重新连接…") return locale() === "zh" ? stage : "Reconnecting…";
  const tool = stage.match(/\btomo_(handoff|retry|checkpoint|verify|ask_user|delegate|send|tasks)\b/)?.[1];
  switch (tool) {
    case "handoff": return eventLabel("handoff_pending");
    case "verify": return eventLabel("checkingSource");
    case "checkpoint": return eventLabel("saving");
    case "retry": return eventLabel("retry");
    case "delegate": return eventLabel("assigning");
    case "ask_user": return eventLabel("asking");
    case "send": return eventLabel("sending");
    case "tasks": return word("progress");
    default: return stage;
  }
}

// Short causes fit alongside the member and the title in compact cards.
// Unknown errors keep the normal status and original text.
export function issueLabel(issue?: string) {
  const zh = locale() === "zh";
  switch (issue) {
    case "permission": return zh ? "权限受限" : "Access denied";
    case "auth": return zh ? "需登录" : "Sign in";
    case "timeout": return zh ? "等待超时" : "Timed out";
    case "transport": return zh ? "连接中断" : "Disconnected";
    case "catalog": return zh ? "列表不可用" : "No model list";
    case "model": return zh ? "模型不可用" : "Model unavailable";
    case "provider": return zh ? "服务异常" : "Service error";
    case "capacity": return zh ? "用量受限" : "Rate or quota";
    case "balance": return zh ? "余额不足" : "No balance";
    case "missing": return zh ? "缺少引擎" : "Missing engine";
    case "empty": return zh ? "无有效回复" : "No reply";
    default: return "";
  }
}

export function verdictLabel(verdict?: Verdict, status?: string, round = 1, forwarded = false, issue?: string) {
  if (verdict === "pass" && status === "done" && round > 1) return eventLabel("verifiedAgain");
  if (verdict === "revise" && status === "done" && forwarded) return eventLabel("returned");
  if (verdict && (status === "done" || status === "error")) return eventLabel(verdict);
  if (status === "error" && issue) return issueLabel(issue) || statusLabel(status);
  return statusLabel(status);
}

export function eventLine(event: RunEvent) {
  const d = event.detail || "";
  if (event.kind === "retry" && d === "evidence") return eventLabel("renewed") + " · " + eventLabel(d);
  if (event.kind === "verified" && d) return eventLabel(d);
  if (event.kind === "handoff") return d + " → " + event.alias;
  if (event.kind === "error" && d) return eventLabel(d);
  if (event.kind === "interrupted") return statusLabel(event.kind);
  if (event.kind === "waiting_children" && d === "terminal") return word("waitingJobs");
  const detail = (event.kind === "retry" || event.kind === "failed_step" || event.kind === "blocked") && d
    ? eventLabel(d) : d;
  return [eventLabel(event.kind), detail].filter(Boolean).join(" · ");
}

export function eventTime(iso: string) {
  const t = new Date(iso);
  return Number.isFinite(t.getTime()) ? [t.getHours(), t.getMinutes(), t.getSeconds()]
    .map((n) => String(n).padStart(2, "0")).join(":") : "";
}

export function quietMinutes(status: string | undefined, at: string | undefined, now: number) {
  if (!at || !["running", "working"].includes(status || "")) return 0;
  const gap = now - Date.parse(at);
  return gap >= 120000 ? Math.floor(gap / 60000) : 0;
}

export function quietLabel(minutes: number) {
  return locale() === "zh" ? `${minutes} 分钟无新进度` : `No updates for ${minutes} min`;
}

export function resultStatus(r: { status: string; resolution?: Resolution; failures?: number }) {
  if (r.failures) return "error";
  if (r.resolution) return r.resolution === "recovered" ? "done" : "working";
  return r.status;
}

export function resultLabel(r: { status: string; resolution?: Resolution; failures?: number }) {
  if (r.failures && r.status === "done") return eventLabel("partialFailure");
  if (r.resolution) return eventLabel(r.resolution);
  return statusLabel(r.status);
}

export function progressLabel(r: RunSummary & { resolution?: Resolution; failures?: number }, now: number) {
  if (r.resolution || r.failures) return resultLabel(r);
  if (r.question) return statusLabel("waiting_input");
  if (r.approval_count) return statusLabel("waiting_approval");
  const quiet = quietMinutes(r.status, r.activity_at, now);
  if (quiet) return quietLabel(quiet);
  if (r.status === "running" && r.activity) {
    if (r.activity === "handoff_pending") return eventLabel(r.activity);
    if (r.phase) return eventLabel(r.phase === "review" ? "inReview" : "inRevision");
    if (r.activity === "thinking" || r.activity === "writing" || r.activity === "working")
      return eventLabel(r.activity);
  }
  if (r.status === "waiting_dependencies" && r.peer_label) return word("peerWaiting") + " · " + r.peer_label;
  return verdictLabel(r.verdict, r.status, r.round, !!r.next_phase_id, r.issue);
}

// Timers exist only while a visible component monitors active work.
export function activityClock(live: () => boolean) {
  const now = signal(Date.now());
  const motion = motionInWindow();
  const shown = computed(() => live() && motion.visible());
  effect(() => {
    if (shown()) return onActivityTick(value => now.set(value));
  });
  return now;
}
