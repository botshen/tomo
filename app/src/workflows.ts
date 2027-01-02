import type { WorkflowTemplate } from "./api";
import type { EngineKind, Member, Message, OpenAIEndpoint } from "./types";

export const OFFLINE_WORKFLOWS: WorkflowTemplate[] = [
  {
    id: "builtin:code-review",
    title: "交叉代码审查",
    title_en: "Cross-Model Code Review",
    description: "只读分片审阅近期改动，聚焦竞态/边界/回归风险，阻塞项打回修复后复审",
    description_en: "Read-only sharded code review focusing on races, edge cases, and regressions with re-verification",
    source: "builtin",
    mode: "review",
    tags: ["review", "readonly"],
    prompt:
      "请对当前工作区改动进行严格、独立的只读代码 Review（严禁改文件或执行写命令）：\n" +
      "1. 先按模块梳理本次改动范围与核心调用链，若改动文件较多请分片并行审查；\n" +
      "2. 重点排查：并发竞态与锁边界、错误处理与资源泄漏、向后兼容性、边界输入与安全越权；\n" +
      "3. 按「阻塞项 / 建议优化 / 验证结论」输出，每条问题必须给出精确文件路径与行号依据；\n" +
      "4. 若存在阻塞项，请明确给出最小修复方案并在修复后复核。",
  },
  {
    id: "builtin:bug-fix",
    title: "Bug 定位与修复闭环",
    title_en: "Bug Triage & Fix Loop",
    description: "先查证根因与复现路径，最小改动修复并补回归测试，最后独立复核",
    description_en: "Reproduce and trace root cause first, apply minimal fix with regression tests, then verify",
    source: "builtin",
    mode: "fix",
    tags: ["bug", "test"],
    prompt:
      "请按工程闭环定位并修复以下问题：\n" +
      "1. **根因定位**：先查阅源码与日志/测试复现现象，给出确凿根因证据，不要凭空猜测；\n" +
      "2. **最小修复**：仅修改与根因直接相关的代码，保持现有接口与风格一致；\n" +
      "3. **回归验证**：补充针对该 Bug 的自动化单测，运行全量相关测试（含 race/lint 检查）确认通过；\n" +
      "4. **交付说明**：简要汇报根因、改动文件清单与验证结果。\n\n问题描述：",
  },
  {
    id: "builtin:arch-review",
    title: "多模型架构与方案评审",
    title_en: "Multi-Model Architecture Review",
    description: "并行委派多位成员独立评估技术方案，汇总取舍、风险与 P0 建议",
    description_en: "Dispatch parallel independent evaluations across invited teammates and synthesize trade-offs",
    source: "builtin",
    mode: "design",
    tags: ["architecture", "parallel"],
    prompt:
      "请组织群内成员对以下技术方案进行并行独立只读评审：\n" +
      "1. 各自独立分析架构合理性、性能瓶颈、维护成本与最容易踩坑的边界条件（不要互相抄袭结论）；\n" +
      "2. 明确指出 P0 级阻塞风险与可替代方案；\n" +
      "3. 最后汇总共识、分歧点以及推荐的最小可行落地步骤。\n\n待评审主题：",
  },
  {
    id: "builtin:feature-delivery",
    title: "功能开发与自测交付",
    title_en: "Feature Build & Verification",
    description: "拆解设计→编码实现→单测与构建验证→整理改动摘要与残留风险",
    description_en: "Plan, implement with unit tests, run build/test checks, and deliver a structured change summary",
    source: "builtin",
    mode: "delivery",
    tags: ["feature", "delivery"],
    prompt:
      "请端到端完成以下需求开发并完成自测交付：\n" +
      "1. 先快速对齐受影响模块与边界条件，避免过度设计；\n" +
      "2. 分模块落地实现并补齐核心单测；\n" +
      "3. 运行对应测试与构建检查确认全部通过；\n" +
      "4. 交付时给出改动文件列表、验证命令与结果、以及需要注意的兼容或配置项。\n\n需求描述：",
  },
];

