import { expect, test } from "nsh/test";
import {
  canSendInState,
  createHistoryCache,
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
  // Neither optimistic message should look like it was actually delivered.
  expect(st.messages.map((m) => m.id)).toEqual(["err1"]);

  // Recovery: error -> submitting
  const u2 = makeMsg({ id: "opt_u2", author_kind: "user", content: "retry" });
  const rNext = transitionChatState(st, { type: "SEND_REQUEST", userMsg: u2, botPlaceholders: [] });
  expect(rNext.changed).toBe(true);
  expect(rNext.state.phase).toBe("submitting");
});

test("recovered bot errors release a previously streaming room", () => {
  const partial = makeMsg({ status: "streaming", content: "partial" });
  const before = createInitialChatState([partial]);
  const after = transitionChatState(before, {
    type: "SERVER_SYNC",
    messages: [{ ...partial, status: "error", error: "interrupted" }],
  }).state;
  expect(canSendInState(before, "retry")).toBe(false);
  expect(canSendInState(after, "retry")).toBe(true);
  expect(after.messages[0].content).toBe("partial");
});

test("SSE before POST acknowledgement preserves completion and deduplicates messages", () => {
  const user = makeMsg({ id: "u", author_kind: "user", content: "hi" });
  const bot = makeMsg({ id: "b", status: "waiting" });
  const done = { ...bot, status: "done" as const, content: "你好" };
  for (const reconnect of [false, true]) {
    let st = transitionChatState(createInitialChatState(), {
      type: "SEND_REQUEST", userMsg: { ...user, id: "local" }, botPlaceholders: [],
    }).state;
    if (reconnect) st = transitionChatState(st, { type: "SNAPSHOT", messages: [user, bot] }).state;
    for (const message of [user, bot, done]) {
      st = transitionChatState(st, { type: "MESSAGE_UPSERT", message }).state;
    }
    expect(st.phase).toBe("submitting");
    st = transitionChatState(st, { type: "SEND_ACCEPTED", userMsg: user, botMsgs: [bot] }).state;
    expect(st.messages).toEqual([user, done]);
    expect(st.phase).toBe("idle");
  }
});

test("SSE keeps other parallel replies busy and reconciles missed events", () => {
  const a = makeMsg({ id: "a", status: "waiting" });
  const b = makeMsg({ id: "b", status: "waiting" });
  let st = createInitialChatState([a, b]);
  st = transitionChatState(st, { type: "MESSAGE_UPSERT", message: { ...b, status: "streaming", content: "一" } }).state;
  expect(st.phase).toBe("streaming");
  st = transitionChatState(st, { type: "MESSAGE_UPSERT", message: { ...b, status: "done", content: "一二" } }).state;
  expect(st.phase).toBe("waiting");
  expect(st.messages[0]).toBe(a);
  st = transitionChatState(st, { type: "SNAPSHOT", messages: [{ ...a, status: "done" }, st.messages[1]] }).state;
  expect(st.phase).toBe("idle");
});

test("live feedback can be submitted once and keeps streaming through HTTP confirmation", () => {
  const partial = makeMsg({id:"a",status:"streaming",content:"one"});
  const user = makeMsg({id:"u",author_kind:"user",content:"clarify",delivery:"queued"});
  const req = { type:"SEND_REQUEST" as const, interjection:true, userMsg:{...user,id:"temp"},botPlaceholders:[]};
  let state=transitionChatState(createInitialChatState([partial]),req).state;
  expect(transitionChatState(state,req).rejected).toBe(true);
  const longer={...partial,content:"one two"};
  const steered={...user,delivery:"steered" as const};
  for(const message of [longer,steered]){
    state=transitionChatState(state,{type:"MESSAGE_UPSERT",message}).state;
  }
  state=transitionChatState(state,{type:"SEND_ACCEPTED",userMsg:user,botMsgs:[]}).state;
  expect(state.phase).toBe("streaming");
  expect(state.messages).toEqual([longer,steered]);
});

