import { describe, expect, test } from "nsh/test";
import {
  cleanToolTarget,
  formatByteSize,
  formatCharCount,
  formatThinkingPreview,
  formatToolDuration,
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
});
