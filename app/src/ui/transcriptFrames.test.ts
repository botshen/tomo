import { expect, test } from "nsh/test";
import type { RoomEvent } from "../roomStream";
import { transcriptFrames } from "./transcriptFrames";
import { onlyPartialText } from "./motion";

function reply(
  content: string,
  status: "done" | "streaming" | "error" = "streaming",
): Extract<RoomEvent, { type: "message_upsert" }> {
  return {
    type: "message_upsert",
    room_id: "left",
    message: {
      id: "a",
      author_name: "A",
      room_id: "left",
      author_kind: "bot",
      created_at: "2026-12-31T12:00:00Z",
      status,
      content,
    },
  };
}

test("covered windows accept the first history, new rows and settled replies from any member", () => {
  const a = reply("partial").message;
  const b = { ...a, id: "b" };
  const end = reply("done", "done").message;
  const partial = { ...b, content: "new token" };
  expect(onlyPartialText([], [a])).toBe(false);
  expect(onlyPartialText([a], [a, b])).toBe(false);
  expect(onlyPartialText([a], [b])).toBe(false);
  expect(onlyPartialText([a, b], [a, partial])).toBe(true);
  expect(onlyPartialText([a, b], [end, partial])).toBe(false);
  expect(onlyPartialText([a], [reply("failed", "error").message])).toBe(false);
});

test("text frames preserve wire order and never hold questions, errors, receipts or completion", () => {
  const seen: RoomEvent[] = [];
  const events = transcriptFrames((event) => seen.push(event));
  const first = reply("a");
  const second = reply("ab");
  const question: RoomEvent = {
    type: "room_updated",
    room_id: "right",
    room: {
      id: "right",
      title: "B",
      kind: "group",
      members: [],
      handoff_budget: 8,
      status: "working",
      updated_at: "2026-12-31T12:00:00Z",
      active_runs: [
        {
          id: "b",
          room_id: "right",
          root_id: "a",
          member_id: "b",
          alias: "B",
          title: "B",
          step: 1,
          auto_resume: true,
          status: "waiting_input",
          question: "Continue?",
        },
      ],
    },
  };
  events.receive(first);
  expect(seen).toEqual([first]);
  events.receive(second);
  events.receive(question);
  expect(seen).toEqual([first, second, question]);
  const last = reply("abc", "done");
  events.receive(reply("abc"));
  events.receive(last);
  expect(seen[seen.length - 1]).toEqual(last);
  const failure = reply("failed", "error");
  events.receive(reply("next"));
  events.receive(failure);
  expect(seen[seen.length - 1]).toEqual(failure);
  const receipt = reply("steering", "done");
  receipt.message = { ...receipt.message, author_kind: "user", delivery: "steered" };
  events.receive(reply("one more"));
  events.receive(receipt);
  expect(seen[seen.length - 1]).toEqual(receipt);
  expect(seen.length).toBe(9);
  events.discard();
});

test("a partial answer reaches the transcript even if the model goes silent", async () => {
  const seen: RoomEvent[] = [];
  const events = transcriptFrames((event) => seen.push(event));
  const first = reply("a"),
    tail = reply("ab");
  events.receive(first);
  events.receive(tail);
  await new Promise((resolve) => setTimeout(resolve, 70));
  expect(seen).toEqual([first, tail]);
  events.discard();
});

test("no pending text can overwrite the next chat after unsubscribing", async () => {
  const seen: RoomEvent[] = [];
  const events = transcriptFrames((event) => seen.push(event));
  events.receive(reply("a"));
  events.receive(reply("ab"));
  events.discard();
  const count = seen.length;
  await new Promise((resolve) => setTimeout(resolve, 70));
  expect(seen.length).toBe(count);
});
