import type { Message } from "./types";

export function usageDetails(u: NonNullable<Message["usage"]>): string {
  const lines: string[] = [];
  const c = u.conditions;
  if (c) {
    const access = { danger: "危险模式", shared: "项目共享", project: "项目默认", readonly: "只读", copy: "可写副本" };
    const terminal = { off: "未提供", ask: "逐次确认", on: "已授权" };
    lines.push(`本轮权限 · ${access[c.access]} · Tomo 终端${terminal[c.terminal]}`);
    lines.push(`Tomo 工具 ${c.tools.length} 项 · ${c.tools.map(name => name.replace(/^tomo_/, "")).join("、") || "无"}`);
    lines.push("比较提示词用量时，请保持模型、会话历史、权限和工具一致。");
  }
  if (u.prompt_bytes != null) lines.push(`Tomo 提示文本 ${u.prompt_bytes} B`);
  lines.push(`模型 Token  输入 ${u.input_tokens ?? "未知"} · 输出 ${u.output_tokens ?? "未知"}`);
  lines.push(`缓存 Token  读取 ${u.cache_read_tokens ?? "未知"} · 写入 ${u.cache_write_tokens ?? "未知"}`);
  if (u.context_used != null) lines.push(`上下文占用 ${u.context_used} Token`);
  const events: string[] = [];
  if (u.first_text_ms != null) events.push(`首字 ${u.first_text_ms} ms`);
  if (u.tool_calls != null) events.push(`工具调用 ${u.tool_calls} 次`);
  if (u.compactions != null) events.push(`压缩 ${u.compactions} 次`);
  if (events.length) lines.push(events.join(" · "));
  return lines.join("\n");
}