export function filterWorkflows(items: WorkflowTemplate[], query: string): WorkflowTemplate[] {
  const q = query.trim().toLowerCase();
  if (!q) return items;
  return items.filter((w) =>
    [w.title, w.title_en, w.description, w.description_en, w.mode, w.file, ...(w.tags ?? [])]
      .filter(Boolean)
      .join(" ")
      .toLowerCase()
      .includes(q),
  );
}

/**
 * Merges a selected workflow template into the user's existing draft without
 * losing already-typed context (appending existing draft as the task body).
 */
export function applyWorkflowPrompt(draft: string, tpl: WorkflowTemplate): string {
  const existing = draft.trim();
  const base = tpl.prompt.trim();
  if (!existing) return tpl.prompt;
  if (existing.includes(base)) return draft;
  if (/[：:]$/.test(base)) {
    return `${base}${existing}`;
  }
  return `${base}\n\n${existing}`;
}

export function engineShortBadge(engine?: EngineKind, inPi = false): string {
  if (engine === "openai" && inPi) return "API · Pi";
  switch (engine) {
    case "agy":
      return "AGY";
    case "codex":
      return "Codex";
    case "claude":
      return "Claude";
    case "pi":
      return "Pi";
    case "acp":
      return "ACP";
    case "openai":
      return "OpenAI API";
    case "ollama":
      return "Ollama";
    case "demo":
      return "Demo";
    default:
      return "";
  }
}

export function isDirectApiEngine(engine?: EngineKind): boolean {
  return engine === "openai" || engine === "ollama";
}

/**
 * Whether a saved OpenAI-compatible member runs inside the local Pi coding
 * harness (through tomod's credential bridge) rather than the built-in loop.
 * Mirrors useCodingHarness in core/internal/runtime/runner.go.
 */
export function runsInPi(
  member: Pick<Member, "engine" | "endpoint_id"> | undefined,
  endpoints: OpenAIEndpoint[],
  piInstalled: boolean,
  workDir: string | undefined,
): boolean {
  if (!member || member.engine !== "openai" || !piInstalled) return false;
  const ep = member.endpoint_id ? endpoints.find((e) => e.id === member.endpoint_id) : endpoints[0];
  const harness = ep?.harness ?? "";
  if (harness === "chat") return false;
  return harness === "pi" || !!workDir;
}

export function directApiWorkspaceWarning(
  recipients: Member[],
  workDir: string | undefined,
  english: boolean,
  inPi: (m: Member) => boolean = () => false,
): string {
  if (!workDir || recipients.length === 0) return "";
  const apiOnly = recipients.filter((m) => isDirectApiEngine(m.engine) && !inPi(m));
  if (apiOnly.length === 0 || apiOnly.length !== recipients.length) return "";
  const label = engineShortBadge(apiOnly[0].engine);
  return english
    ? `Direct ${label} mode (not Pi/CLI) with loop guard active. Switch to Pi / Codex / AGY for deep multi-file edits.`
    : `当前为 ${label} 直连模式（非 Pi/CLI），已开启循环与超时保护；深度多文件改造建议切换 Pi / Codex / AGY。`;
}

export interface RoomTraceSummary {
  botTurns: number;
  inputTokens: number;
  outputTokens: number;
  cachedTokens: number;
  toolCalls: number;
  compactions: number;
  tracedMessages: Message[];
}

export function summarizeRoomTraces(messages: Message[]): RoomTraceSummary {
  let botTurns = 0;
  let inputTokens = 0;
  let outputTokens = 0;
  let cachedTokens = 0;
  let toolCalls = 0;
  let compactions = 0;
  const tracedMessages: Message[] = [];
  for (const m of messages) {
    if (m.author_kind !== "bot") continue;
    botTurns++;
    const u = m.usage;
    if (u) {
      inputTokens += u.input_tokens ?? 0;
      outputTokens += u.output_tokens ?? 0;
      cachedTokens += u.cache_read_tokens ?? 0;
      toolCalls += u.tool_calls ?? 0;
      compactions += u.compactions ?? 0;
    }
    if (m.trace || (u?.tool_calls ?? 0) > 0 || m.error) {
      tracedMessages.push(m);
    }
  }
  tracedMessages.reverse();
  return { botTurns, inputTokens, outputTokens, cachedTokens, toolCalls, compactions, tracedMessages };
}
