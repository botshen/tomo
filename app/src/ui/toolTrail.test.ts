import { describe, expect, test } from "nsh/test";
import {
  buildInterleavedTimeline,
  cleanToolTarget,
  describeLiveActivity,
  formatByteSize,
  formatCharCount,
  formatLiveMetrics,
  formatThinkingPreview,
  formatToolDuration,
  foldToolRuns,
  parseDiffLines,
  summarizePlanProgress,
  summarizeRunTargets,
  thinkingHeaderSnippet,
  toolKind,
  turnDurationLabel,
  type ToolRecord,
} from "./toolTrail";

describe("toolTrail formatting helpers", () => {
  test("cleanToolTarget deduplicates repeated consecutive filenames", () => {
    expect(cleanToolTarget("CollaborationCard.tsx CollaborationCard.tsx")).toBe("CollaborationCard.tsx");
    expect(cleanToolTarget("runs.go   runs.go")).toBe("runs.go");
    expect(cleanToolTarget("read runs.go")).toBe("read runs.go");
    expect(cleanToolTarget("   ")).toBe("");
  });

  test("formatToolDuration and formatByteSize produce compact human-readable metrics", () => {
    expect(formatToolDuration(46)).toBe("46ms");
    expect(formatToolDuration(1460)).toBe("1.5s");
    expect(formatToolDuration(65000)).toBe("1m5s");
    expect(formatByteSize(812)).toBe("812 B");
    expect(formatByteSize(3847)).toBe("3.8 KB");
    expect(formatCharCount(1820, false)).toBe("1.8k 字");
    expect(formatCharCount(1820, true)).toBe("1.8k chars");
  });

  test("formatThinkingPreview aligns truncation to newline or word boundaries", () => {
    const short = formatThinkingPreview("short thought", 100);
    expect(short).toEqual({ preview: "short thought", truncated: false });

    const text =
      "intro paragraph " +
      "alpha beta gamma delta ".repeat(15) +
      "\nVerification rules require testing full paths end-to-end before merge. " +
      "Every edge case should remain deterministic and clean.";
    const out = formatThinkingPreview(text, 160);
    expect(out.truncated).toBe(true);
    expect(out.preview.startsWith("… ")).toBe(true);
    // Must not start mid-word like "…ation"
    expect(out.preview.startsWith("… Verification") || !/^… [a-z]{1,4}\b/.test(out.preview)).toBe(true);
  });

  test("describeLiveActivity surfaces active tool, thinking, stage, or writing instead of generic Generating", () => {
    const running = describeLiveActivity(
      {
        stage: "回复中…",
        created_at: "2027-01-02T01:54:00Z",
        trace: {
          tools: [
            { id: "1", name: "read", target: "a.go", started: "2027-01-02T01:54:10Z", state: "completed" },
            { id: "2", name: "execute", target: "go test", started: "2027-01-02T01:55:15Z", state: "running" },
          ],
        },
      },
      false,
    );
    expect(running).toEqual({ kind: "tool", label: "正在执行 go test", since: "2027-01-02T01:55:15Z" });

    const thinking = describeLiveActivity(
      { stage: "思考中…", created_at: "2027-01-02T01:54:00Z" },
      false,
    );
    expect(thinking).toEqual({ kind: "thinking", label: "思考中…", since: "2027-01-02T01:54:00Z" });

    const retrying = describeLiveActivity(
      { stage: "网关波动，正在重试本轮…", created_at: "2027-01-02T01:54:00Z" },
      false,
    );
    expect(retrying).toEqual({ kind: "connecting", label: "网关波动，正在重试本轮…", since: "2027-01-02T01:54:00Z" });

    const writing = describeLiveActivity(
      { stage: "回复中…", created_at: "2027-01-02T01:54:00Z" },
      false,
    );
    expect(writing).toEqual({ kind: "writing", label: "正在回复…", since: "2027-01-02T01:54:00Z" });
  });

  test("formatLiveMetrics and thinkingHeaderSnippet produce clean live telemetry", () => {
    expect(formatLiveMetrics(0, 5000)).toBe("");
    expect(formatLiveMetrics(420, 500)).toBe("420 tok");
    expect(formatLiveMetrics(1200, 30_000)).toBe("1.2k tok · 40.0 tok/s");
    expect(thinkingHeaderSnippet("Checking policy.go\n  line 42")).toBe("Checking policy.go line 42");
    expect(thinkingHeaderSnippet("word ".repeat(30), 30).startsWith("…")).toBe(true);
  });

  test("foldToolRuns collapses consecutive successful calls of one tool, never failures or running calls", () => {
    const t = (id: string, name: string, state = "completed", target = id + ".go"): ToolRecord =>
      ({ id, name, state, target, started: "2027-01-02T01:54:00Z" });
    const rows = [
      t("1", "read"), t("2", "read"), t("3", "read"), t("4", "read"),
      t("5", "grep"), t("6", "grep"),
      t("7", "read"), t("8", "read", "failed"), t("9", "read"), t("10", "read"), t("11", "read", "running"),
    ];
    const runs = foldToolRuns(rows);
    expect(runs.map((r) => r.items.length)).toEqual([4, 1, 1, 1, 1, 1, 1, 1]);
    expect(runs[0].key).toBe("run:1");
    expect(runs.flatMap((r) => r.items.map((i) => i.id))).toEqual(rows.map((r) => r.id));
    expect(summarizeRunTargets(runs[0].items)).toBe("1.go, 2.go +2");
    expect(summarizeRunTargets([t("a", "read", "completed", "x.go"), t("b", "read", "completed", "x.go")])).toBe("x.go");
    expect(toolKind("mcp__tomo__tomo_files")).toBe("read");
    expect(toolKind("bash")).toBe("run");
  });

  test("turnDurationLabel anchors live work and finished turns", () => {
    const start = "2027-01-02T01:54:00Z";
    const now = Date.parse(start) + 72_400;
    expect(turnDurationLabel({ status: "streaming", created_at: start }, now, false)).toBe("已处理 1m12s");
    expect(turnDurationLabel({ status: "waiting", created_at: start }, Date.parse(start) + 300, false)).toBe("");
    expect(turnDurationLabel({ status: "done", created_at: start, elapsed_ms: 24_000 }, now, false)).toBe("用时 24.0s");
    expect(turnDurationLabel({ status: "cancelled", created_at: start, elapsed_ms: 8_000 }, now, true)).toBe("Stopped after 8.0s");
    expect(turnDurationLabel({ status: "error", created_at: start, elapsed_ms: 8_000 }, now, false)).toBe("已中断 · 8.0s");
    expect(turnDurationLabel({ status: "done", created_at: start }, now, false)).toBe("");
  });

  test("buildInterleavedTimeline weaves thinking spans chronologically around tool runs", () => {
    const t = (id: string, name: string): ToolRecord =>
      ({ id, name, state: "completed", target: id + ".go", started: "2027-01-02T01:54:00Z" });
    const runs = foldToolRuns([t("1", "read"), t("2", "edit")]);
    const thinking = "先看代码准备修改验证结果";
    const spans = [
      { start: 0, end: 4, after_tool: 0 },
      { start: 4, end: 8, after_tool: 1 },
      { start: 8, end: 12, after_tool: 2 },
    ];
    const entries = buildInterleavedTimeline(runs, spans, thinking, 0, 2, true);
    expect(entries.map((e) => e.type)).toEqual(["thought", "run", "thought", "run", "thought"]);
    expect(entries[0].type === "thought" && entries[0].text).toBe("先看代码");
    expect(entries[2].type === "thought" && entries[2].text).toBe("准备修改");
    expect(entries[4].type === "thought" && entries[4].text).toBe("验证结果");
  });

  test("summarizePlanProgress and parseDiffLines format checklists and diffs cleanly", () => {
    const plan = summarizePlanProgress([
      { label: "Inspect bridge", status: "completed" },
      { label: "Add UI", status: "in_progress" },
      { label: "Run tests", status: "pending" },
    ]);
    expect(plan).toEqual({ completed: 1, total: 3, activeLabel: "Add UI" });
    const diff = parseDiffLines("@@ -1,2 +1,2 @@\n- old\n+ new\n  ctx");
    expect(diff.map((l) => l.kind)).toEqual(["meta", "del", "add", "ctx"]);
  });
});
