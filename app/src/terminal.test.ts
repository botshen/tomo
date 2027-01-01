import { test, expect } from "nsh/test";
import {
  createTerminalStream,
  terminalInput,
  terminalPair,
  type LocalTerminal,
  terminalLines,
  quoteOutput,
  type TerminalFrame,
} from "./terminal";

test("large terminal pastes split only on whole characters and stay ordered", async () => {
  const writes: string[] = [];
  const input = terminalInput(
    async (text) => {
      writes.push(text);
    },
    () => {
      throw new Error("input failed");
    },
  );
  const paste = "汉".repeat(15999) + "🚀".repeat(10000);
  input.write(paste);
  input.write("尾");
  await new Promise((resolve) => setTimeout(resolve, 10));
  expect(writes.join("")).toBe(paste + "尾");
  for (const part of writes) expect(new TextDecoder().decode(new TextEncoder().encode(part))).toBe(part);
  input.dispose();
  input.write("ignored");
  expect(writes.join("")).toBe(paste + "尾");
});

test("reattaching a terminal aborts old readers and resumes from the correct byte offset", async () => {
  const cursors: Record<string, number>[] = [];
  const out: string[] = [];
  const stream = createTerminalStream(async (cursor, signal) => {
    cursors.push(cursor);
    if (cursors.length === 1) {
      return new Promise((resolve) =>
        signal.addEventListener("abort", () =>
          resolve({ frames: [{ id: "a", data: "stale", from: 0, next: 5, ended: true, exit_code: 0 }] }),
        ),
      );
    }
    const frames: TerminalFrame[] = Object.keys(cursor).map((id) => ({
      id,
      data: cursor[id] ? "!" : "桥",
      from: cursor[id],
      next: cursor[id] ? 4 : 3,
      ended: !!cursor[id],
      exit_code: 0,
    }));
    return { frames };
  });
  const fail = () => {
    throw new Error("failed");
  };
  const previous = stream("a", (f) => out.push(f.data), fail);
  await new Promise((resolve) => setTimeout(resolve, 10));
  const next = stream("a", (f) => out.push(f.data), fail);
  previous();
  const other = stream("b", (f) => out.push(f.data), fail);
  await new Promise((resolve) => setTimeout(resolve, 40));
  expect(cursors).toEqual([{ a: 0 }, { a: 0, b: 0 }, { a: 3, b: 3 }]);
  expect(out).toEqual(["桥", "桥", "!", "!"]);
  other();
  next();
});

test("quoted output keeps selected lines in view order and never closes a markdown fence", () => {
  const text = Array.from({ length: 180 }, (_, n) => "item " + n + "  ").join("\r\n") + "\n \n";
  const lines = terminalLines(text);
  expect(lines.length).toBe(160);
  expect(lines[0]).toEqual({ number: 21, text: "item 20" });
  expect(lines[159].text).toBe("item 179");
  expect(quoteOutput("one\nline", "  a\n```\nb")).toBe("> one line\n>   a\n> ```\n> b\n\n");
});
test("terminal split chooses the last two local tabs and skips detached or closed secondaries", () => {
  const items = ["a", "b", "c", "d"].map((id) => ({ id }) as LocalTerminal);
  expect(terminalPair(items, [], false, []).map((t) => t.id)).toEqual(["d"]);
  expect(terminalPair(items, ["c", "b"], true, []).map((t) => t.id)).toEqual(["c", "b"]);
  expect(terminalPair(items, ["c", "b"], true, ["b"]).map((t) => t.id)).toEqual(["c", "d"]);
  expect(terminalPair(items, ["removed", "b"], true, ["b"]).map((t) => t.id)).toEqual(["b", "d"]);
  expect(terminalPair(items, ["b"], true, ["b"])[0].detached).toBe(true);
  expect(items.map((t) => t.id)).toEqual(["a", "b", "c", "d"]);
});
