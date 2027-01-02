import { local } from "./i18n";
import type { BudgetProfile, RunRecord } from "./types";

export const defaultProfile: BudgetProfile = "coding";
export const profiles: BudgetProfile[] = ["daily", "coding", "deep"];
export const limits = {
  daily: { calls: 8, rounds: 2, minutes: 20, tokens: "400K" },
  coding: { calls: 24, rounds: 5, minutes: 90, tokens: "15M" },
  deep: { calls: 32, rounds: 10, minutes: 240, tokens: "50M" },
};
export function profileName(key: BudgetProfile) {
  return { daily: local("日常", "Daily"), coding: local("编程协作", "Coding"), deep: local("深度任务", "Deep") }[key];
}
export function profileHint(key: BudgetProfile, calls = limits[key].calls) {
  const p = limits[key];
  return local(
    `${p.tokens} Token · ${p.minutes} 分钟 · ${calls} 次派发 · 最多 ${p.rounds} 轮复核`,
    `${p.tokens} tokens · ${p.minutes} min · ${calls} dispatches · up to ${p.rounds} reviews`,
  );
}

export function budgetUsage(r: RunRecord) {
  const input = r.input_tokens ?? 0, read = r.cache_read_tokens ?? 0, write = r.cache_write_tokens ?? 0;
  const time = Math.floor((r.elapsed_ms ?? 0) / 60000);
  const total = (r.tokens_used ?? 0) + (r.token_limit ? " / " + r.token_limit : "");
  const lines = [
    local(`派发 ${r.used ?? 0}/${r.budget} · 活跃 ${time} 分钟`, `Dispatches ${r.used ?? 0}/${r.budget} · Active ${time} min`),
    total + " Token",
  ];
  if (input || r.output_tokens) {
    lines.push(local(`普通输入 ${input-read-write} · 缓存读 ${read} / 写 ${write} · 输出 ${r.output_tokens ?? 0}`,
      `Input ${input-read-write} · Cache read ${read} / write ${write} · Output ${r.output_tokens ?? 0}`));
  }
  if (r.estimated_usd || r.cost_limit_usd) {
    lines.push(local("预估费用 ", "Estimated ") + "$" + (r.estimated_usd ?? 0).toFixed(4)
      + (r.cost_limit_usd ? " / $" + r.cost_limit_usd : "") + (r.unpriced ? local("（部分）"," (partial)") : ""));
  } else if (r.unpriced) lines.push(local("缺少完整定价，按 Token 控制", "Pricing unavailable, token limit applies"));
  return lines.join("\n");
}
