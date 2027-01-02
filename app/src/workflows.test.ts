import { describe, expect, test } from "nsh/test";
import {
  applyWorkflowPrompt,
  directApiWorkspaceWarning,
  engineShortBadge,
  filterWorkflows,
  isDirectApiEngine,
  OFFLINE_WORKFLOWS,
  runsInPi,
  summarizeRoomTraces,
} from "./workflows";
import type { Member, Message, OpenAIEndpoint } from "./types";

const member = (engine: Member["engine"], alias: string): Member => ({
  id: "m_" + alias,
  alias,
  engine,
  model: alias,
  avatar_color: "#000000",
  avatar_glyph: "◉",
  is_steward: false,
});

describe("workflows & engine visibility helpers", () => {
  test("applyWorkflowPrompt preserves existing draft and avoids duplication", () => {
    const bugTpl = OFFLINE_WORKFLOWS.find((w) => w.id === "builtin:bug-fix")!;
    expect(applyWorkflowPrompt("", bugTpl)).toBe(bugTpl.prompt);
    const merged = applyWorkflowPrompt("登录超时", bugTpl);
    expect(merged.endsWith("问题描述：登录超时")).toBe(true);
    expect(applyWorkflowPrompt(merged, bugTpl)).toBe(merged);

    const reviewTpl = OFFLINE_WORKFLOWS.find((w) => w.id === "builtin:code-review")!;
    expect(applyWorkflowPrompt("重点看 persistence.go", reviewTpl)).toContain("\n\n重点看 persistence.go");
  });

  test("filterWorkflows matches Chinese, English, mode and tags", () => {
    expect(filterWorkflows(OFFLINE_WORKFLOWS, "review").length).toBeGreaterThanOrEqual(1);
    expect(filterWorkflows(OFFLINE_WORKFLOWS, "架构").map((w) => w.id)).toContain("builtin:arch-review");
    expect(filterWorkflows(OFFLINE_WORKFLOWS, "nonexistent-xyz")).toHaveLength(0);
  });

  test("engineShortBadge clearly distinguishes OpenAI API from Pi and CLI harnesses", () => {
    expect(engineShortBadge("openai")).toBe("OpenAI API");
    expect(engineShortBadge("pi")).toBe("Pi");
    expect(engineShortBadge("agy")).toBe("AGY");
    expect(engineShortBadge("codex")).toBe("Codex");
    expect(isDirectApiEngine("openai")).toBe(true);
    expect(isDirectApiEngine("pi")).toBe(false);
  });

  test("directApiWorkspaceWarning only warns when workspace is bound and recipients are direct API", () => {
    expect(directApiWorkspaceWarning([member("openai", "deepseek")], "", false)).toBe("");
    expect(directApiWorkspaceWarning([member("pi", "kimi")], "/repo", false)).toBe("");
    expect(directApiWorkspaceWarning([member("openai", "deepseek"), member("pi", "kimi")], "/repo", false)).toBe("");
    const zh = directApiWorkspaceWarning([member("openai", "deepseek")], "/repo", false);
    expect(zh).toContain("OpenAI API");
    expect(zh).toContain("Pi / Codex / AGY");
    const en = directApiWorkspaceWarning([member("openai", "deepseek")], "/repo", true);
    expect(en).toContain("Direct OpenAI API");
    // A direct account bridged into Pi already has the full coding harness.
    expect(directApiWorkspaceWarning([member("openai", "deepseek")], "/repo", false, () => true)).toBe("");
  });

  test("runsInPi mirrors the daemon's harness decision", () => {
    const ep = (id: string, harness?: OpenAIEndpoint["harness"]): OpenAIEndpoint =>
      ({ id, name: id, base_url: "https://gw/v1", api_key: "", models: ["m"], harness });
    const ds = { engine: "openai" as const, endpoint_id: "gw" };
    expect(runsInPi(ds, [ep("gw")], true, "/repo")).toBe(true);
    expect(runsInPi(ds, [ep("gw")], true, undefined)).toBe(false);
    expect(runsInPi(ds, [ep("gw")], false, "/repo")).toBe(false);
    expect(runsInPi(ds, [ep("gw", "chat")], true, "/repo")).toBe(false);
    expect(runsInPi(ds, [ep("gw", "pi")], true, undefined)).toBe(true);
    expect(runsInPi({ engine: "pi" }, [ep("gw")], true, "/repo")).toBe(false);
    expect(engineShortBadge("openai", true)).toBe("API · Pi");
  });

  test("summarizeRoomTraces aggregates tokens, tool calls, compactions and latest traced messages", () => {
    const msgs: Message[] = [
      {
        id: "u1",
        room_id: "r1",
        author_kind: "user",
        author_name: "You",
        content: "hi",
        status: "done",
        created_at: "2027-01-01T10:00:00Z",
      },
      {
        id: "b1",
        room_id: "r1",
        author_kind: "bot",
        author_name: "deepseek",
        engine: "openai",
        content: "ok",
        status: "done",
        usage: { input_tokens: 1200, output_tokens: 300, cache_read_tokens: 400, tool_calls: 5, compactions: 1 },
        created_at: "2027-01-01T10:01:00Z",
      },
      {
        id: "b2",
        room_id: "r1",
        author_kind: "bot",
        author_name: "gemini",
        engine: "agy",
        content: "done",
        status: "done",
        usage: { input_tokens: 800, output_tokens: 200, tool_calls: 2 },
        created_at: "2027-01-01T10:02:00Z",
      },
    ];
    const sum = summarizeRoomTraces(msgs);
    expect(sum.botTurns).toBe(2);
    expect(sum.inputTokens).toBe(2000);
    expect(sum.outputTokens).toBe(500);
    expect(sum.cachedTokens).toBe(400);
    expect(sum.toolCalls).toBe(7);
    expect(sum.compactions).toBe(1);
    expect(sum.tracedMessages.map((m) => m.id)).toEqual(["b2", "b1"]);
  });
});
