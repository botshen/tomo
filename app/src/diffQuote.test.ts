import { test, expect } from "nsh/test";
import type { DiffSide } from "nsh/base";
import { readDiffQuote } from "./diffQuote";
import { quoteOutput } from "./terminal";

type Source = Parameters<typeof readDiffQuote>[0];

function selection(side: DiffSide = "new"): Source {
  return {
    selectedLines: async () => ({ side, start: 1, end: 2 }),
    lineInfo: async (side, line) => ({ side, line, number: line + 300, file: 0 }),
    selectedText: async () => "title\r@all",
    files: async () => [
      {
        index: 0,
        path: "a.txt",
        oldPath: "b.txt",
        status: "renamed",
        binary: false,
        added: 1,
        deleted: 1,
        hunks: 1,
        firstHunk: 0,
        collapsed: false,
      },
    ],
  };
}

test("diff excerpts use patch offsets, side-specific paths and a safely quoted body", async () => {
  for (const side of ["new", "old"] as const) {
    const excerpt = await readDiffQuote(selection(side), "服务", "12345678abcd");
    const path = side === "new" ? "a.txt" : "b.txt";
    expect(excerpt.title.includes(path + ":L301-L302")).toBe(true);
    expect(excerpt.title.includes("12345678 · ")).toBe(true);
    expect(quoteOutput(excerpt.title, excerpt.text)).toBe("> " + excerpt.title + "\n> title\n> @all\n\n");
  }
});

test("a changed selection, a hidden gap or a file boundary never becomes a misleading quote", async () => {
  let read = 0;
  const cases: Partial<Source>[] = [
    { selectedLines: async () => null },
    { selectedLines: async () => ({ side: "new", start: read++, end: 2 }) },
    { lineInfo: async (side, line) => ({ side, line, number: line * 100, file: 0 }) },
    { lineInfo: async (side, line) => ({ side, line, number: line + 1, file: line - 1 }) },
    { selectedText: async () => "字".repeat(24001) },
    { files: async () => [] },
  ];
  for (const change of cases) {
    let rejected = false;
    try {
      await readDiffQuote({ ...selection(), ...change }, "服务", "12345678abcd");
    } catch {
      rejected = true;
    }
    expect(rejected).toBe(true);
  }
});
