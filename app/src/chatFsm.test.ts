import { expect, test } from "nsh/test";
import {
  canSendInState,
  createInitialChatState,
  transitionChatState,
} from "./chatFsm";
import type { Message } from "./types";

const makeMsg = (partial: Partial<Message>): Message => ({
  id: partial.id ?? "m1",
  room_id: "r1",
  author_kind: partial.author_kind ?? "bot",
  author_name: partial.author_name ?? "bot",
  content: partial.content ?? "",
  status: partial.status ?? "done",
  created_at: "2026-12-31T00:00:00Z",
  ...partial,
});

test("FSM enforces full turn lifecycle and blocks duplicate sends while busy", () => {
  let st = createInitialChatState();
  expect(st.phase).toBe("idle");
  expect(canSendInState(st, "hello")).toBe(true);
  expect(canSendInState(st, "   ")).toBe(false);

  // 1. idle -> submitting
  const u1 = makeMsg({ id: "opt_u1", author_kind: "user", content: "hi", status: "done" });
  const b1 = makeMsg({ id: "opt_b1", author_kind: "bot", status: "waiting", stage: "思考中…" });
  const r1 = transitionChatState(st, {
    type: "SEND_REQUEST",
    userMsg: u1,
    botPlaceholders: [b1],
  });
  expect(r1.changed).toBe(true);
  st = r1.state;
  expect(st.phase).toBe("submitting");
  expect(canSendInState(st, "second msg")).toBe(false);

  // Guard: duplicate SEND_REQUEST while submitting must be rejected
  const dup1 = transitionChatState(st, {
    type: "SEND_REQUEST",
    userMsg: makeMsg({ id: "opt_u2", author_kind: "user", content: "dup" }),
    botPlaceholders: [],
  });
  expect(dup1.rejected).toBe(true);
  expect(dup1.changed).toBe(false);

  // Guard: SERVER_SYNC while submitting must be rejected so polls never clobber optimistic state
  const pollDuringSubmit = transitionChatState(st, { type: "SERVER_SYNC", messages: [] });
  expect(pollDuringSubmit.rejected).toBe(true);

  // 2. submitting -> waiting
  const srvU = makeMsg({ id: "u1", author_kind: "user", content: "hi", status: "done" });
  const srvBWait = makeMsg({ id: "b1", author_kind: "bot", status: "waiting", stage: "连接中…" });
  const r2 = transitionChatState(st, {
    type: "SEND_ACCEPTED",
    userMsg: srvU,
    botMsgs: [srvBWait],
  });
  st = r2.state;
  expect(st.phase).toBe("waiting");
  expect(canSendInState(st, "another")).toBe(false);
  expect(st.messages.map((m) => m.id)).toEqual(["u1", "b1"]);

  // 3. waiting -> streaming (first text delta)
  const srvBStream = makeMsg({ id: "b1", author_kind: "bot", status: "streaming", content: "你" });
  const r3 = transitionChatState(st, { type: "SERVER_SYNC", messages: [srvU, srvBStream] });
  st = r3.state;
  expect(st.phase).toBe("streaming");
  expect(canSendInState(st, "blocked")).toBe(false);

  // 4. streaming -> idle (done)
  const srvBDone = makeMsg({
    id: "b1",
    author_kind: "bot",
    status: "done",
    content: "你好！",
    completion_tokens: 4,
  });
  const r4 = transitionChatState(st, { type: "SERVER_SYNC", messages: [srvU, srvBDone] });
  st = r4.state;
  expect(st.phase).toBe("idle");
  expect(canSendInState(st, "next question")).toBe(true);

  // 5. No-op SERVER_SYNC returns changed=false (prevents unnecessary re-renders & scroll bounce!)
  const noop = transitionChatState(st, { type: "SERVER_SYNC", messages: [srvU, srvBDone] });
  expect(noop.changed).toBe(false);
  expect(noop.state).toBe(st);
});

test("FSM handles SEND_FAILED -> error -> recovery via new SEND_REQUEST", () => {
  let st = createInitialChatState();
  const u1 = makeMsg({ id: "opt_u1", author_kind: "user", content: "hi" });
  const b1 = makeMsg({ id: "opt_b1", author_kind: "bot", status: "waiting" });
  st = transitionChatState(st, { type: "SEND_REQUEST", userMsg: u1, botPlaceholders: [b1] }).state;
  expect(st.phase).toBe("submitting");

  const errMsg = makeMsg({ id: "err1", author_kind: "system", content: "network error", status: "error" });
  st = transitionChatState(st, { type: "SEND_FAILED", error: "network error", errorMsg: errMsg }).state;
  expect(st.phase).toBe("error");
  expect(canSendInState(st, "retry")).toBe(true);
  // Bot placeholder dropped, user msg & error notice kept
  expect(st.messages.map((m) => m.id)).toEqual(["opt_u1", "err1"]);

  // Recovery: error -> submitting
  const u2 = makeMsg({ id: "opt_u2", author_kind: "user", content: "retry" });
  const rNext = transitionChatState(st, { type: "SEND_REQUEST", userMsg: u2, botPlaceholders: [] });
  expect(rNext.changed).toBe(true);
  expect(rNext.state.phase).toBe("submitting");
});
