import { expect, test } from "nsh/test";
import { usageDetails } from "./usage";

test("usage keeps unknown counters separate from zero, bytes and context occupancy", () => {
  const text = usageDetails({ prompt_bytes: 2, cache_read_tokens: 0, context_used: 123, first_text_ms: 0 });
  expect(text.includes("提示文本 2 B")).toBe(true);
  expect(text.includes("输入 未知")).toBe(true);
  expect(text.includes("读取 0 · 写入 未知")).toBe(true);
  expect(text.includes("上下文占用 123 Token")).toBe(true);
  expect(text.includes("首字 0 ms")).toBe(true);
});

test("usage shows the recorded conditions independently of call counts", () => {
  const text = usageDetails({ conditions: { access: "danger", terminal: "on", tools: ["tomo_terminal"] }, tool_calls: 0 });
  expect(text.includes("危险模式 · Tomo 终端已授权")).toBe(true);
  expect(text.includes("Tomo 工具 1 项 · terminal")).toBe(true);
  expect(text.includes("工具调用 0 次")).toBe(true);
  expect(usageDetails({ prompt_bytes: 2 }).includes("本轮权限")).toBe(false);
});