test("reconnecting preserves the unchanged rows without losing attachment or task updates", () => {
  const file = { id: "file_1", name: "图.png", size: 78, type: "image/png" };
  const user = makeMsg({ id: "u", author_kind: "user", attachments: [file], deliveries: { a: "delivered", b: "queued" } });
  const card = makeMsg({ id: "r", author_kind: "subthread", task_resolution: "unresolved" });
  const bot = makeMsg({ id: "b", thinking: "准备" });
  const state = createInitialChatState([user, card, bot]);
  const copy = { ...user, attachments: [{ ...file }], deliveries: { b: "queued", a: "delivered" } } as Message;
  const identical = transitionChatState(state, { type: "SNAPSHOT", messages: [copy, { ...card }, { ...bot }] });
  expect(identical.changed).toBe(false);
  expect(identical.state).toBe(state);
  const resolved = transitionChatState(state, {
    type: "SNAPSHOT", messages: [copy, { ...card, task_resolution: "recovered" }, { ...bot, thinking: "继续" }],
  });
  expect(resolved.state.messages[0]).toBe(user);
  expect(resolved.state.messages[1].task_resolution).toBe("recovered");
  expect(resolved.state.messages[2].thinking).toBe("继续");
  const replaced = transitionChatState(state, {
    type: "SERVER_SYNC", messages: [{ ...copy, attachments: [{ ...file, id: "file_2" }] }, { ...card }, { ...bot }],
  });
  expect(replaced.state.messages[0].attachments?.[0].id).toBe("file_2");
  expect(replaced.state.messages[1]).toBe(card);
  expect(replaced.state.messages[2]).toBe(bot);
  expect(user.attachments?.[0].id).toBe("file_1");
  expect(transitionChatState(state, { type: "MESSAGE_UPSERT", message: copy }).changed).toBe(false);
});

test("reconnected histories can grow, reorder or shrink without mutating old snapshots", () => {
  const [a,b,c] = ["a","b","c"].map(id => makeMsg({ id }));
  const state = createInitialChatState([a, b]);
  for (const next of [[a,b,c], [a], [b,a], []]) {
    const synced = transitionChatState(state, { type: "SNAPSHOT", messages: next.map(m => ({ ...m })) });
    expect(synced.state.messages).toEqual(next);
    if (next[0] === a) expect(synced.state.messages[0]).toBe(a);
    expect(state.messages).toEqual([a,b]);
  }
});

test("opened panes and in-flight replies survive bounded history eviction", () => {
  const retain = createHistoryCache(2);
  const cached = createInitialChatState([makeMsg({ content: "answer" })]);
  const sending = transitionChatState(cached, {
    type: "SEND_REQUEST", userMsg: makeMsg({ id: "pending" }), botPlaceholders: [],
  }).state;
  const local = createInitialChatState([makeMsg({ id: "opt_u_private" })]);
  const saved = { local, sending, failed: { ...cached, lastError: "retry" } };
  let states: Record<string, typeof cached> = saved;
  for (let i = 0; i < 100; i++) {
    const id = "room" + i;
    states = retain({ ...states, [id]: cached, panel: cached, detached: cached }, [id, "panel", "detached"]);
  }
  expect(Object.keys(states).sort()).toEqual(["detached", "failed", "local", "panel", "room97", "room98", "room99", "sending"]);
  expect(states.sending).toBe(sending);
  expect(states.local).toBe(local);
  const revisited = retain(states, ["room97", "panel", "detached"]);
  expect(revisited).toBe(states);
  const shorter = retain({ ...revisited, next: cached, sending: cached }, ["next", "panel", "detached"]);
  expect(shorter.room97).toBe(cached);
  expect(shorter.sending).toBe(undefined);
  expect(shorter.room98).toBe(undefined);
  expect(states.room98).toBe(cached);
});

test("a reconnect moves the empty placeholder after admitted notes, once, also across a pending submit", () => {
  const placeholder = makeMsg({ id: "p", status: "waiting" });
  const user = makeMsg({ id: "u", author_kind: "user", content: "correction" });
  const reconnected = { ...placeholder, created_at: "2026-12-31T00:00:08Z" };
  let state = createInitialChatState([placeholder]);
  state = transitionChatState(state, { type: "SEND_REQUEST", interjection: true, userMsg: user, botPlaceholders: [] }).state;
  state = transitionChatState(state, { type: "MESSAGE_UPSERT", message: reconnected }).state;
  state = transitionChatState(state, { type: "SEND_ACCEPTED", userMsg: user, botMsgs: [] }).state;
  expect(state.messages.map(m => m.id)).toEqual(["u", "p"]);
  const done = { ...reconnected, content: "considered", status: "done" as const };
  state = transitionChatState(state, { type: "MESSAGE_UPSERT", message: done }).state;
  expect(state.messages.map(m => m.id)).toEqual(["u", "p"]);
  expect(transitionChatState(state, { type: "SNAPSHOT", messages: [user, done] }).changed).toBe(false);
});
