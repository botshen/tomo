import type { BotMood } from "./botAppearance";
import type { Message, Room, RunSummary } from "./types";

function runMood(run?: RunSummary): BotMood | undefined {
  if (!run) return;
  if (run.status === "waiting_input" || run.status === "waiting_approval" || run.approval_count) return "waiting";
  if (run.status === "waiting_children" || run.status === "waiting_dependencies") return "working";
}

export function messageMood(message: Message, room?: Room): BotMood {
  if (message.error || message.status === "error") return "error";
  if (message.status !== "waiting" && message.status !== "streaming") return "idle";
  const status = runMood(room?.active_runs?.find(r => r.id === message.run_id));
  if (status) return status;
  if (message.trace?.tools?.some(tool => tool.state === "running") ||
      /^正在(执行|调用工具|处理工具结果|查阅源码|联系同伴)/.test(message.stage ?? "")) return "working";
  return message.status === "streaming" && message.content ? "speaking" : "thinking";
}

export function memberMood(memberId: string, messages: Message[], room?: Room): BotMood {
  const running = room?.active_runs?.find(r => r.member_id === memberId);
  const status = runMood(running);
  if (status) return status;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.author_kind !== "bot" || m.member_id !== memberId) continue;
    // A new run can appear before its first message. Never give it the
    // expression of an unrelated failure from the previous turn.
    if (running && m.run_id !== running.id) return "thinking";
    return messageMood(m);
  }
  return running ? "thinking" : "idle";
}
