import { expect, test } from "nsh/test";
import { messageUsageDetails, usageDetails } from "./usage";

test("turn details separate generation from averages and do not double-count overlapping tools", () => {
  const a = { id: "a", name: "read", state: "completed", started: "2027-01-02T00:00:01Z", elapsed_ms: 2000 };
  const b = { ...a, id: "b", started: "2027-01-02T00:00:02Z" };
  const m = {
    elapsed_ms: 10000, completion_tokens: 77136,
    usage: {
      output_tokens: 500, reasoning_tokens: 120, first_output_ms: 101, first_text_ms: 900,
      generation_tps: 110, generation_source: "stream" as const, generation_requests: 3, generation_samples: 2,
    },
    trace: { tools: [b, a] },
  };
  const text = messageUsageDetails(m, false);
  expect(text.includes("500 tok · 均速 50.0 tok/s")).toBe(true);
  expect(text.includes("含首包等待和工具调用")).toBe(true);
  expect(text.includes("生成速度 ≈110.0 tok/s · 流式观测 · 2/3 次请求")).toBe(true);
  expect(text.includes("工具耗时 3.0s")).toBe(true);
  expect(text.includes("首个输出 101 ms")).toBe(true);
  expect(text.includes("首字 900 ms")).toBe(true);
  expect(text.includes("输出中含思考 120 tok")).toBe(true);
  expect(messageUsageDetails({ ...m, trace: { ...m.trace, dropped: 1 } }, false).includes("工具耗时")).toBe(false);
  const native = messageUsageDetails({ usage: { generation_tps: 120, generation_source: "provider" } }, true);
  expect(native.includes("Generation 120.0 tok/s · server")).toBe(true);
  expect(native.includes("≈")).toBe(false);
});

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
