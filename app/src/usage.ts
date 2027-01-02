import type { Message } from "./types";
import { formatFinalOutput, formatToolDuration, type ToolRecord } from "./ui/toolTrail";

// Count overlapping tools once. An incomplete trace cannot establish total wait.
function toolTime(tools: ToolRecord[]): number | undefined {
  if (!tools.length || tools.some((t) => !Number.isFinite(Date.parse(t.started)) || t.elapsed_ms == null || t.elapsed_ms < 0)) return;
  const intervals = tools.map((t) => ({ start: Date.parse(t.started), ms: t.elapsed_ms! })).sort((a, b) => a.start - b.start);
  let total = 0;
  let end = -Infinity;
  for (const t of intervals) {
    const until = t.start + t.ms;
    total += Math.max(0, until - Math.max(t.start, end));
    end = Math.max(end, until);
  }
  return total;
}

export function messageUsageDetails(m: Pick<Message, "elapsed_ms" | "completion_tokens" | "usage" | "trace">, english: boolean): string {
  const lines = [formatFinalOutput(m, english, true)];
  const u = m.usage;
  if (u?.generation_tps && Number.isFinite(u.generation_tps) && u.generation_tps > 0) {
    const native = u.generation_source === "provider";
    const source = native ? (english ? "server" : "服务端") : (english ? "observed" : "流式观测");
    const seen = u.generation_samples ?? 0, all = u.generation_requests ?? 0;
    const coverage = seen > 0 && seen < all ? ` · ${seen}/${all} ${english ? "requests" : "次请求"}` : "";
    lines.push(`${english ? "Generation" : "生成速度"} ${native ? "" : "≈"}${u.generation_tps.toFixed(1)} tok/s · ${source}${coverage}`);
  }
  const tools = m.trace?.tools ?? [];
  const ms = !m.trace?.dropped && (u?.tool_calls == null || u.tool_calls === tools.length) ? toolTime(tools) : undefined;
  if (ms != null) lines.push((english ? "Tool time " : "工具耗时 ") + formatToolDuration(ms));
  if (u) lines.push(usageDetails(u, english));
  return lines.filter(Boolean).join("\n");
}

export function usageDetails(u: NonNullable<Message["usage"]>, english = false): string {
  const lines: string[] = [];
  const unknown = english ? "unknown" : "未知";
  if (u.first_output_ms != null) lines.push((english ? "First output " : "首个输出 ") + u.first_output_ms + " ms");
  if (u.first_text_ms != null) lines.push((english ? "First text " : "首字 ") + u.first_text_ms + " ms");
  if (u.reasoning_tokens != null) lines.push((english ? "Reasoning included in output " : "输出中含思考 ") + u.reasoning_tokens + " tok");
  if (u.prompt_bytes != null) lines.push((english ? "Tomo prompt " : "Tomo 提示文本 ") + u.prompt_bytes + " B");
  lines.push(`${english ? "Input" : "模型 Token  输入"} ${u.input_tokens ?? unknown} · ${english ? "Output" : "输出"} ${u.output_tokens ?? unknown}`);
  lines.push(`${english ? "Cache read" : "缓存 Token  读取"} ${u.cache_read_tokens ?? unknown} · ${english ? "Write" : "写入"} ${u.cache_write_tokens ?? unknown}`);
  if (u.context_used != null) lines.push((english ? "Context " : "上下文占用 ") + u.context_used + " Token");
  const events: string[] = [];
  if (u.tool_calls != null) events.push(english ? `${u.tool_calls} tool calls` : `工具调用 ${u.tool_calls} 次`);
  if (u.compactions != null) events.push(english ? `${u.compactions} compactions` : `压缩 ${u.compactions} 次`);
  if (events.length) lines.push(events.join(" · "));
  const c = u.conditions;
  if (c) {
    const access = { danger: "危险模式", shared: "项目共享", project: "项目默认", readonly: "只读", copy: "可写副本" };
    const terminal = { off: "未提供", ask: "逐次确认", on: "已授权" };
    lines.push(english ? `Access · ${c.access} · Tomo terminal ${c.terminal}` : `本轮权限 · ${access[c.access]} · Tomo 终端${terminal[c.terminal]}`);
    const names = c.tools.map(name => name.replace(/^tomo_/, "")).join(english ? ", " : "、");
    lines.push(english ? `${c.tools.length} Tomo tools · ${names || "none"}` : `Tomo 工具 ${c.tools.length} 项 · ${names || "无"}`);
    lines.push(english ? "Compare prompts with the same model, history, permissions and tools." : "比较提示词用量时，请保持模型、会话历史、权限和工具一致。");
  }
  return lines.join("\n");
}
