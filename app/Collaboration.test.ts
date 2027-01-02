import { FALLBACK_CATALOG } from "./src/api";
import { expect, open, test } from "nsh/test";
import { eventLine, progressLabel, quietMinutes, stageLabel, verdictLabel } from "./src/activity";
import { evidenceRows, meaningfulEvents } from "./src/components/TaskTrail";
import { deliveryLabel, failureText, roomPreview } from "./src/collabText";
import { conversationFrames } from "./src/panelLayout";
import { pendingDot } from "./src/ui/motion";
import { initialConversation, sidebarRooms, sidebarSections } from "./src/sidebar";
import {
  activity,
  sameAgent,
  composerHeight,
  attentionCount,
  plainPreview,
  addressedMembers,
  roomLabel,
  shortTitle,
  stopScope,
  runHistory,
  addressedRun,
  availableMembers,
  descendants,
  mentionedMembers,
  mentionPrefix,
  conversationTurn,
  missingMention,
  idleCallers,
  relatedQuestion,
  taskHistoryId,
  selectedCard,
} from "./src/collaboration";
import { canCite, referenceTarget, draftRooms } from "./src/components/ChatReference";
import { createDraftRouting } from "./src/draftRouting";
import { noteCommand, noteQuote, type SideNote } from "./src/observer";
import { chatTimeline, cardTitle, cardPreview } from "./src/components/CollaborationCard";
import {
  boardGeometry,
  initialPanes,
  orderedTabs,
  paneRows,
  restoreLayout,
  taskPanes,
} from "./src/tileBoard";
import type { Room, RunRecord, RunSummary, Member, Message } from "./src/types";

const member = (id: string, alias: string): Member => ({
  id,
  alias,
  agent_id: id,
  engine: "demo",
  model: "test",
  avatar_color: "#39785a",
  avatar_glyph: "◇",
  is_steward: id === "lead",
});
const team = [member("lead", "Lead"), member("a", "A"), member("b", "Alice")];
const room = (id: string, parent_id?: string): Room => ({
  id,
  parent_id,
  kind: parent_id ? "subthread" : "group",
  title: id,
  members: team,
  steward_id: "lead",
  handoff_budget: 8,
  status: "idle",
  updated_at: "2026-12-10T10:00:00Z",
});
const run = (id: string, root: string, member: string): RunSummary => ({
  id,
  root_id: root,
  member_id: member,
  room_id: "room",
  alias: member,
  status: "running",
  title: id,
  step: 1,
  auto_resume: true,
});

test("nested questions stay attached to the matching live task even when collapsed", () => {
  const group = room("group"),
    a = room("thread", "group"),
    b = room("review", "thread"),
    unrelated = room("other", "group");
  group.active_runs = [run("r", "r", "lead")];
  b.active_runs = [{ ...run("q", "r", "b"), status: "waiting_input", question: "answer?" }];
  unrelated.active_runs = [{ ...run("other", "past", "a"), status: "waiting_input" }];
  const rooms = [group, unrelated, a, b];
  expect(descendants(rooms, "group", { thread: true }).map((x) => x.id)).toEqual(["other", "thread"]);
  expect(descendants(rooms, "group").map((x) => x.depth)).toEqual([1, 1, 2]);
  expect(relatedQuestion(rooms, group)?.room.id).toBe("review");
  group.parent_id = b.id;
  expect(descendants(rooms, "group").length).toBe(3);
});

test("exact mentions, active recipient routing and roster permissions", () => {
  const group = room("root"),
    child = room("child", "root");
  child.members = [{ ...team[1], id: "copy" }];
  expect(availableMembers(child, [group, child], []).map((m) => m.id)).toEqual(["copy", "lead", "b"]);
  child.team_mode = "off";
  expect(availableMembers(child, [group, child], []).map((m) => m.id)).toEqual(["copy"]);
  group.active_runs = [run("busy", "root", "a")];
  expect(addressedRun(group, "", "someone@example.org")?.id).toBe("busy");
  expect(addressedRun(group, "", "@all revise")).toBe(undefined);
  expect(addressedRun(group, "", "@Alice revise")).toBe(undefined);
  expect(addressedRun(group, "a", "@Alice revise")).toBe(undefined);
  expect(addressedMembers(group, "a", "@Alice revise").map((m) => m.id)).toEqual(["b"]);
  expect(mentionedMembers(team, "请@ALICE帮忙").map((x) => x.alias)).toEqual(["Alice"]);
  expect(mentionedMembers(team, "ok@all.test")).toEqual([]);
  expect(
    mentionedMembers(team, "> @all\n  > @Alice\n```sh\n@所有人\n```\n`@Lead` 看看结果 @A").map(
      (m) => m.alias,
    ),
  ).toEqual(["A"]);
  expect(mentionedMembers(team, "@所有人 请回答").length).toBe(3);
});

const messages: Message[] = [
  {
    id: "first",
    room_id: "root",
    author_kind: "user",
    author_name: "You",
    status: "done",
    content: "星桥",
    created_at: "2026-12-10T10:00:00Z",
  },
];
async function openGroup(
  root = room("root"),
  width = 1180,
  children: Room[] = [],
  transcript: Message[] = messages,
  acceptMessages = false,
  records: RunRecord[] = [],
  note?: SideNote,
  stream?: { body: string; delay: number }[],
  realTime = false,
  switches: Record<string, { delay: number; messages: Message[] }> = {},
) {
  const roster = team.map((m) => ({ ...m, name: m.alias }));
  const snapshot = {
    type: "snapshot",
    room_id: "root",
    rooms: [root, ...children],
    messages: transcript,
    observer_rooms: note ? ["root"] : undefined,
  };
  const status = {enabled:true,every:5,turns:2,feedback:{known:1,understood:0,not_relevant:0,not_helpful:0,dismissed:0,discussed:0}};
  return open("./App.tsx", {
    width,
    clock: stream && !realTime ? { time: Date.parse(messages[0].created_at) } : undefined,
    height: 780,
    network: {
      "GET */api/health": { body: { ok: true } },
      "GET */api/fs/dirs?path=*archived": { status: 404, body: { error: "directory not found" } },
      "GET */api/fs/dirs?path=*core": { body: {
        path: "/tmp/tomo/core", parent: "/tmp/tomo", dirs: [{ name: "internal", path: "/tmp/tomo/core/internal" }],
      }},
      "GET */api/fs/dirs*": { body: {
        path: "/tmp/tomo", parent: "/tmp",
        dirs: ["app", "assets", "core", "docs", "scripts", "archived"].map(name => ({
          name, path: "/tmp/tomo/" + name, is_git: name === "app",
        })),
        shortcuts: [{ name: "Home", path: "/tmp" }, { name: "tomo", path: "/tmp/tomo" }],
      }},
      "PATCH */api/rooms/root": { status: 409, body: { error: "busy" } },
      "GET */api/agents": { body: { agents: roster } },
      "DELETE */api/agents/b": { body: { ok: true } },
      "GET */api/config": { body: { config: { locale: "zh" } } },
      "PUT */api/config": { status: 500, body: { error: "could not save local configuration" } },
      "POST */api/providers/probe": { body: { models: Array.from({length: 14}, (_, i) => "example-" + i) } },
      "GET */api/catalog": { body: { items: [] } },
      "POST */api/catalog/refresh": { body: { items: FALLBACK_CATALOG } },
      "PATCH */api/rooms/root/members/b": { body: { room: root } },
      "GET */api/approvals": {
        body: {
          approvals: [
            {
              id: "approval_first",
              run_id: "held",
              room_id: "root",
              title: "核对总数",
              command: "printf '共 80 席'",
              directory: "/tmp/demo",
            },
            {
              id: "approval_other",
              run_id: "not-here",
              room_id: "elsewhere",
              title: "异地命令",
              command: "unrelated",
              directory: "/tmp/elsewhere",
            },
          ],
        },
      },
      "POST */api/approvals/approval_first": { body: { resolved: true } },
      "POST */api/search": {
        body: {
          hits: [
            {
              room_id: "root",
              message_id: "first",
              room_title: "root",
              author: "You",
              excerpt: "星桥匹配结果",
            },
          ],
        },
      },
      "GET */api/outcomes*": {
        body: {
          outcomes: [
            {
              id: "r1",
              room_id: "root",
              message_id: "first",
              alias: "A", member_id: "a",
              title: "核对票数",
              finished_at: "2026-12-31T10:00:00Z",
              preview: "**63** 人",
              status: "done",
              tasks: 2,
              jobs: 1,
              failures: 0,
              declined: 1,
            },
            {
              id: "r2",
              room_id: "root",
              message_id: "first",
              alias: "A", member_id: "a",
              title: "检查异常",
              finished_at: "2026-12-30T10:00:00Z",
              preview: "终端未完成",
              status: "done",
              tasks: 1,
              jobs: 1,
              failures: 1,
              recovered: 1,
              declined: 0,
            },
            {
              id: "fixed", room_id: "root", alias: "A", title: "已补齐的检查",
              finished_at: "2026-12-29T10:00:00Z", preview: "不应继续当成异常的旧提示",
              status: "interrupted", resolution: "recovered", recovered: 2,
              tasks: 2, jobs: 0, failures: 0, declined: 0,
            },
          ],
        },
      },
      "GET */api/runs?room_id=root&view=history": { body: { runs: records.filter((r) => r.room_id === "root") } },
      "GET */api/runs?root_id=*": { body: { runs: records } },
      "GET */api/terminals*": { body: { terminals: [], allowed: !!root.shared_tools } },
      "POST */api/runs/ask1/reply": { body: {} },
      "POST */api/runs/*/stop": { body: { run: { status: "stopping" } } },
      "GET */api/rooms/root/observer": { body: {...status,card:note} },
      "POST */api/rooms/root/observer": { body: {...status} },
      "GET */api/rooms": { body: { rooms: [root, ...children] } },
      "GET */api/rooms/root/messages": { body: { messages: transcript } },
      ...Object.fromEntries(Object.entries(switches).map(([id, response]) => [
        "GET */api/events?room=" + id,
        {
          delay: response.delay,
          body: "data: " + JSON.stringify({ ...snapshot, room_id: id, messages: response.messages }) + "\n\n",
          headers: { "content-type": "text/event-stream" },
          open: true,
        },
      ])),
      "GET */api/events*": {
        body: "data: " + JSON.stringify(snapshot) + "\n\n",
        headers: { "content-type": "text/event-stream" },
        parts: stream,
        open: true,
      },
      "PATCH */api/rooms/root/project-access": {
        body: { room: { ...root, project_access: !root.project_access, shared_tools: !root.project_access } },
      },
      "PATCH */api/rooms/root/codex-sandbox": {
        body: { room: { ...root, codex_sandbox: "workspace-write" } },
      },
      "POST */api/rooms": { status: 409, body: { error: "请重试建群" } },
      "POST */api/rooms/root/messages": acceptMessages
        ? { body: { user_message: { ...messages[0], id: "accepted", content: "收到" }, bot_messages: [] } }
        : { status: 409, body: { error: "请重试发送" } },
    },
  });
}

test("background terminal updates leave the chat alone until manually opened", async () => {
  const terminal = {id: "job", title: "后台检查", room_id: "root", owner_run: "agent", cols: 80, rows: 24, ended: true, exit_code: 0};
  const data = (event: unknown) => "data: " + JSON.stringify(event) + "\n\n";
  const notify = data({type: "terminal_changed", room_id: "root", terminal_id: terminal.id});
  const app = await open("./App.tsx", {
    platform: "macos", width: 1180, height: 780, clock: {time: Date.parse(messages[0].created_at)},
    network: {
      "GET */api/health": { body: { ok: true } },
      "GET */api/config": { body: { config: { locale: "zh" } } },
      "GET */api/agents": { body: { agents: team.map(m => ({...m, name: m.alias})) } },
      "GET */api/catalog": { body: { items: [] } },
      "GET */api/terminals*": { body: { terminals: [terminal], allowed: true } },
      "POST */api/terminals/watch": { body: { frames: [{id: "job", from: 0, next: 0, data: "", ended: true, exit_code: 0}] } },
      "GET */api/events*": {
        body: data({type: "snapshot", room_id: "root", rooms: [room("root")], messages}),
        headers: {"content-type": "text/event-stream"}, open: true,
        parts: [{delay: 1800, body: notify + notify}, {delay: 3000, body: notify}],
      },
    },
  });
  const clock = app.clock!;
  const field = "发消息给 root…";
  await clock.runFor(400);
  await app.waitFor(field);
  await app.type(field, "保留草稿");
  await clock.runFor(2100);
  expect(app.windowIds()).toEqual(["main"]);
  expect(app.shows("收起终端")).toBe(false);
  expect(app.value(field)).toBe("保留草稿");
  await app.press("会话操作");
  await app.press("终端");
  await app.waitFor("后台检查");
  await app.press("收起终端");
  await clock.runFor(3500);
  expect(app.windowIds()).toEqual(["main"]);
  expect(app.shows("收起终端")).toBe(false);
  expect(app.value(field)).toBe("保留草稿");
}, 15000);

test("tool windows preserve the active chat and draft, while explicit navigation takes focus", async () => {
  const rooms = [room("root"), room("design", "root"), room("review", "root")];
  const terminal = {id: "job", title: "job", room_id: "root", cols: 80, rows: 24, ended: true, exit_code: 0};
  const events = [
    {type: "open_room", room_id: "design", view: "window"},
    {type: "open_rooms", room_id: "root", room_ids: ["design", "review"], view: "window"},
    {type: "terminal_changed", room_id: "root", terminal_id: "job", view: "window"},
  ];
  const data = (event: unknown) => "data: " + JSON.stringify(event) + "\n\n";
  const stream = {
    body: data({type: "snapshot", room_id: "root", rooms, messages}),
    headers: {"content-type": "text/event-stream"}, open: true,
  };
  const requests = events.map(data).join("");
  const marker = data({
    type: "message_upsert", room_id: "root",
    message: {...messages[0], id: "replayed", content: "重复请求已送达"},
  });
  const app = await open("./App.tsx", {
    platform: "macos", width: 1180, height: 780, clock: {time: Date.parse(messages[0].created_at)},
    network: {
      "GET */api/health": { body: { ok: true } },
      "GET */api/config": { body: { config: { locale: "zh" } } },
      "GET */api/agents": { body: { agents: team.map(m => ({...m, name: m.alias})) } },
      "GET */api/catalog": { body: { items: [] } },
      "GET */api/terminals*": { body: { terminals: [terminal], allowed: true } },
      "POST */api/terminals/watch": { body: { frames: [{id: "job", from: 0, next: 0, data: "", ended: true, exit_code: 0}] } },
      // A partial subscription must not rescue events dropped from the first chunk.
      "GET */api/events?room=root&also=design&also=review": {
        ...stream, parts: [{delay: 3200, body: requests + marker}],
      },
      "GET */api/events?room=root&also=*": stream,
      "GET */api/events*": {...stream, parts: [{delay: 1800, body: requests}]},
    },
  });
  const clock = app.clock!;
  const field = "发消息给 root…";
  await clock.runFor(400);
  await app.waitFor(field);
  await app.type(field, "草稿保留在原处");
  await clock.runFor(2500);
  await app.waitUntil(() => app.windowIds().length === 4);
  const focused = () => app.windowIds().filter(id => app.window(id).state()?.focused);
  expect(app.windowIds().sort()).toEqual(["conversation-design", "conversation-review", "main", "pty-job"]);
  expect(focused()).toEqual(["main"]);
  expect(app.value(field)).toBe("草稿保留在原处");
  await app.press("会话操作");
  await app.press("新窗口打开");
  await clock.runFor(400);
  expect(focused()).toEqual(["conversation-root"]);
  await clock.runFor(3400);
  await app.waitFor("重复请求已送达");
  expect(focused()).toEqual(["conversation-root"]);
  expect(app.windowIds().length).toBe(5);
}, 15000);

test("chat holds the instructions while the task panel only shows work", async () => {
  const app = await openGroup();
  await app.waitFor("任务记录");
  await app.press("任务记录");
  expect(app.shows("手动分工")).toBe(false);
  expect(app.shows("自动汇总")).toBe(false);
  expect(app.shows("手动汇总")).toBe(false);
  await app.type("发消息给 root…", "请大家先讨论，各自给建议，不需要汇总。");
  await app.press("Send");
  const posts = app.requests().filter((r) => r.method === "POST" && r.url.includes("/rooms/root/"));
  expect(posts.length).toBe(1);
  expect(posts[0].url.endsWith("/messages")).toBe(true);
  expect(JSON.parse(posts[0].body || "{}").content).toBe("请大家先讨论，各自给建议，不需要汇总。");
});

test("the highlighted recipient, child history and display names match the run", () => {
  const group = room("group"),
    x = room("copy01", "group"),
    y = room("copy02", "group");
  x.title = y.title = "Copy";
  group.active_runs = [run("busy", "root", "b")];
  expect(addressedMembers(group).map((a) => a.id)).toEqual(["b"]);
  expect(addressedMembers(group, "", "@A 现在请@Lead").map((a) => a.id)).toEqual(["lead", "a"]);
  expect(addressedMembers(group, "all", "@A")).toEqual([team[1]]);
  expect(roomLabel(x, [x, y])).toBe("Copy · py01");
  expect(roomLabel(x, [x])).toBe("Copy");
  expect(shortTitle("🌊 test\nexample", 4)).toBe("🌊 te…");
  const m = messages[0];
  expect(
    runHistory(
      [
        { ...m, run_id: "a" },
        { ...m, run_id: "b" },
        { ...m, author_kind: "subthread", source_run_id: "a" },
      ],
      "a",
    ).length,
  ).toBe(2);
});

test("failed create keeps the selected members and title for a real retry", async () => {
  const app = await openGroup();
  await app.waitFor("任务记录");
  await app.press("新建会话");
  await app.type("会话名称（可选，留空自动命名）", "星桥重试");
  await app.press("Alice");
  await app.press("发起会话");
  await app.waitFor("请重试建群");
  await app.press("发起会话");
  const creates = app.requests().filter((r) => r.method === "POST" && r.url.endsWith("/rooms"));
  expect(creates.length).toBe(2);
  for (const post of creates) {
    expect(JSON.parse(post.body || "{}")).toEqual({ title: "星桥重试", agent_ids: ["b"] });
  }
});

test("compact picker explicitly addresses a busy member and restores a failed message", async () => {
  const group = room("root");
  group.active_runs = [run("lead-task", "r", "lead"), run("other-task", "r", "b")];
  const app = await openGroup(group, 900);
  await app.waitFor("选择收件人");
  await app.press("选择收件人");
  await app.press("发送到 Alice");
  await app.type("发消息给 root…", "改一下");
  await app.press("Send");
  await app.waitFor("未确认送达，输入已保留 · Error: 请重试发送");
  await app.press("Send");
  const requests = app.requests().filter((r) => r.method === "POST" && r.url.endsWith("/messages"));
  expect(requests.length).toBe(2);
  for (const post of requests) {
    expect(JSON.parse(post.body || "{}")).toEqual({
      content: "改一下",
      target: "b",
      run_id: "other-task",
      mode: "steer",
    });
  }
});

test("inbox sorts the oldest question first and leaves unrelated runs live", () => {
  const t = room("thread", "root"),
    r = room("root");
  t.active_runs = [
    { ...run("ask2", "tree", "a"), status: "waiting_input", waiting_since: "2026-12-10T10:10:05Z" },
  ];
  r.active_runs = [
    run("other", "elsewhere", "b"),
    { ...run("ask1", "tree", "lead"), status: "waiting_input", waiting_since: "2026-12-10T10:09:00Z" },
  ];
  expect(activity([t, r]).map((e) => e.run.id)).toEqual(["ask1", "ask2", "other"]);
  expect(r.active_runs[0].id).toBe("other");
});

test("inbox restores drafts by question and sends the matching run and step", async () => {
  const r = room("root");
  r.active_runs = [
    {
      ...run("ask1", "tree", "a"),
      room_id: "root",
      alias: "A",
      step: 3,
      status: "waiting_input",
      question: "在哪里集合？",
    },
    {
      ...run("ask2", "other", "b"),
      room_id: "root",
      alias: "Alice",
      step: 8,
      status: "waiting_input",
      question: "几点集合？",
    },
  ];
  const app = await openGroup(r);
  await app.waitFor("协作中心");
  await app.press("协作中心");
  await app.waitFor("在哪里集合？");
  await app.type("回复问题 A root", "南门");
  await app.type("回复问题 Alice root", "下午两点");
  await app.press("取消");
  await app.press("协作中心");
  await app.press("回复并继续 A root");
  const answers = app.requests().filter((req) => req.url.endsWith("/reply"));
  expect(answers.length).toBe(1);
  expect(answers[0].url.endsWith("/runs/ask1/reply")).toBe(true);
  expect(JSON.parse(answers[0].body || "{}")).toEqual({ content: "南门", step: 3 });
});

test("Composer action replaces send in place during a run, including attachment-only drafts", async () => {
  const r = room("root");
  r.members = [team[2]];
  r.active_runs = [{...run("job", "job", "b"), room_id: "root", alias: "Alice"}];
  const app = await openGroup(r);
  const field = "发消息给 root…";
  await app.waitFor("label:停止");
  const stop = app.layout("label:停止")!;
  expect(stop.width).toBe(34);
  expect(stop.height).toBe(34);
  expect(app.shows("text:停止")).toBe(false);
  expect(app.shows("Send")).toBe(false);
  expect(stop.y > 690).toBe(true);
  await app.paste(field, {uris: [chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  expect(app.shows("label:停止")).toBe(false);
  expect(app.layout("Send")!.x).toBe(stop.x);
  await app.press("移除附件 nsh.json");
  await app.waitFor("label:停止");
  expect(app.layout("label:停止")!.y).toBe(stop.y);
  await app.type(field, "补充一个要求");
  await app.waitFor("Send");
  expect(app.shows("label:停止")).toBe(false);
  expect(app.layout("Send")!.y).toBe(stop.y);
  expect(app.requests().some(r => r.url.endsWith("/stop"))).toBe(false);
});

test("Composer action protects a new send without delaying a stop in another room", () => {
  const routing = createDraftRouting();
  expect(routing.justSubmitted("one", 10)).toBe(false);
  routing.submitted("one", 1000);
  expect(routing.justSubmitted("two", 1100)).toBe(false);
  expect(routing.justSubmitted("one", 1150)).toBe(true);
  expect(routing.justSubmitted("one", 1350)).toBe(false);
  expect(routing.justSubmitted("one", 100)).toBe(false);
});

test("Composer action counts nested work and terminal jobs without unrelated siblings", () => {
  const group = room("shared");
  const parent = { ...run("branch", "root", "a"), parent_id: "root", remaining: 1 };
  group.active_runs = [
    parent,
    { ...run("other", "root", "lead"), parent_id: "root" },
    { ...run("child", "root", "a"), parent_id: "branch", remaining: 2 },
    { ...run("review", "root", "b"), parent_id: "child" },
  ];
  expect(stopScope(parent, [group])).toEqual({ count: 4, titles: ["child", "review"] });
});

test("Composer action confirms cancellation of related work and only stops the selected run", async () => {
  const r = room("root");
  r.active_runs = [{ ...run("parent", "parent", "a"), room_id: "root", status: "waiting_children", remaining: 2, total: 2 }];
  const app = await openGroup(r, 960);
  await app.waitFor("label:全部停止");
  await app.press("label:全部停止");
  await app.waitFor("确认停止");
  expect(app.shows("确认停止 3 项")).toBe(true);
  expect(app.requests().some(r => r.url.endsWith("/stop"))).toBe(false);
  await app.press("label:确认停止");
  await app.waitUntil(() => app.requests().some(r => r.url.endsWith("/stop")));
  expect(app.requests().filter(r => r.url.endsWith("/stop")).map(r => r.url.split("/api/")[1])).toEqual(["runs/parent/stop"]);
});

test("Composer action clears a pending stop when switching members, and Enter never cancels", async () => {
  const group = room("root");
  group.active_runs = team.slice(1).map(m => ({
    ...run(m.id, m.id, m.id), alias: m.alias, room_id: group.id,
    status: "waiting_children" as const, remaining: 1, total: 2,
  }));
  const app = await openGroup(group);
  await app.waitFor("点名 Alice");
  await app.press("点名 Alice");
  await app.waitFor("label:全部停止");
  await app.press("label:全部停止");
  await app.waitFor("label:确认停止");
  await app.press("点名 A");
  await app.waitFor("label:全部停止");
  expect(app.shows("label:确认停止")).toBe(false);
  await app.submit("发消息给 root…");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

test("Composer action keeps approvals reachable but does not repeat a question already in the reply", async () => {
  const r = room("root");
  const question = "需要我继续吗？";
  r.active_runs = [{...run("held", "held", "a"), status: "waiting_input", question, approval_count: 1}];
  const app = await openGroup(r, 1180, [], [...messages, {
    ...messages[0], id: "ask", author_kind: "bot", author_name: "A", member_id: "a",
    step: 1, run_id: "held", content: question,
  }]);
  await app.waitFor("label:核对命令");
  await app.waitFor(question);
  expect(app.texts().filter(text => text === question).length).toBe(1);
  await app.press("label:核对命令");
  await app.waitFor("核对总数");
});

test("sending a correction while waiting goes directly to the active run with no timing switch", async () => {
  const r = room("root");
  r.active_runs = [{ ...run("a1", "a1", "lead"), status: "waiting_children", remaining: 2, total: 3 }];
  const app = await openGroup(r, 1180, [], messages, true);
  await app.waitFor("发消息给 root…");
  for (const label of ["稍后送达", "立即插话", "切换插话方式", "自动汇总", "手动汇总"]) {
    expect(app.shows(label)).toBe(false);
  }
  await app.type("发消息给 root…", "优先看并发");
  await app.press("Send");
  const post = app.requests().find((req) => req.url.endsWith("/messages") && req.method === "POST");
  expect(JSON.parse(post?.body || "{}")).toEqual({
    content: "优先看并发",
    target: "",
    run_id: "a1",
    mode: "steer",
  });
});

test("command search locates a returned message without sending a prompt", async () => {
  const app = await openGroup();
  await app.waitFor("搜索与切换");
  await app.press("搜索与切换");
  await app.type("搜索会话、成员、终端或消息", "星桥");
  await app.waitFor("星桥匹配结果");
  await app.press("星桥匹配结果");
  await app.waitFor("任务记录");
  const requests = app.requests().filter((req) => req.method === "POST");
  expect(requests.length).toBe(1);
  expect(requests[0].url.endsWith("/search")).toBe(true);
  expect(JSON.parse(requests[0].body || "{}")).toEqual({ query: "星桥", limit: 16 });
});

test("flattening a task preview preserves code and operators", () => {
  expect(plainPreview("## **结论**\n改了 `foo_bar.txt`，2 * 3 = 6。")).toBe(
    "结论 改了 foo_bar.txt，2 * 3 = 6。",
  );
});

test("terminal approval shows only its own exact command and resolves the selected request", async () => {
  const r = room("root");
  r.status = "waiting_approval";
  r.active_runs = [
    {
      ...run("held", "held", "lead"),
      room_id: "root",
      alias: "Lead",
      approval_count: 1,
      status: "waiting_approval",
    },
  ];
  const app = await openGroup(r);
  await app.waitFor("核对命令");
  await app.press("核对命令");
  await app.waitFor("printf '共 80 席'");
  expect(app.texts().includes("unrelated")).toBe(false);
  await app.press("拒绝 核对总数");
  const requests = app.requests().filter((req) => req.method === "POST");
  expect(requests.length).toBe(1);
  expect(requests[0].url.endsWith("/approvals/approval_first")).toBe(true);
  expect(JSON.parse(requests[0].body || "{}")).toEqual({ allow: false });
});

test("badges count every pending decision and question, not just the number of tasks", () => {
  const r = room("root");
  r.active_runs = [
    { ...run("a", "tree", "lead"), approval_count: 2, status: "waiting_approval" },
    { ...run("b", "tree", "a"), status: "waiting_input" },
    run("c", "tree", "b"),
  ];
  expect(attentionCount(activity([r]))).toBe(3);
});

test("Codex workspace access requires user confirmation bound to the saved directory", async () => {
  const r = room("root");
  r.members = [{ ...team[0], engine: "codex" }];
  r.work_dir = "/tmp/synthetic-project";
  r.codex_sandbox = "read-only";
  const app = await openGroup(r);
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.waitFor("Codex 工作区");
  await app.press("Codex 工作区");
  await app.waitFor("确认修改权限");
  expect(app.requests().some((q) => q.method === "PATCH")).toBe(false);
  await app.press("确认修改权限");
  const requests = app.requests().filter((q) => q.method === "PATCH");
  expect(requests.length).toBe(1);
  expect(requests[0].url.endsWith("/rooms/root/codex-sandbox")).toBe(true);
  expect(JSON.parse(requests[0].body || "{}")).toEqual({ mode: "workspace-write", work_dir: r.work_dir });
});
test("Codex access surfaces the old full-access default and disables workspace without a path", async () => {
  const r = room("root");
  r.members = [{ ...team[0], engine: "codex" }];
  const app = await openGroup(r);
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.waitFor("请先保存工作目录，再开启工作区写入。");
  expect(app.texts().includes("可在项目外读写文件、联网及执行命令，无需逐次确认。")).toBe(true);
  expect(app.enabled("Codex 工作区")).toBe(false);
  expect(app.texts().includes("确认修改权限")).toBe(false);
  await app.press("Codex 只读");
  const requests = app.requests().filter((q) => q.method === "PATCH");
  expect(JSON.parse(requests[0].body || "{}")).toEqual({ mode: "read-only" });
});

test("board tabs preserve a user's selection order while statuses change and workers appear", () => {
  const group = room("root"),
    a = room("a", "root"),
    b = room("b", "root");
  const chosen = ["root", "b", "a"];
  const updated = { ...a, status: "working" };
  const tabs = orderedTabs([group, updated, room("new", "root"), b], chosen);
  expect(tabs.map((r) => r.id)).toEqual(["root", "b", "a", "new"]);
  expect(tabs[2].status).toBe("working");
  expect(orderedTabs([group, b], chosen).map((r) => r.id)).toEqual(["root", "b"]);
});

test("pinned layouts keep their order and cannot pull in a different team's conversation", () => {
  const rooms = [room("main"), room("child", "main"), room("review", "child"), room("stranger")];
  const view = restoreLayout(
    { ids: ["review", "main", "main", "missing", "stranger", "child"], grid: true },
    "main",
    rooms,
  );
  expect(view).toEqual({ ids: ["review", "main", "child"], grid: true });
  expect(restoreLayout({ ids: ["stranger", "child"] }, "main", rooms)).toBe(undefined);
  expect(paneRows(["x", "y", "z"], true).map((r) => r.ids)).toEqual([["x"], ["y", "z"]]);
  expect(paneRows(["x", "y", "z", "w"], true).map((r) => r.ids)).toEqual([
    ["x", "y"],
    ["z", "w"],
  ]);
});
test("viewing a specific task isolates historical messages while allowing live replies", () => {
  const item = (id: string, rid: string, ts: number, ongoing = false): RunRecord => ({
    ...run(id, "root", "lead"),
    room_id: rid,
    goal: "x",
    depth: 0,
    budget: 8,
    created_at: new Date(ts).toISOString(),
    updated_at: "",
    status: ongoing ? "waiting_input" : "done",
  });
  expect(
    taskPanes([
      item("root", "r", 100),
      item("one", "a", 200),
      item("question", "b", 300, true),
      item("new", "a", 400),
    ]),
  ).toEqual({ ids: ["r", "a", "b"], history: { r: "root", a: "new" } });
});
test("desktop users can pin a panel set, return to the group and recall the same panes", async () => {
  const app = await openGroup(room("root"), 1180, [
    room("Apple", "root"),
    room("Pear", "root"),
    room("Cherry", "root"),
  ]);
  await app.waitFor("并排查看");
  await app.press("并排查看");
  await app.waitFor("固定布局");
  await app.press("收起会话 Apple");
  await app.waitFor("切换会话 Apple");
  await app.press("切换会话 Apple");
  await app.waitFor("打开会话 Apple");
  await app.press("收起会话 Apple");
  await app.press("固定布局");
  await app.waitFor("已固定");
  await app.press("返回会话");
  await app.press("并排查看");
  await app.waitFor("已固定");
  expect(app.shows("打开会话 Apple")).toBe(false);
  expect(app.shows("打开会话 Pear")).toBe(true);
  expect(app.shows("打开会话 Cherry")).toBe(true);
});

test("recent outcomes expose failures inside successful root tasks and link to the correct result", async () => {
  const app = await openGroup();
  await app.waitFor("协作中心");
  await app.press("协作中心");
  await app.waitFor("核对票数");
  expect(app.texts().includes("63 人")).toBe(true);
  expect(app.shows("已补齐的检查")).toBe(true);
  expect(app.texts().some((x) => x.includes("中断后已恢复"))).toBe(true);
  expect(app.texts().includes("不应继续当成异常的旧提示")).toBe(false);
  await app.press("只看异常");
  await app.waitFor("检查异常");
  expect(app.shows("核对票数")).toBe(false);
  expect(app.shows("已补齐的检查")).toBe(false);
  expect(app.texts().some((x) => x.includes("部分异常"))).toBe(true);
  expect(app.texts().includes("已恢复 1")).toBe(true);
  expect(app.texts().includes("异常 1")).toBe(true);
  await app.press("定位结果 检查异常");
  await app.waitFor("任务记录");
  expect(app.requests().some((r) => r.method === "POST")).toBe(false);
});
test("finished reply shows copy button and hides unused quote button", async () => {
  const reply: Message = {
    ...messages[0],
    id: "answer",
    content: "确认 63 人",
    author_name: "A",
    author_kind: "bot",
    elapsed_ms: 12_400,
    tps: 185,
    completion_tokens: 2300,
  };
  const app = await openGroup(room("root"), 1180, [room("review", "root")], [...messages, reply]);
  await app.waitFor("确认 63 人");
  expect(app.shows("引用 · 确认 63 人")).toBe(false);
  expect(app.shows("复制消息")).toBe(true);
  expect(app.texts().some((t) => t.includes("12.4s") && t.includes("185 tok/s"))).toBe(true);
});

test("total throughput updates under the pointer and expires after silence", async () => {
  const start = Date.now();
  const sample = (at: number, rate: number) => "data: " + JSON.stringify({
    type: "output_rate", room_id: "", output_at_ms: start + at, output_tps: rate,
  }) + "\n\n";
  const app = await open("./App.tsx", {
    platform: "macos", width: 1180, height: 780,
    network: {
      "GET */api/health": { body: { ok: true } },
      "GET */api/config": { body: { config: { locale: "zh" } } },
      "GET */api/events*": {
        body: 'data: {"type":"snapshot","room_id":"","rooms":[]}\n\n',
        headers: { "content-type": "text/event-stream" },
        parts: [
          { delay: 250, body: sample(250, 125) },
          { delay: 1800, body: sample(2050, 300) },
        ],
        open: true,
      },
      "GET */api/*": { body: {} },
    },
  });
  await app.waitFor("协作中心");
  await app.hover("协作中心");
  await app.waitFor("全部机器人 · 近 3 秒合计 ≈125.0 tok/s");
  const second = "全部机器人 · 近 3 秒合计 ≈300.0 tok/s";
  await app.waitFor(second);
  expect(app.accessibility("协作中心")?.description).toBe(second);
  await app.waitFor(second, { state: "gone" });
  expect(app.accessibility("协作中心")?.description).toBe("协作中心");
}, 12000);

test("finished telemetry uses the actual output count even with a legacy speed", async () => {
  const reply: Message = {
    ...messages[0], id: "reply-usage", author_name: "A", author_kind: "bot", status: "done",
    content: "完成统计", elapsed_ms: 24818, completion_tokens: 446, tps: 299.731,
    usage: { output_tokens: 2411, first_text_ms: 23330, tool_calls: 1 },
  };
  const app = await openGroup(room("root"), 1180, [], [...messages, reply]);
  await app.waitFor("完成统计");
  expect(app.texts().some((t) => t.includes("24.8s · 2.4k tok · 均速 97.1 tok/s"))).toBe(true);
  expect(app.texts().some((t) => t.includes("300 tok/s"))).toBe(false);
});

test("a chat quote is constrained to its original group and a peer reply points to the question", () => {
  const root = room("root"),
    worker = room("worker", "root"),
    nested = room("nested", "worker"),
    sib = room("sib", "root"),
    other = room("elsewhere");
  expect(
    draftRooms([worker, sib, root, other, nested], "nested", ["elsewhere", "sib"]).map((r) => r.id),
  ).toEqual(["worker", "root", "sib", "nested"]);
  expect(draftRooms([worker, nested], "nested", [])).toEqual([]);
  expect(draftRooms([worker, { ...nested, id: "root" }], "worker", [])).toEqual([]);
  const peer: Message = {
    ...messages[0],
    author_kind: "relay",
    source_room_id: "worker",
    in_reply_to: "question",
    source_message_id: "old",
  };
  expect(canCite(peer)).toBe(true);
  expect(canCite({ ...peer, delivery: "queued" })).toBe(false);
  expect(canCite({ ...peer, status: "streaming" })).toBe(false);
  expect(referenceTarget(peer).message).toBe("question");
  expect(referenceTarget({ ...peer, in_reply_to: undefined, reply_message_id: "response" }).message).toBe(
    "response",
  );
  expect(composerHeight(86, "pane")).toBe(88);
  expect(composerHeight(4000, "compact")).toBe(72);
  expect(sameAgent(team[0], { ...team[0], id: "copy" })).toBe(true);
  expect(sameAgent(team[0], { ...team[0], model: "other" })).toBe(false);
  expect(sameAgent(team[0], { ...team[0], endpoint_id: "other" })).toBe(false);
});
test("flat sidebar keeps active conversations, terminals and drafts without forcing an ancestor", () => {
  const busy = room("task", "mid");
  busy.status = "waiting_dependencies";
  const rooms = [
    room("r"),
    room("mid", "r"),
    busy,
    room("doc", "r"),
    room("idle", "r"),
    room("terminal", "r"),
    room("current"),
    room("other"),
  ];
  const focused = { shown: ["current", "terminal"], drafts: { doc: "保留草稿", idle: "  " } };
  expect(sidebarRooms(rooms, focused).map((r) => r.id)).toEqual(["task", "doc", "terminal", "current"]);
  expect(sidebarRooms(rooms)).toEqual(rooms);
});
test("mention picker skips code, quotations and email", () => {
  expect(mentionPrefix("请 @Al")).toBe("Al");
  expect(mentionPrefix("请@")).toBe("");
  for (const input of ["name@work", "actual @A ", "> @A", "\x60@A", "~~~\n@A"])
    expect(mentionPrefix(input)).toBe(undefined);
});
test("a terminal dock preserves a four-way comparison and small windows can still reach every panel", () => {
  expect(boardGeometry(1180, 780, 4, true)).toEqual({
    dockWidth: 420,
    columns: 2,
    wide: true,
    forcedGrid: true,
  });
  expect(boardGeometry(1180, 780, 3, false).columns).toBe(3);
  expect(boardGeometry(1180, 630, 3, true).dockWidth).toBe(0);
  expect(boardGeometry(980, 780, 4, true).dockWidth).toBe(0);
  expect(boardGeometry(2100, 880, 4, true).forcedGrid).toBe(false);
});

test("a peer can take the lead while a different teammate is busy", async () => {
  const group = room("root");
  group.active_runs = [run("busy", "ongoing", "lead")];
  expect(idleCallers(group).map((m) => m.id)).toEqual(["a", "b"]);
  const app = await openGroup(group);
  await app.waitFor("点名 A");
  await app.press("点名 A");
  await app.type("发消息给 root…", "和 Alice 一起讨论项目");
  await app.press("Send");
  const post = app.requests().find((req) => req.url.endsWith("/messages") && req.method === "POST");
  expect(JSON.parse(post?.body || "{}")).toEqual({
    content: "和 Alice 一起讨论项目",
    target: "a",
    mode: "steer",
  });
});

test("selected avatar travels to panes with the draft and clears after a successful send", async () => {
  const app = await openGroup(room("root"), 1180, [room("review", "root")], messages, true);
  await app.waitFor("点名 Alice");
  await app.press("点名 Alice");
  await app.type("发消息给 root…", "查一下日期");
  await app.press("并排查看");
  await app.waitFor("自动选择 root");
  await app.press("返回会话");
  await app.waitFor("指定成员");
  await app.press("Send");
  await app.waitFor("收到");
  expect(app.shows("自动选择")).toBe(false);
  const body = JSON.parse(
    app.requests().find((r) => r.method === "POST" && r.url.endsWith("/messages"))?.body || "{}",
  );
  expect(body).toEqual({ content: "查一下日期", target: "b", mode: "steer" });
});

test("an explicit mention takes over from the avatar without a hidden second address", async () => {
  const app = await openGroup(room("root"), 1180, [], messages, true);
  await app.waitFor("点名 Alice");
  await app.press("点名 Alice");
  await app.type("发消息给 root…", "@A 查一下日期");
  await app.press("Send");
  const body = JSON.parse(
    app.requests().find((r) => r.method === "POST" && r.url.endsWith("/messages"))?.body || "{}",
  );
  expect(body).toEqual({ content: "@A 查一下日期", target: "", mode: "steer" });
});

test("a late acknowledgement cannot clear a newer selection, including selecting the same AI", () => {
  const routes = createDraftRouting();
  routes.choose("r", "b");
  const first = routes.read("r");
  routes.choose("q", "a");
  routes.choose("r", "b");
  routes.sent("r", first);
  expect(routes.read("r")).toEqual({ target: "b" });
  routes.typed(room("r"), "@A Hello");
  expect(routes.read("r").target).toBe("");
  expect(routes.read("q").target).toBe("a");
});

test("an unfinished handle or a missing default cannot silently dispatch to a bystander", () => {
  const group = room("g");
  for (const text of ["@", "麻烦 @Al", "@Alice @Le", "@nobody 查人数"]) {
    expect(missingMention(group, "", text)).toBe(true);
    expect(addressedMembers(group, "", text)).toEqual([]);
  }
  for (const text of [
    "请@Alice帮忙",
    "@all hello",
    "去看 user@example.org",
    "`@A`",
    "> @nobody",
    "@scope/project",
  ]) {
    expect(missingMention(group, "", text)).toBe(false);
  }
  group.steward_id = "";
  group.members = team.map((m) => ({ ...m, is_steward: false }));
  expect(addressedMembers(group, "", "hello")).toEqual([]);
  expect(addressedMembers(group, "", "@A hello")[0]?.id).toBe("a");
  expect(addressedMembers(group, "b", "hello")[0]?.id).toBe("b");
});

test("task cards group only adjacent work from the same caller and leave raw history intact", () => {
  const card = (id: string, caller: string, roomId = id): Message => ({
    ...messages[0],
    id,
    author_kind: "subthread",
    author_name: "A",
    caller_alias: caller,
    source_run_id: caller,
    run_id: id,
    subthread_id: roomId,
    subthread_title: "A 子区",
    content: "A",
  });
  const raw = [
    card("1", "alice"),
    card("2", "alice"),
    card("3", "bob"),
    messages[0],
    card("4", "bob"),
    card("5", "bob", "4"),
  ];
  const before = JSON.stringify(raw);
  const shown = chatTimeline(raw);
  expect(shown.map((row) => row.id)).toEqual(["1", "3", "first", "4", "5"]);
  expect(shown[0].assignments?.map((m) => m.id)).toEqual(["1", "2"]);
  expect(shown[1].caller_alias).toBe("bob");
  expect(cardTitle(shown[0])).toBe("A");
  expect(cardPreview(shown[0])).toBe("");
  expect(JSON.stringify(raw)).toBe(before);
});

test("current and historical assignments in reused conversations link to the actual initiator", () => {
  const shared = room("shared", "origin");
  shared.last_run_id = "later";
  const transcript: Message[] = ["early", "later"].flatMap((id, i) => [
    {
      ...messages[0],
      run_id: id,
      id: id + "-start",
      caller_alias: "sender" + i,
      source_room_id: "group" + i,
    },
    { ...messages[0], run_id: id, id: id + "-end", member_id: i ? "b" : "a", author_kind: "bot" as const },
  ]);
  const now = conversationTurn(shared, transcript);
  expect([now.speaker?.id, now.source, now.caller]).toEqual(["b", "group1", "sender1"]);
  const past = conversationTurn(shared, transcript, "early");
  expect([past.speaker?.id, past.source, past.caller]).toEqual(["a", "group0", "sender0"]);
  shared.last_run_id = "unrelated";
  expect(conversationTurn(shared, transcript).caller).toBe(undefined);
});

test("free tiles, question navigation and quote destinations follow the current collaboration", () => {
  const a = room("a"),
    b = room("b"),
    c = room("c", "a"),
    d = room("d");
  const rooms = [a, b, c, d];
  a.active_runs = [run("root", "shared", "lead")];
  b.active_runs = [{ ...run("b", "shared", "b"), status: "waiting_input" }];
  expect(initialPanes(a, rooms, [])).toEqual(["a", "b"]);
  expect(relatedQuestion(rooms, a)?.room.id).toBe("b");
  expect(restoreLayout({ ids: ["a", "d"], grid: false, chosen: true }, "a", rooms)?.ids).toEqual(["a", "d"]);
  expect(draftRooms(rooms, a.id, ["d"]).map((r) => r.id)).toEqual(["a", "c"]);
  a.linked_room_ids = ["b"];
  b.linked_room_ids = ["a", "d"];
  d.linked_room_ids = ["b"];
  expect(draftRooms(rooms, a.id, ["b", "d"]).map((r) => r.id)).toEqual(["b", "a", "c"]);
  a.active_runs = [];
  b.active_runs = [];
  a.last_run_id = "root";
  const card: Message = {
    ...messages[0],
    author_kind: "subthread",
    source_run_id: "root",
    subthread_id: "b",
  };
  expect(initialPanes(a, rooms, [card])).toEqual(["a", "b"]);
});

test("a linked group with multiple pending questions opens the exact matching task", () => {
  const caller = room("root"),
    shared = room("elsewhere");
  caller.active_runs = [run("x", "x", "lead")];
  shared.active_runs = [
    { ...run("other", "independent", "a"), status: "waiting_input", question: "another topic?" },
    { ...run("ask1", "x", "b"), alias: "Alice", status: "waiting_input", question: "which gate?" },
  ];
  shared.last_run_id = "other";
  const question = relatedQuestion([caller, shared], caller);
  expect(question?.run.id).toBe("ask1");
  expect(question?.run.question).toBe("which gate?");
  expect(taskHistoryId(shared, "ask1")).toBe("");
  const oldCard = { ...messages[0], subthread_id: shared.id, run_id: "past" };
  expect(selectedCard(oldCard, shared, "past")).toBe(true);
  expect(selectedCard(oldCard, shared, "")).toBe(false);
  expect(selectedCard({ ...oldCard, run_id: "ask1" }, shared, "")).toBe(true);
});

test("the source conversation can answer the right person without the group's default taking over", async () => {
  const caller = room("root"),
    shared = room("shared");
  caller.active_runs = [{ ...run("x", "x", "lead"), status: "waiting_children" }];
  shared.active_runs = [
    { ...run("other", "other", "lead"), status: "waiting_input", question: "别的问题" },
    { ...run("ask1", "x", "b"), alias: "Alice", status: "waiting_input", question: "哪个门？" },
  ];
  const app = await openGroup(caller, 1180, [shared]);
  await app.waitFor("Alice · 哪个门？");
  await app.press("回复问题");
  await app.waitFor("发送到 shared");
  expect(app.shows("发送消息到 shared")).toBe(false);
  expect(app.shows("text:停止")).toBe(false);
  await app.type("发送到 shared", "七号门");
  expect(app.shows("发送消息到 shared")).toBe(true);
  await app.press("发送消息到 shared");
  const post = app.requests().find((r) => r.url.endsWith("/ask1/reply"));
  expect(JSON.parse(post?.body || "{}")).toEqual({ content: "七号门", step: 1 });
});

test("side dividers track drags, keep independent widths and preserve a live draft", async () => {
  const app = await openGroup(room("root"), 1500);
  const side = "调整侧栏宽度",
    panel = "调整右侧面板宽度";
  await app.waitFor(side);
  await app.type("发消息给 root…", "保留我的草稿");
  const start = app.layout(side)!.x;
  await app.drag(side, { x: 60 });
  expect(app.layout(side)!.x - start).toBe(60);
  await app.press("任务记录");
  await app.waitFor(panel);
  const right = app.layout(panel)!.x;
  await app.drag(panel, { x: -80 });
  expect(app.layout(panel)!.x - right).toBe(-80);
  expect(app.layout(side)!.x - start).toBe(60);
  expect(app.value("发消息给 root…")).toBe("保留我的草稿");
  const saved = JSON.parse(app.storage()["tomo.splitters.v1"]);
  expect(saved.sidebar).toBe(328);
  expect(saved.tasks).toBe(430);
});

test("resizing conversations preserves the two independent drafts and the recipient", async () => {
  const app = await openGroup(room("root"), 1180, [room("review", "root")]);
  await app.waitFor("点名 Alice");
  await app.press("点名 Alice");
  await app.type("发消息给 root…", "我在左边");
  await app.press("并排查看");
  const line = "调整会话分栏";
  await app.waitFor(line);
  await app.type("发送到 review", "我在右边");
  const start = app.layout(line)!.x;
  await app.drag(line, { x: -100 });
  expect(app.layout(line)!.x - start).toBe(-100);
  expect(app.value("发送到 root")).toBe("我在左边");
  expect(app.value("发送到 review")).toBe("我在右边");
  expect(app.shows("自动选择 root")).toBe(true);
});

test("project tool access confirms the saved folder once and can be revoked", async () => {
  const root = room("root");
  root.work_dir = "/tmp/review-project";
  const app = await openGroup(root);
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.waitFor("让所有 AI 共用");
  await app.press("让所有 AI 共用");
  await app.waitFor("确认完全访问");
  expect(app.texts().includes(root.work_dir)).toBe(true);
  expect(app.requests().some((r) => r.method === "PATCH")).toBe(false);
  await app.press("确认完全访问");
  await app.waitFor("取消共享");
  await app.press("取消共享");
  const patches = app.requests().filter((r) => r.url.endsWith("/project-access") && r.method === "PATCH");
  expect(patches.map((r) => JSON.parse(r.body || "{}"))).toEqual([
    { enabled: true, work_dir: root.work_dir },
    { enabled: false, work_dir: root.work_dir },
  ]);
});

test("a running sibling prevents the project permission change until the work ends", async () => {
  const root = room("root"),
    child = room("review", "root");
  child.work_dir = root.work_dir = "/tmp/review-project";
  child.active_runs = [run("child-task", "root-task", "lead")];
  const app = await openGroup(root, 1180, [child]);
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.waitFor("项目内的任务结束后可修改。");
  expect(app.enabled("让所有 AI 共用")).toBe(false);
  expect(app.requests().some((r) => r.method === "PATCH")).toBe(false);
});

test("a conversation preview and the terminal have independent draggable dividers", async () => {
  const child = room("review", "root");
  const card: Message = {
    ...messages[0],
    id: "review-card",
    author_kind: "subthread",
    author_name: "A",
    subthread_title: "项目界面评审",
    subthread_id: child.id,
    subthread_status: "error",
    source_run_id: "source",
    run_id: "review-task",
    content: "当前权限未允许该操作，模型未返回其他结果",
  };
  child.last_run_id = "review-task";
  const app = await openGroup(room("root"), 1512, [child], [...messages, card]);
  await app.waitFor("项目界面评审");
  expect(app.texts().includes(failureText(card.content))).toBe(true);
  expect(app.texts().includes("异常 1")).toBe(true);
  expect(app.texts().includes("权限受限")).toBe(true);
  await app.press("项目界面评审");
  const line = "调整右侧面板宽度";
  await app.waitFor(line);
  await app.type("发送到 review", "仅右边的意见");
  const first = app.layout(line)!.x;
  await app.drag(line, { x: -88 });
  expect(app.layout(line)!.x - first).toBe(-88);
  await app.press("会话操作");
  await app.press("终端");
  await app.waitFor("新建终端");
  await app.waitFor("设置本会话的 AI 终端权限");
  await app.press("设置本会话的 AI 终端权限");
  expect(app.shows("逐条确认")).toBe(true);
  await app.press("取消");
  expect(app.shows("逐条确认")).toBe(false);
  const second = app.layout(line)!.x;
  await app.drag(line, { x: 66 });
  expect(app.layout(line)!.x - second).toBe(66);
  await app.press("收起终端");
  await app.press("项目界面评审");
  await app.waitFor("发送到 review");
  expect(app.layout(line)!.x - first).toBe(-88);
  expect(app.value("发送到 review")).toBe("仅右边的意见");
  const stored = JSON.parse(app.storage()["tomo.splitters.v1"]);
  expect(stored.preview).toBe(460);
  expect(stored.terminal).toBe(434);
  expect(app.requests().some((r) => r.method === "POST")).toBe(false);
  expect(app.requests().some((r) => r.method === "PATCH")).toBe(false);
});

test("an empty terminal panel separates current project access from the revoke action", async () => {
  const root = { ...room("root"), work_dir: "/tmp/tomo", shared_tools: true, project_access: true };
  const app = await openGroup(root, 1160);
  await app.waitFor("会话操作");
  await app.press("会话操作");
  await app.press("终端");
  await app.waitFor("关闭项目终端权限");
  expect(app.texts().includes("项目终端权限 · 已开启")).toBe(true);
  expect(app.count("新建终端")).toBe(1);
  expect(app.shows("在新窗口中新建终端")).toBe(true);
  await app.press("收起终端");
  expect(app.requests().some(r => r.method === "PATCH" || r.method === "POST")).toBe(false);
});

test("feedback distinguishes live steering, restarted providers and failed historical tasks", () => {
  expect(deliveryLabel({ ...messages[0], delivery: "steered" })).toBe("已实时送达");
  expect(deliveryLabel({ ...messages[0], delivery: "restarted" })).toBe("已中断并接续");
  expect(
    deliveryLabel({ ...messages[0], delivery: "delivered", deliveries: { a: "steered", b: "restarted" } }),
  ).toBe("已送达 · 2/2");
  expect(failureText("context deadline exceeded")).toBe("上次执行超时，未收到完整答复。");
  expect(failureText("当前权限未允许该操作，模型未返回其他结果").includes("只允许读取和搜索")).toBe(true);
  expect(failureText("permission unchanged")).toBe("permission unchanged");
  expect(failureText("internal", "auth").includes("模型服务")).toBe(true);
  expect(failureText("internal", "permission").includes("检查授权")).toBe(true);
  expect(failureText("internal", "capacity").includes("限流")).toBe(true);
  expect(failureText("internal", "timeout").includes("超时")).toBe(true);
  expect(failureText("internal", "missing").includes("本地引擎")).toBe(true);
  expect(failureText("internal", "empty").includes("没有返回")).toBe(true);
});

test("Codex sign-in details stay out of error previews without altering normal replies", async () => {
  const raw = "unexpected status 401 Unauthorized: missing authentication, request id: internal-id";
  const r = { ...room("root"), status: "error", last_preview: raw };
  const friendly = failureText(raw);
  expect(friendly.includes("登录验证")).toBe(true);
  expect(friendly).toBe(failureText("Codex 登录验证失败（401）。请确认本机已登录后重试。"));
  expect(roomPreview(r)).toBe(friendly);
  expect(roomPreview({ ...r, status: "done" })).toBe(raw);
  expect(failureText("unexpected status 4012")).toBe("unexpected status 4012");
  const app = await openGroup(r, 1180, [], [...messages, {
    ...messages[0], id: "old", author_kind: "bot", member_id: "a", author_name: "A",
    status: "error", error: raw, content: "",
  }]);
  await app.waitFor(friendly);
  expect(app.texts().some(s => s.includes("internal-id"))).toBe(false);
  await app.press("首页");
  await app.waitFor("继续 root");
  expect(app.texts().some(s => s.includes("internal-id"))).toBe(false);
});

test("an exact returned answer appears once without hiding distinct updates or peer Q&A", () => {
  const card: Message = {
    ...messages[0],
    id: "task",
    author_kind: "subthread",
    source_run_id: "origin",
    subthread_status: "done",
    subthread_id: "child",
    run_id: "assigned",
    content: "完整的建议",
  };
  const relay: Message = {
    ...messages[0],
    id: "relay",
    author_kind: "relay",
    source_run_id: "assigned",
    source_room_id: "child",
    run_id: "origin",
    delivery: "cancelled",
    content: "完整的建议",
  };
  const history = [card, relay];
  expect(chatTimeline(history).map((r) => r.id)).toEqual(["task"]);
  expect(chatTimeline(history, relay.id).map((r) => r.id)).toEqual(["task", "relay"]);
  for (const extra of [
    { source_run_id: "other" },
    { run_id: "other" },
    { in_reply_to: "q" },
    { peer_question: true },
    { content: "说到一半" },
    { delivery: "queued" as const },
    { source_room_id: "unrelated" },
  ])
    expect(chatTimeline([card, { ...relay, ...extra }]).length).toBe(2);
  const returns = (a: string, b: string) =>
    chatTimeline([
      { ...card, content: a },
      { ...relay, content: b },
    ]).length;
  expect(returns("建议为 error 行加高亮。", "建议为error行加高亮。（76字）")).toBe(1);
  expect(returns("请看第 1 2 项", "请看第 12 项")).toBe(2);
  expect(returns("这是一条意见。", "这是一条意见。（有争议）")).toBe(2);
  expect(history.length).toBe(2);
});

test("batch windows fit the current display including a second display left of the primary", () => {
  const area = { origin: { x: -1512, y: 33 }, size: { width: 1512, height: 850 } };
  for (const n of [2, 3, 4, 5, 6, 7, 8]) {
    const frames = conversationFrames(area, n);
    expect(frames.length).toBe(n);
    frames.forEach((f, i) => {
      expect(f.origin.x >= area.origin.x && f.origin.y >= area.origin.y).toBe(true);
      expect(f.size.width >= 350 && f.size.height >= 350).toBe(true);
      expect(f.origin.x + f.size.width <= 0 && f.origin.y + f.size.height + 36 <= 883).toBe(true);
      for (const other of frames.slice(0, i)) {
        expect(
          other.origin.x + other.size.width <= f.origin.x ||
            other.origin.y + other.size.height + 36 <= f.origin.y,
        ).toBe(true);
      }
    });
  }
  expect(conversationFrames(area, 1)).toEqual([]);
  expect(conversationFrames(undefined, 2)).toEqual([]);
  expect(conversationFrames({ ...area, size: { width: 750, height: 640 } }, 3).length).toBe(2);
});

test("four panes retain a resized row when leaving and reopening the board", async () => {
  const app = await openGroup(room("root"), 1180, [
    room("A1", "root"),
    room("A2", "root"),
    room("A3", "root"),
  ]);
  await app.waitFor("并排查看");
  await app.press("并排查看");
  const divider = "调整上下分栏";
  await app.waitFor(divider);
  const before = app.layout(divider)!.y;
  await app.drag(divider, { y: 52 });
  expect(app.layout(divider)!.y - before).toBe(52);
  await app.press("返回会话");
  await app.press("并排查看");
  await app.waitFor(divider);
  expect(Math.abs(app.layout(divider)!.y - before - 52) < 2).toBe(true);
  const sizes = JSON.parse(app.storage()["tomo.splitters.v1"]).ratios.row2;
  expect(sizes[0] > 0.5 && sizes[1] < 0.5).toBe(true);
});

test("Chinese draft height follows the actual width and line wrapping without losing text", async () => {
  const app = await openGroup(room("root"), 1512);
  const field = "发消息给 root…";
  const message =
    "请大家分别复核项目的前端和后端，讨论现状和改进方向，重点看看交互是否清楚，失败后有没有引导，最后告诉我接下来应该先做什么。";
  await app.waitFor(field);
  await app.type(field, message);
  const wide = app.layout(field)!;
  await app.press("任务记录");
  const line = "调整右侧面板宽度";
  await app.waitFor(line);
  await app.drag(line, { x: -170 });
  const medium = app.layout(field)!;
  expect(medium.width < wide.width).toBe(true);
  expect(medium.height >= wide.height).toBe(true);
  expect(app.value(field)).toBe(message);
  // A 61-character draft can still fit on two lines at ~560px. Continue
  // until the same text needs a third line, then verify it contracts again.
  await app.drag(line, { x: -190 });
  const narrow = app.layout(field)!;
  expect(narrow.width < medium.width).toBe(true);
  expect(narrow.height > wide.height).toBe(true);
  expect(app.value(field)).toBe(message);
  await app.drag(line, { x: 430 });
  expect(app.layout(field)!.height < narrow.height).toBe(true);
  expect(app.value(field)).toBe(message);
  await app.type(field, "很多补充要求".repeat(100));
  expect(app.layout(field)!.height).toBe(122);
  expect(app.requests().some((r) => r.method === "POST")).toBe(false);
});

test("public progress only flags a genuinely quiet active model and prioritizes human input", () => {
  const now = Date.parse("2026-12-31T10:05:31Z");
  const start = "2026-12-31T10:00:00Z";
  const quiet = { ...run("quiet", "r", "A"), activity_at: start };
  const group = room("root");
  group.active_runs = [
    { ...run("busy","r","Lead"), activity: "writing", activity_at: "2026-12-31T10:05:30Z" },
    quiet, { ...run("question","r","Alice"), status: "waiting_input" },
  ];
  expect(activity([group],now).map((x) => x.run.id)).toEqual(["question", "quiet", "busy"]);
  for (const phase of ["queued","waiting_input","waiting_children","waiting_approval","waiting_dependencies","done","cancelled"]) {
    expect(quietMinutes(phase,start,now)).toBe(0);
  }
  expect(quietMinutes("running","unavailable",now)).toBe(0);
  expect(quietMinutes("running",start,now)).toBe(5);
  expect(progressLabel(quiet,now)).toBe("5 分钟无新进度");
  expect(progressLabel({ ...quiet, status: "error", issue: "auth" },now)).toBe("需登录");
  expect(progressLabel({ ...quiet, status: "error", issue: "timeout" },now)).toBe("等待超时");
  expect(progressLabel({ ...quiet, status: "done", issue: "permission" },now)).toBe("已完成");
  expect(verdictLabel(undefined, "error", 1, false, "unknown")).toBe("异常");
  expect(verdictLabel("blocked", "error", 1, false, "permission")).toBe("待核实");
  expect(verdictLabel("revise","done")).toBe("需修订");
  expect(verdictLabel("blocked","error")).toBe("待核实");
  expect(verdictLabel("revise","done",1,true)).toBe("已退回修订");
  expect(verdictLabel("pass","done",2)).toBe("复验通过");
  expect(stageLabel("正在执行 MCP Tool tomo_ask_user…")).toBe("正在提问");
  expect(plainPreview("依据\n```go\nconst limit = 30\n```\n结论")).toBe("依据 const limit = 30 结论");
  expect(plainPreview("[client.go](file:///project/client.go#L5)")).toBe("client.go");
  const step = { alias: "Alice", step: 1, at: start };
  const log = meaningfulEvents([
    { ...step, kind: "queued" }, { ...step, kind: "running" },
    { ...step, kind: "handoff", detail: "A" }, { ...step, kind: "verified", detail: "pass" },
    { ...step, kind: "done" },
  ]);
  expect(log.length).toBe(3);
  expect(eventLine(log[1])).toBe("A → Alice");
  expect(eventLine(log[2])).toBe("复核通过");
});

test("task history shows the handoff, checkpoint and checked source with no workflow buttons", async () => {
  const time = "2026-12-31T10:00:00Z";
  const common = { status: "done", budget: 8, goal: "检查计算", created_at: time, updated_at: time } as const;
  const root: RunRecord = {
    ...run("r", "r", "Lead"), ...common, depth: 0, room_id: "root", title: "核对结果", children: ["v"],
    events: [{ at: time, alias: "Lead", step: 1, kind: "handoff", detail: "A" }],
    prior_alias: "A", checkpoint: {summary: "已核对两路结果", step: 1, at: time}, result: "交接成功",
  };
  const review: RunRecord = {
    ...run("v","r","Alice"), ...common, room_id: "side", depth: 1, phase: "review", verdict: "pass", parent_id:"r",
    title: "核对工时", evidence: [{path:"hours.go",line:32,contains:"const shift = 6"}],
    events: [{ at: time, alias: "Alice", step: 1, kind: "verified", detail:"pass" }],
  };
  const app = await openGroup(room("root"), 1512, [room("side","root")], messages, false, [root,review]);
  await app.waitFor("任务记录");
  await app.press("任务记录");
  await app.waitFor("hours.go:32");
  expect(app.shows("复核通过")).toBe(true);
  expect(app.shows("const shift = 6")).toBe(true);
  expect(app.shows("A → Lead")).toBe(true);
  await app.press("执行记录 核对结果");
  await app.waitFor("已核对两路结果");
  expect(app.shows("执行记录")).toBe(true);
  expect(app.shows("原始要求")).toBe(true);
  expect(app.shows("任务结果")).toBe(true);
  // Reproduce a populated, expanded panel at the desktop's saved widths.
  const left = "调整侧栏宽度", right = "调整右侧面板宽度";
  await app.drag(left, { x: 98 });
  await app.drag(right, { x: -70 });
  const divider = app.layout(right)!.x;
  const side = app.layout(left)!.x;
  await app.type("发消息给 root…", "只看这一路");
  await app.drag(right, { x: -80 });
  expect(app.layout(right)!.x).toBe(divider - 80);
  expect(app.layout(left)!.x).toBe(side);
  expect(app.shows("已核对两路结果")).toBe(true);
  await app.drag(right, { x: 80 });
  expect(app.layout(right)!.x).toBe(divider);
  expect(app.value("发消息给 root…")).toBe("只看这一路");
  expect(app.shows("自动汇总")).toBe(false);
  expect(app.shows("手动汇总")).toBe(false);
});

test("a linked retry clears the stale alarm without replacing the original chat or error", async () => {
  const prior: Message = {
    ...messages[0], id:"failed", author_kind:"subthread", author_name:"A", subthread_title:"恢复规则",
    source_run_id:"origin", run_id:"failed", subthread_id:"side", subthread_status:"interrupted",
    content:"服务重启，回复已中断，请重新发送。",
  };
  const next: Message = {
    ...prior, id:"fixed", run_id:"fixed", task_retry_of:"failed", source_run_id:"later",
    subthread_status:"done", content:"只补了缺失的结果",
  };
  const unrelated = { ...next, id:"unrelated", run_id:"unrelated", task_retry_of:"elsewhere" };
  const original = [prior, messages[0], next];
  expect(chatTimeline([prior,unrelated])[0].replacement_status).toBe(undefined);
  expect(chatTimeline(original)[0].replacement_status).toBe("done");
  expect(prior.subthread_status).toBe("interrupted");
  expect(prior.replacement_status).toBe(undefined);
  expect(cardPreview(chatTimeline(original)[0])).toBe("");
  expect(plainPreview("[retry.go](file:///path/truncated…")).toBe("retry.go");
  const app = await openGroup(room("root"), 1320, [room("side","root")], original);
  await app.waitFor("中断后已恢复");
  expect(app.shows("已恢复")).toBe(true);
  expect(app.shows("服务重启，回复已中断，请重新发送。")).toBe(false);
  expect(app.shows("继续任务")).toBe(false);
});


test("a queued review stays distinct from a quiet model, even in a compact card", async () => {
  const card: Message = {
    ...messages[0],
    id: "queued-review",
    author_kind: "subthread",
    author_name: "A",
    subthread_title: "超时规则 · 复核 1",
    source_run_id: "origin",
    run_id: "review",
    subthread_id: "side",
    subthread_status: "working",
    task_phase: "review",
    task_activity: "queued",
    task_activity_at: "2021-06-03T12:00:00Z",
    content: "",
  };
  const app = await openGroup(room("root"), 1320, [room("side","root")], [card]);
  await app.waitFor("超时规则 · 复核 1");
  expect(app.shows("排队中")).toBe(true);
  expect(app.shows("复核中")).toBe(false);
});

test("repeated source paths fold by file only in the compact evidence list", () => {
  const proofs = [
    { path: "core/check.go", line: 41, contains: "late" },
    { path: "client/check.go", line: 41, contains: "different" },
    { path: "core/check.go", line: 3, contains: "first" },
    { path: "core/check.go", line: 41, contains: "second fragment" },
  ];
  const compact = evidenceRows(proofs, false);
  expect(compact.map((r) => r.location)).toEqual(["core/check.go:3, 41", "client/check.go:41"]);
  const full = evidenceRows(proofs, true);
  expect(full.map((r) => r.contains)).toEqual(proofs.map((p) => p.contains));
  expect(full.map((r) => r.line)).toEqual([41, 41, 3, 41]);
});

test("a default handoff receipt is shown once and remains individually addressable", () => {
  const receipt: Message = {
    ...messages[0], author_kind: "bot", author_name: "A", run_id: "work", content: "已交给 B 继续。",
  };
  const notice: Message = {
    ...receipt, id: "transfer", author_kind: "system", author_name: "Tomo", content: "B 已接手 A 的工作",
  };
  expect(chatTimeline([receipt, notice]).map((m) => m.id)).toEqual(["transfer"]);
  expect(chatTimeline([receipt, notice], receipt.id).length).toBe(2);
  expect(chatTimeline([receipt, { ...notice, run_id: "unrelated" }]).length).toBe(2);
  expect(chatTimeline([{ ...receipt, content: "已核对源码，已交给 B 继续。" }, notice]).length).toBe(2);
});

test("automatic filing respects open panes, live terminals, review copies, drafts, and failures", () => {
  const temporary = (id: string): Room => ({ ...room(id, "chat"), delegated: true, temporary: true, status: "done" });
  const items: Room[] = [
    temporary("finished"), { ...temporary("old"), status: "error", resolution: "recovered" },
    { ...temporary("active"), active_runs: [run("r","r","a")] },
    { ...temporary("failed"), status: "error" }, { ...temporary("input"), status: "waiting_input" },
    { ...temporary("copy"), copy_base: "base" }, { ...temporary("linked"), linked_room_ids: ["chat"] },
    temporary("terminal"), temporary("pane"), temporary("draft"), room("chat"),
    { ...room("manual", "chat"), status: "done", delegated: true },
  ];
  const visible = sidebarSections(items, { shown: ["terminal", "pane"], drafts: { draft: "not sent", finished: "  " } });
  expect(visible.filed.map((r) => r.id)).toEqual(["finished","old"]);
  expect(visible.primary.map((r) => r.id)).toEqual(["active","failed","input","copy","linked","terminal","pane","draft","chat","manual"]);
  expect(initialConversation(items)).toBe("chat");
  expect(items.length).toBe(12);
});

test("finished automatic conversations remain reachable and can be reopened from the sidebar", async () => {
  const finished: Room = { ...room("临时复核", "root"), temporary: true, status: "done" };
  const app = await openGroup(room("root"),1180,[finished,room("手动另聊","root")]);
  await app.waitFor("已收纳的协作");
  expect(app.shows("临时复核")).toBe(false);
  expect(app.shows("手动另聊")).toBe(true);
  await app.press("已收纳的协作");
  await app.waitFor("临时复核");
  await app.press("临时复核");
  await app.waitFor("发消息给 临时复核…");
  await app.type("发消息给 临时复核…","保留一条草稿");
  await app.press("root");
  await app.waitFor("发消息给 root…");
  expect(app.shows("临时复核")).toBe(true);
  expect(app.shows("已收纳的协作")).toBe(false);
  expect(app.requests().some((r) => r.method==="POST")).toBe(false);
});

test("an unaddressed follow-up targets the last human choice even when the default is different", async () => {
  const group = { ...room("root"), follow_member_id: "b" };
  expect(addressedMembers(group)[0]?.alias).toBe("Alice");
  expect(addressedMembers(group, "a")[0]?.id).toBe("a");
  expect(addressedMembers(group, "b","@Lead 看看")[0]?.id).toBe("lead");
  expect(addressedMembers({...group, follow_member_id:"gone"})[0]?.id).toBe("lead");
  const busy = { ...group,active_runs:[run("solo","solo","a")] };
  expect(addressedMembers(busy)[0]?.id).toBe("a");
  expect(addressedMembers({...busy,active_runs:[...busy.active_runs,run("busy2","busy2","b")]})[0]?.id).toBe("b");
  const app = await openGroup(group,1180,[],messages,true);
  await app.waitFor("发消息给 root…");
  await app.type("发消息给 root…","接着刚才说");
  await app.press("Send");
  const request=app.requests().find((x)=>x.method==="POST"&&x.url.endsWith("/messages"));
  expect(JSON.parse(request?.body || "{}")).toEqual({content:"接着刚才说",target:"b",mode:"steer"});
});


const shot = () => new URL("./assets/mark.png", import.meta.url).href;
const chatFile = () => new URL("./nsh.json", import.meta.url).href;
test("attachment paste previews image + file, keeps ordinary text and survives a failed delivery", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field, {text:"请查看图片"});
  expect(app.value(field)).toBe("请查看图片");
  await app.paste(field,{files:[shot()],text:"clipboard-fallback"});
  const picture = app.shows("移除附件 image.png") ? "image.png" : "mark.png";
  await app.paste(field,{uris:[chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  expect(app.value(field)).toBe("请查看图片");
  await app.waitFor("移除附件 " + picture);
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
  await app.press("放大图片 " + picture);
  await app.waitFor("切换图片缩放");
  await app.press("下一个附件");
  await app.waitFor("关闭预览");
  await app.keyboard.press("left");
  await app.waitFor("切换图片缩放");
  await app.keyboard.press("right");
  await app.waitUntil(() => !app.shows("切换图片缩放"));
  await app.press("关闭预览");
  await app.press("移除附件 nsh.json");
  expect(app.shows("移除附件 nsh.json")).toBe(false);
  await app.press("Send");
  await app.waitFor("未确认送达，输入已保留 · Error: 请重试发送");
  await app.waitFor("移除附件 " + picture);
  expect(app.value(field)).toBe("请查看图片");
  expect(app.requests().filter(r => r.method === "POST" && r.url.endsWith("/messages")).length).toBe(1);
});

test("attachment-only drafts stay with their room and clear only on success", async () => {
  const done: Room = { ...room("临时图片", "root"), temporary: true, status: "done" };
  const app = await openGroup(room("root"),1180,[done],messages,true);
  await app.waitFor("已收纳的协作");
  await app.press("已收纳的协作");
  await app.press("临时图片");
  await app.paste("发消息给 临时图片…",{files:[shot()]});
  const picture = app.shows("移除附件 image.png") ? "image.png" : "mark.png";
  await app.waitFor("移除附件 " + picture);
  await app.press("root");
  await app.waitFor("发消息给 root…");
  expect(app.shows("临时图片")).toBe(true);
  expect(app.shows("移除附件 " + picture)).toBe(false);
  await app.paste("发消息给 root…",{uris:[chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  await app.press("Send");
  await app.waitFor("收到");
  expect(app.shows("移除附件 nsh.json")).toBe(false);
  await app.press("临时图片");
  await app.waitFor("移除附件 " + picture);
  expect(app.shows("移除附件 nsh.json")).toBe(false);
});

test("attachment pasted as a Finder URL is usable without reading arbitrary paths", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field,{uris:[chatFile()],text:"nsh.json"});
  await app.waitFor("移除附件 nsh.json");
  expect(app.value(field)).toBe("");
});

test("attachment side preview stays above the input and posts only to the requested question", async () => {
  const caller = room("root"), shared = room("shared");
  caller.active_runs = [{ ...run("x", "x", "lead"), status: "waiting_children" }];
  shared.active_runs = [
    { ...run("other", "other", "lead"), status: "waiting_input", question: "另一个问题" },
    { ...run("ask1", "x", "b"), alias: "Alice", status: "waiting_input", question: "发哪个文件？" },
  ];
  const app = await openGroup(caller, 1300, [shared]);
  await app.waitFor("Alice · 发哪个文件？");
  await app.press("回复问题");
  await app.waitFor("发送到 shared");
  await app.paste("发送到 shared",{uris:[chatFile()]});
  await app.waitFor("预览附件 nsh.json");
  expect(app.layout("预览附件 nsh.json")!.y < app.layout("发送到 shared")!.y).toBe(true);
  await app.press("预览附件 nsh.json");
  await app.waitFor("关闭预览");
  await app.press("关闭预览");
  await app.press("发送消息到 shared");
  expect(app.requests().filter(r => r.method === "POST").map(r => r.url.split("/api/")[1])).toEqual(["runs/ask1/reply"]);
  expect(app.value("发消息给 root…")).toBe("");
});

test("attachment pasted from outside the UI directory reads only the selected file", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field, {uris:[new URL("../README.md", import.meta.url).href]});
  await app.waitFor("预览附件 README.md");
  await app.press("预览附件 README.md");
  await app.waitFor("关闭预览");
  await app.press("关闭预览");
  await app.press("移除附件 README.md");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
  expect(app.enabled("Send")).toBe(false);
});

test("attachment limit can be corrected without losing any earlier draft", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.type(field, "保留这句话");
  for (let i = 0; i < 9; i++) await app.paste(field, {uris:[chatFile()]});
  await app.waitFor("关闭附件提示");
  expect(app.count("移除附件 nsh.json")).toBe(8);
  expect(app.enabled("Send")).toBe(false);
  await app.press("关闭附件提示");
  expect(app.enabled("Send")).toBe(true);
  expect(app.value(field)).toBe("保留这句话");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

test("a mixed clipboard keeps the extra Finder document and only one copy of the image", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field, {files:[shot()], uris:[shot(),chatFile()], text:"native fallback"});
  await app.waitFor("移除附件 nsh.json");
  expect(app.count("移除附件 mark.png") + app.count("移除附件 image.png")).toBe(1);
  expect(app.value(field)).toBe("");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

test("inbox files persist through dismissal and only answer their own question", async () => {
  const r = room("root");
  r.active_runs = [
    { ...run("ask1", "tree", "a"), room_id:"root", alias:"A", step:3, status:"waiting_input", question:"请发图。" },
    { ...run("ask2", "other", "b"), room_id:"root", alias:"Alice", step:8, status:"waiting_input", question:"有其他材料吗？" },
  ];
  const app = await openGroup(r);
  await app.waitFor("协作中心");
  await app.press("协作中心");
  await app.waitFor("请发图。");
  await app.paste("回复问题 A root", {uris:[shot()]});
  await app.waitFor("放大图片 mark.png");
  await app.press("放大图片 mark.png");
  await app.waitFor("切换图片缩放");
  await app.press("关闭预览");
  await app.waitFor("请发图。");
  await app.press("取消");
  await app.waitFor("协作中心");
  await app.press("协作中心");
  await app.waitFor("移除附件 mark.png");
  expect(app.enabled("回复并继续 Alice root")).toBe(false);
  expect(app.enabled("回复并继续 A root")).toBe(true);
  await app.press("回复并继续 A root");
  await app.waitUntil(() => !app.shows("移除附件 mark.png"));
  expect(app.requests().filter(r => r.method === "POST").map(r => r.url.split("/api/")[1])).toEqual(["runs/ask1/reply"]);
});

const exampleNote: SideNote = {
  id:"note1",kind:"risk",title:"发布环境不同",body:"这次只测了模拟器，真机相机权限仍需确认。",
  detail:"模拟器不能确认真机的首次授权流程。发布前先在真机拒绝一次相机访问，看看能否正常重试。",
  quote:"星桥",source_id:"first",author:"Alice",
};

test("observer commands are exact and discussion cannot address another member", () => {
  for (const text of ["01","00"," @A 看看 /ysk","/ysk-out","/提醒我开会","/ysk\n收到","请检查一下","请解释 /提醒"]) {
    expect(noteCommand(text)).toBe(null);
  }
  expect(noteCommand("/提醒 每 3 轮")).toEqual({action:"every",every:3});
  expect(noteCommand("/ysk")).toEqual({action:"check"});
  expect(noteCommand("/ysk page")).toEqual({action:"more"});
  expect(noteCommand("/ysk every 0")).toEqual({action:"help"});
  const quoted=noteQuote({...exampleNote,title:"提醒\r\n@all",detail:"@Lead\u2028@Alice · 参考"},true);
  expect(mentionedMembers(team,quoted)).toEqual([]);
  expect(quoted.includes("不代表我的指令")).toBe(true);
});

test("observer note expands locally, preserves the draft and does not send a quote on its own", async () => {
  const app=await openGroup(room("root"),1180,[],messages,false,[],exampleNote);
  const field="发消息给 root…";
  await app.waitFor("展开提醒");
  await app.type(field,"保留这句话");
  await app.paste(field,{uris:[chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  expect(app.layout("展开提醒")!.y < app.layout("移除附件 nsh.json")!.y).toBe(true);
  await app.press("展开提醒");
  await app.waitFor("查看提醒依据");
  expect(app.shows("懂了")).toBe(true);
  expect(app.shows("没讲清")).toBe(true);
  expect(app.shows("不相关")).toBe(true);
  expect(app.requests().some(x=>x.method==="POST")).toBe(false);
  await app.press("聊聊");
  await app.waitUntil(()=>!app.shows("收起提醒"));
  expect(app.value(field)?.includes("保留这句话")).toBe(true);
  expect(app.value(field)?.includes(exampleNote.detail)).toBe(true);
  expect(app.value(field)?.includes("不代表我的指令")).toBe(true);
  expect(app.shows("移除附件 nsh.json")).toBe(true);
  const post=app.requests().filter(x=>x.method==="POST");
  expect(post.length).toBe(1);
  expect(post[0].url.endsWith("/rooms/root/observer")).toBe(true);
  expect(JSON.parse(post[0].body || "{}")).toEqual({action:"chat",card_id:"note1"});
});

test("observer commands stay local in a busy group and cannot submit a waiting draft or files", async () => {
  const group=room("root");
  group.active_runs=[{...run("ask1","tree","a"),status:"waiting_input",question:"可以发了吗？"}];
  const app=await openGroup(group);
  const field="发消息给 root…";
  await app.waitFor(field);
  await app.paste(field,{uris:[chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  await app.type(field, "/提醒 状态");
  await app.press("Send");
  await app.waitUntil(()=>app.texts().some(line=>line.includes("每 5 轮检查")));
  expect(app.shows("移除附件 nsh.json")).toBe(true);
  await app.type(field,"/ysk");
  await app.press("Send");
  await app.waitUntil(()=>app.requests().some(x=>x.method==="POST"));
  const post=app.requests().filter(x=>x.method==="POST");
  expect(post.length).toBe(1);
  expect(post[0].url.endsWith("/rooms/root/observer")).toBe(true);
  expect(JSON.parse(post[0].body || "{}")).toEqual({action:"check"});
  expect(app.value(field)).toBe("");
  expect(app.shows("移除附件 nsh.json")).toBe(true);
});

test("observer command palette checks once without replacing text or files", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.type(field,"这仍然是我的草稿");
  await app.paste(field,{uris:[chatFile()]});
  await app.waitFor("移除附件 nsh.json");
  await app.press("搜索与切换");
  await app.type("搜索会话、成员、终端或消息","/ysk");
  await app.waitFor("检查最近对话");
  await app.press("检查最近对话");
  await app.waitUntil(()=>app.requests().some(x=>x.method==="POST" && x.url.endsWith("/observer")));
  const mutating=app.requests().filter(x=>x.method==="POST" && !x.url.endsWith("/search"));
  expect(mutating.length).toBe(1);
  expect(JSON.parse(mutating[0].body || "{}")).toEqual({action:"check"});
  expect(app.value(field)).toBe("这仍然是我的草稿");
  expect(app.shows("移除附件 nsh.json")).toBe(true);
});

test("waiting dots tick with elapsed seconds and stay still with reduced motion", () => {
  const dots = (t: number, active = true) => [0, 1, 2].map(i => pendingDot(i, t, active));
  expect(dots(0)).toEqual([0.85, 0.32, 0.32]);
  expect(dots(1)).toEqual([0.32, 0.85, 0.32]);
  expect(dots(3)).toEqual(dots(0));
  expect(dots(0, false)).toEqual(dots(1, false));
});

function headlessWork(app: Awaited<ReturnType<typeof openGroup>>) {
  try {
    return app.workCounts();
  } catch (error) {
    // Native targets render the same replay but don't expose core work counters.
    if ((error as { code?: string }).code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
  }
}

// The separate macOS compositor probe reuses this scene on a real clock.
function openWaitingGroup(realTime = false, parallel = 1) {
  const group = room("root");
  const alice = { ...team[2], avatar_glyph: "v2:studio:obsidian-visor" };
  const active = parallel === 1 ? [alice] : Array.from({length: parallel}, (_, i) => ({
    ...alice, id: "agent-" + i, alias: "同伴 " + (i + 1),
  }));
  group.members = parallel === 1 ? [...team.slice(0, 2), alice] : active;
  group.active_runs = active.map(actor => {
    const id = "job-" + actor.id;
    return { ...run(id, id, actor.id), room_id: group.id, alias: actor.alias };
  });
  const start = realTime ? new Date().toISOString() : messages[0].created_at;
  const waiting = group.active_runs.map((item): Message => ({
    ...messages[0], id: "in-progress-" + item.id, status: "waiting", content: "",
    author_kind: "bot", author_name: item.alias, avatar_glyph: alice.avatar_glyph, avatar_color: alice.avatar_color,
    stage: "思考中…", member_id: item.member_id, run_id: item.id, created_at: start,
  }));
  // Match the daemon's keepalive. A silent stream is intentionally reconnected after 45 seconds.
  const keepAlive = Array.from({length: 16}, () => ({delay: 20000, body: ": ping\n\n"}));
  return openGroup(group, 1180, [], [messages[0], ...waiting], false, [], undefined, keepAlive, realTime);
}

test("waiting for a reply updates the elapsed time without continuous layout", async () => {
  const app = await openWaitingGroup();
  const clock = app.clock;
  if (!clock) throw new Error("The waiting replay needs a manual clock");
  await app.waitFor("思考中…");
  await clock.runFor(1800);
  const before = headlessWork(app);
  await clock.runFor(7000);
  expect(app.shows("思考中… · 8s")).toBe(true);
  if (before) {
    const after = app.workCounts();
    expect(after.commits - before.commits).toBeLessThan(20);
    expect(after.mountItems - before.mountItems).toBeLessThan(60);
    expect(after.layouts - before.layouts).toBeLessThan(15);
  }
}, 15000);

test("long chat streams in place and stops rendering after completion", async () => {
  const history = Array.from({ length: 800 }, (_, i): Message => ({
    ...messages[0], id: "m" + i, author_kind: i % 2 ? "bot" : "user",
    author_name: i % 2 ? "Alice" : "You", member_id: i % 2 ? "a" : undefined,
    run_id: "r" + Math.floor(i / 2), content: "一段已经结束的讨论" + i + "。".repeat(60),
  }));
  const first: Message = { ...history[799], id: "reply", run_id: "fresh", status: "waiting", content: "" };
  history.push(first);
  const stream = Array.from({ length: 40 }, (_, i) => ({
    delay: i === 0 ? 1250 : 50,
    body: "data: " + JSON.stringify({
      type: "message_upsert", room_id: "root",
      message: { ...first, content: "流".repeat(i + 1), status: i < 39 ? "streaming" : "done" },
    }) + "\n\n",
  }));
  const app = await openGroup(room("root"), 1180, [], history, false, [], undefined, stream);
  const clock = app.clock;
  if (!clock) throw new Error("The streaming replay needs a manual clock");
  await clock.runFor(900);
  const before = headlessWork(app);
  await clock.runFor(3000);
  const final = "流".repeat(40);
  if (before) {
    const after = app.workCounts();
    expect(after.mountItems - before.mountItems).toBeLessThan(500);
    expect(after.layouts - before.layouts).toBeLessThan(300);
    await clock.runFor(1500);
    expect(app.workCounts()).toEqual(after);
  } else {
    await app.waitFor(final, { timeout: 6000 });
  }
  expect(app.shows(final)).toBe(true);
}, 15000);

test("a clipboard image with a matching file URL fills the last slot without a spurious warning", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field, { uris: Array(7).fill(chatFile()) });
  await app.waitUntil(() => app.count("移除附件 nsh.json") === 7);
  await app.paste(field, { files: [shot()], uris: [shot()] });
  await app.waitFor("正在读取文件…", { state: "gone" });
  expect(app.shows("关闭附件提示")).toBe(false);
  expect(app.count("移除附件 mark.png") + app.count("移除附件 image.png")).toBe(1);
  expect(app.enabled("Send")).toBe(true);
});

test("a clipboard representation can only match one selected file", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.paste(field, { files: [shot()], uris: [shot(), shot()] });
  await app.waitFor("正在读取文件…", { state: "gone" });
  expect(app.count("移除附件 mark.png") + app.count("移除附件 image.png")).toBe(2);
});

test("agent directory filters, opens direct chats and only removes a confirmed profile", async () => {
  const app = await openGroup();
  await app.waitFor("任务记录");
  await app.press("全局设置");
  await app.press("智能体");
  await app.type("搜索名称、模型或专长…", "nobody");
  expect(app.shows("没找到匹配的智能体")).toBe(true);
  await app.press("清除搜索");
  await app.press("与 Alice 单聊");
  await app.waitFor("请重试建群");
  const post = app.requests().find((r) => r.method === "POST" && r.url.endsWith("/rooms"));
  expect(JSON.parse(post?.body || "{}")).toEqual({ title: "Alice", agent_ids: ["b"] });
  const removals = () => app.requests().filter((r) => r.method === "DELETE");
  await app.press("Alice 的更多操作");
  await app.press("删除");
  expect(app.dialogs()[0]).toMatchObject({ title: "删除智能体「Alice」？" });
  expect(removals().length).toBe(0);
  expect(app.shows("团队成员 · 3")).toBe(true);
  app.onDialog(() => "删除");
  await app.press("Alice 的更多操作");
  await app.press("删除");
  await app.waitFor("团队成员 · 2");
  expect(removals().length).toBe(1);
  expect(removals()[0].url.endsWith("/agents/b")).toBe(true);
  await app.press("关闭设置");
  expect(app.shows("星桥")).toBe(true);
});

test("failed provider saves keep the form without publishing a phantom provider", async () => {
  const app = await openGroup();
  await app.waitFor("任务记录");
  await app.press("全局设置");
  await app.press("模型服务");
  await app.press("添加模型来源");
  await app.type("例如 DeepSeek 或 OpenRouter", "模拟来源");
  await app.type("API Key", "dummy-value");
  await app.press("自动探测");
  await app.waitFor("找到 14 个模型");
  await app.press("保存来源");
  await app.waitFor("设置未保存。请检查本机存储或服务连接后重试。");
  expect(app.value("例如 DeepSeek 或 OpenRouter")).toBe("模拟来源");
  const writes = app.requests().filter(r => r.method === "PUT" && r.url.endsWith("/config"));
  expect(writes.length).toBe(1);
  expect(JSON.parse(writes[0].body || "{}").openai_endpoints[0].models.length).toBe(14);
  await app.press("取消");
  expect(app.shows("删除 模拟来源")).toBe(false);
  await app.press("添加模型来源");
  expect(app.value("API Key")).toBe("");
});

test("changing one chat member's runtime keeps their nickname, portrait and routing", async () => {
  const root = room("root");
  root.members = team.map((m) => ({...m, avatar_glyph: "v2:studio:mint-pod"}));
  const app = await openGroup(root);
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.press("编辑 Alice");
  await app.waitFor("仅用于当前会话");
  await app.press("刷新");
  await app.waitFor("Antigravity (agy)");
  await app.press("Antigravity (agy)");
  await app.press("id:save-profile");
  const updates = app.requests().filter(r => r.method === "PATCH");
  expect(updates.length).toBe(1);
  expect(updates[0].url.endsWith("/rooms/root/members/b")).toBe(true);
  const patch = JSON.parse(updates[0].body || "{}");
  expect(patch).toMatchObject({ alias: "Alice", engine: "agy", model: "gemini-4-neon", avatar_glyph: "v2:studio:mint-pod" });
  expect(patch.is_steward).toBe(undefined);
});

test("only duplicate source notices are compacted, and a direct reference reopens them", () => {
  const r = room("复核", "root");
  const notice: Message = { ...messages[0], author_name: "Tomo", author_kind: "system", content: "来自「源会话」 · 复核" };
  const relay: Message = { ...messages[0], id: "msg2", author_kind: "relay", source_room_id: "root", caller_alias: "Alice" };
  expect(chatTimeline([notice, relay], "", r)).toEqual([relay]);
  expect(chatTimeline([notice, relay], notice.id, r)).toEqual([notice, relay]);
  expect(chatTimeline([notice, {...relay,source_room_id:"other"}], "", r).length).toBe(2);
  expect(chatTimeline([notice], "", r)).toEqual([notice]);
});

test("a new question reopens folded work without changing the draft", async () => {
  const task: Message = {
    ...messages[0], id: "task", run_id: "j", source_run_id: "parent", author_kind:"subthread",
    subthread_id: "review", subthread_title:"数据复核", subthread_status: "working", content: "正在核对",
  };
  const question = {...task, subthread_status:"waiting_input", content: "用哪个版本？"};
  const app = await openGroup(room("root"),1180,[],[task],false,[],undefined,[{
    delay: 3000, body: "data: " + JSON.stringify({type: "message_upsert",room_id:"root",message:question}) + "\n\n"
  }]);
  const clock=app.clock;
  if (!clock) throw new Error("A manual clock is required for the question replay");
  await clock.runFor(500);
  await app.waitFor("收起任务");
  await app.press("收起任务");
  expect(app.shows("数据复核")).toBe(false);
  await app.type("发消息给 root…", "先查历史记录");
  await clock.runFor(3600);
  await app.waitFor("用哪个版本？");
  expect(app.shows("数据复核")).toBe(true);
  expect(app.value("发消息给 root…")).toBe("先查历史记录");
});

test("multi-recipient receipts use the names at send time in chat and panes", async () => {
  const announcement: Message = {
    ...messages[0], delivery: "partial",
    delivery_targets: [{run_id:"a",alias:"原来的成员"},{run_id:"b",alias:"同伴 B"},{run_id:"c",alias:"同伴 C"}],
    deliveries: {a:"steered",b:"restarted",c:"cancelled"},
  };
  const app = await openGroup(room("root"),1180,[room("旁聊","root")],[announcement]);
  const details = "送达详情 · 部分送达 · 2/3";
  await app.waitFor(details);
  await app.press(details);
  expect(app.shows("原来的成员")).toBe(true);
  expect(app.shows("已实时送达")).toBe(true);
  expect(app.shows("已中断并接续")).toBe(true);
  expect(app.shows("停止前未送达")).toBe(true);
  await app.press(details);
  expect(app.shows("停止前未送达")).toBe(false);
  await app.press("并排查看");
  await app.waitFor(details);
  await app.press(details);
  expect(app.shows("停止前未送达")).toBe(true);
  expect(deliveryLabel({...messages[0],deliveries:{a:"delivered",b:"delivered"}})).toBe("已送达 · 2/2");
});

test("workspace keeps typed paths during room updates and distinguishes filtering, browsing and errors", async () => {
  const root = room("root");
  const change = { type: "room_updated", room: { ...root, title: "会话新标题", work_dir: "/tmp/other" } };
  const app = await openGroup(root, 1180, [], messages, false, [], undefined, [
    { delay: 2400, body: "data: " + JSON.stringify(change) + "\n\n" },
  ]);
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(600);
  await app.press("工作目录");
  await app.waitFor("archived");
  await app.type("id:workspace-path", "/tmp/my-project");
  await app.clock.runFor(3000);
  await app.waitFor("会话新标题");
  expect(app.value("id:workspace-path")).toBe("/tmp/my-project");
  expect(app.requests().filter(r => r.url.includes("/fs/dirs")).length).toBe(1);
  await app.type("id:workspace-filter", "not-here");
  await app.waitFor("没有匹配的文件夹");
  await app.press("清除搜索");
  await app.press("archived");
  await app.waitFor("无法打开此目录，请检查路径和读取权限。");
  await app.press("上一级");
  await app.waitFor("archived");
  await app.type("id:workspace-filter", "co");
  await app.press("core");
  await app.waitFor("internal");
  expect(app.value("id:workspace-filter")).toBe("");
  expect(app.value("id:workspace-path")).toBe("/tmp/tomo/core");
  await app.press("保存");
  await app.waitFor("保存失败，请检查服务连接、会话忙闲状态和授权目录。");
  expect(app.value("id:workspace-path")).toBe("/tmp/tomo/core");
  const update = app.requests().find(r => r.method === "PATCH");
  expect(JSON.parse(update?.body || "{}")).toEqual({ work_dir: "/tmp/tomo/core" });
  if (headlessWork(app)) await app.press("取消");
  else await app.keyboard.press("escape");
  await app.clock.runFor(550);
  expect(app.shows("选择工作目录")).toBe(false);
}, 14000);

test("task history renders a window of rows and ignores another room's updates", async () => {
  const root = room("root");
  const other = room("else");
  const records = Array.from({length: 800}, (_, i): RunRecord => ({
    ...run("t" + i, "t" + i, "a"), alias: "A", room_id: "root", title: "复核第" + i + "轮",
    status:"done", result:"本轮结论" + i, goal:"", depth:0, budget:4,
    created_at:"2026-12-15T01:05:00Z", updated_at:"2026-12-15T01:05:35Z",
  }));
  const update = { ...other, active_runs: [{...run("unrelated", "away", "a"),room_id:other.id}], status:"working" };
  const app = await openGroup(root, 1512, [other], messages, false, records, undefined, [{
    delay: 4500, body:"data: " + JSON.stringify({type:"room_updated",room:update})+"\n\n",
  }]);
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(800);
  await app.press("任务记录");
  await app.waitFor("本轮结论0");
  expect(app.texts().filter(s => s.startsWith("复核第")).length).toBeLessThan(100);
  await app.press("任务记录 复核第1轮");
  await app.waitFor("本轮结论1");
  await app.press("任务记录 复核第2轮");
  await app.waitFor("本轮结论2");
  await app.clock.runFor(5100);
  const log = app.requests().filter(r => r.url.includes("/api/runs?")).map(r => r.url.split("?")[1]);
  expect(log).toEqual(["room_id=root&view=history", "root_id=t0", "root_id=t1", "root_id=t2"]);
  expect(app.shows("本轮结论0")).toBe(false);
  expect(app.shows("本轮结论1")).toBe(false);
  expect(app.shows("本轮结论2")).toBe(true);
}, 16000);

test("eight waiting teammates pause visual clocks in background and catch up without replay", async () => {
  const app = await openWaitingGroup(false, 8);
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(1800);
  await app.waitFor("思考中… · 1s");
  if (!headlessWork(app)) {
    // NSH native tests cannot set the host lifecycle. Check visible progress there.
    await app.clock.runFor(3000);
    expect(app.texts().filter(t => t === "思考中… · 4s").length).toBeGreaterThan(1);
    return;
  }
  await app.setLifecycle("inactive");
  await app.clock.runFor(2500);
  expect(app.texts().filter(t => t === "思考中… · 3s" || t === "思考中… · 4s").length).toBeGreaterThan(1);
  await app.setLifecycle("background");
  await app.clock.runFor(500);
  const resting = app.workCounts();
  const requests = app.requests().length;
  await app.clock.runFor(60000);
  expect(app.requests().length).toBe(requests);
  expect(app.workCounts()).toEqual(resting);
  await app.setLifecycle("active");
  await app.clock.runFor(100);
  expect(app.texts().filter(t => t === "思考中… · 64s").length).toBeGreaterThan(1);
  expect(app.workCounts().commits - resting.commits).toBeLessThan(16);
}, 14000);

// The compositor probe uses this same workload with native time. A 7 ms
// stagger gives each of the eight members 56 ms between consecutive updates.
function openReplyGroup(steps: number, staggered: boolean, realTime = false) {
  const root = room("root");
  root.members = Array.from({ length: 8 }, (_, i) => member("peer" + i, "同伴 " + (i + 1)));
  const replies = root.members.map((peer, i): Message => ({
    ...messages[0], id: "reply" + i, author_kind: "bot", member_id: peer.id,
    run_id: "job" + i, author_name: peer.alias, content: "", status: "waiting",
  }));
  const frame = (i: number, step: number) =>
    "data: " + JSON.stringify({
      type: "message_upsert", room_id: root.id,
      message: {
        ...replies[i], status: step === steps - 1 ? "done" : "streaming",
        content: "答复" + i + "第" + (step + 1) + "段",
      },
    }) + "\n\n";
  const frames = Array.from({ length: staggered ? steps * replies.length : steps }, (_, step) => ({
    delay: !step ? 1250 : staggered ? 7 : 50,
    body: staggered ? frame(step % replies.length, Math.floor(step / replies.length))
      : replies.map((_, i) => frame(i, step)).join(""),
  }));
  return openGroup(root, 1180, [], [messages[0], ...replies], false, [], undefined, frames, realTime);
}

function checkReplies(app: Awaited<ReturnType<typeof openReplyGroup>>, steps: number) {
  const final = app.texts().filter(s => s.startsWith("答复"));
  expect(final).toEqual(Array.from({ length: 8 }, (_, i) => "答复" + i + "第" + steps + "段"));
}

test("eight concurrent replies keep their final text while the window is hidden", async () => {
  const app = await openReplyGroup(40, false);
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(850);
  const counts = headlessWork(app);
  if (counts) await app.setLifecycle("background");
  await app.clock.runFor(300);
  const initial = headlessWork(app);
  await app.clock.runFor(2600);
  if (initial) {
    const hidden = app.workCounts();
    await app.setLifecycle("active");
    await app.clock.runFor(200);
    // Finishing can change activity badges. The 320 body updates should
    // not keep measuring or rendering hidden text.
    expect(hidden.commits - initial.commits).toBeLessThan(12);
    expect(hidden.layouts - initial.layouts).toBeLessThan(100);
    expect(hidden.textMeasures - initial.textMeasures).toBeLessThan(10);
  }
  await app.waitFor("答复7第40段");
  checkReplies(app, 40);
}, 15000);

test("eight staggered streams share redraws, settle immediately and leave no timer", async () => {
  const app = await openReplyGroup(36, true);
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(1150);
  const before = headlessWork(app);
  await app.clock.runFor(2350);
  if (before) {
    const final = app.workCounts();
    // 288 separate SSE chunks. Leave headroom for status and initial layout.
    expect(final.commits - before.commits).toBeLessThan(90);
    await app.clock.runFor(1500);
    expect(app.workCounts()).toEqual(final);
  } else await app.waitFor("答复7第36段");
  checkReplies(app, 36);
}, 16000);

test("mention keyboard completes a teammate before sending and keeps email addresses literal", async () => {
  const app = await openGroup(room("root"), 1180, [], messages, true);
  const field = "发消息给 root…";
  const posts = () => app.requests().filter(r => r.method === "POST");
  await app.waitFor(field);
  await app.type(field, "请 @A");
  await app.waitFor("@Alice");
  await app.keyboard.press("down");
  await app.keyboard.press("enter");
  expect(app.value(field)).toBe("请 @Alice ");
  expect(posts().length).toBe(0);
  expect(app.shows("@Alice")).toBe(false);
  await app.type(field, "查 help@example.org");
  expect(app.shows("label:@Lead")).toBe(false);
  await app.keyboard.press("enter");
  await app.waitUntil(() => posts().length === 1);
  expect(JSON.parse(posts()[0].body || "{}").content).toBe("请 @Alice 查 help@example.org");
});

test("mention shortcuts yield to composition and escape leaves the draft intact", async () => {
  const app = await openGroup();
  const field = "发消息给 root…";
  await app.waitFor(field);
  await app.type(field, "@");
  await app.waitFor("@所有人");
  await app.compose(field, "zhong");
  expect(app.shows("@所有人")).toBe(false);
  await app.compose(field, "");
  await app.waitFor("@所有人");
  await app.keyboard.press("escape");
  expect(app.value(field)).toBe("@");
  expect(app.shows("@所有人")).toBe(false);
  expect(app.shows("未找到这位成员，请检查 @ 名称或选择收件人。")).toBe(false);
  await app.type(field, "Le");
  await app.waitFor("@Lead");
  await app.keyboard.press("tab");
  expect(app.value(field)).toBe("@Lead ");
  await app.type(field, "@");
  await app.waitFor("@Alice");
  expect(app.shows("label:@Lead")).toBe(false);
  expect(app.shows("label:@所有人")).toBe(false);
  await app.press("@Alice");
  expect(app.value(field)).toBe("@Lead @Alice ");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

test("mention keyboard follows focus between panes and leaves other drafts alone", async () => {
  const app = await openGroup(room("root"), 1180, [room("review", "root")]);
  await app.waitFor("并排查看");
  await app.press("并排查看");
  const a = "发送到 root";
  const b = "发送到 review";
  await app.waitFor(a);
  await app.type(a, "说明 @A");
  await app.waitFor("label:@Alice");
  await app.keyboard.press("down");
  await app.type(b, "请 @Le");
  await app.waitFor("label:@Lead");
  expect(app.shows("label:@Alice")).toBe(false);
  await app.keyboard.press("enter");
  expect(app.value(a)).toBe("说明 @A");
  expect(app.value(b)).toBe("请 @Lead ");
  await app.type(a, "li");
  await app.waitFor("label:@Alice");
  await app.keyboard.press("tab");
  expect(app.value(a)).toBe("说明 @Alice ");
  expect(app.value(b)).toBe("请 @Lead ");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

async function openSwitchingChat(history = messages) {
  const app = await openGroup(room("root"), 1180, [room("slow"), room("fast"), room("empty")],
    history, false, [], undefined, [], false, {
      slow: { delay: 600, messages: [{ ...messages[0], room_id: "slow", id: "s", content: "延迟返回" }] },
      fast: { delay: 90, messages: [{ ...messages[0], room_id: "fast", id: "f", content: "目标消息" }] },
      empty: { delay: 90, messages: [] },
    });
  if (!app.clock) throw new Error("This replay needs a manual clock");
  await app.clock.runFor(800);
  return { app, clock: app.clock };
}

test("sidebar switch keeps the transcript until ready and caches confirmed empty histories", async () => {
  const { app, clock } = await openSwitchingChat();
  const empty = "从一句话开始协作";
  await app.type("发消息给 root…", "不要发走");
  await app.press("label:slow");
  await clock.runFor(80);
  expect(app.shows(empty)).toBe(false);
  expect(app.shows("星桥")).toBe(true);
  await clock.runFor(250);
  expect(app.shows("正在加载消息…")).toBe(true);
  expect(app.shows(empty)).toBe(false);
  await app.waitFor("延迟返回");
  expect(app.requests().filter(r => r.url.endsWith("events?room=slow")).length).toBe(1);
  await app.press("label:empty");
  await app.waitFor(empty);
  await app.press("label:slow");
  expect(app.shows("延迟返回")).toBe(true);
  await app.press("label:empty");
  expect(app.shows(empty)).toBe(true);
  await app.press("label:root");
  expect(app.value("发消息给 root…")).toBe("不要发走");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
}, 16000);

test("sidebar switch ignores a late response after another conversation wins", async () => {
  const { app, clock } = await openSwitchingChat();
  await app.press("label:slow");
  await clock.runFor(50);
  await app.press("label:fast");
  await app.waitFor("目标消息");
  await clock.runFor(850);
  expect(app.shows("目标消息")).toBe(true);
  expect(app.shows("延迟返回")).toBe(false);
  expect(app.requests().filter(r => r.url.endsWith("events?room=fast")).length).toBe(1);
}, 13000);

test("sidebar switch and jump to latest keep the composer and last message stable", async () => {
  const history = Array.from({ length: 80 }, (_, i) => ({ ...messages[0], id: "row" + i, content: "消息行" + i }));
  const { app, clock } = await openSwitchingChat(history);
  const height = () => app.layout("id:chat-composer-overlay")!.height;
  const last = () => app.layout("text:消息行79")!.y;
  const inset = height();
  const bottom = last();
  const jump = "回到底部";
  await app.press("label:fast");
  await app.waitFor("目标消息");
  await app.press("label:root");
  for (const ms of [16, 64, 160]) {
    await clock.runFor(ms);
    expect(app.shows(jump)).toBe(false);
    expect(last()).toBe(bottom);
  }
  await app.scroll("id:chat-transcript", -1400);
  await clock.runFor(400);
  expect(app.shows(jump)).toBe(true);
  expect(height()).toBe(inset);
  await app.press(jump);
  await clock.runFor(500);
  expect(app.shows(jump)).toBe(false);
  expect(height()).toBe(inset);
  expect(last()).toBe(bottom);
}, 16000);

test("sidebar switch restores the reading anchor without jumping to the bottom", async () => {
  const history = Array.from({ length: 80 }, (_, i) => ({ ...messages[0], id: "line" + i, content: "历史行" + i }));
  const { app, clock } = await openSwitchingChat(history);
  await app.scroll("id:chat-transcript", -1400);
  await clock.runFor(500);
  const anchor = app.texts().find(text => {
    if (!text.startsWith("历史行")) return false;
    const y = app.layout("text:" + text)?.y ?? -1;
    return y > 160 && y < 400;
  });
  if (!anchor) throw new Error("No visible anchor");
  const y = () => app.layout("text:" + anchor)?.y ?? -999;
  const before = y();
  await app.press("label:fast");
  await app.waitFor("目标消息");
  await app.press("label:root");
  await clock.runFor(200);
  expect(Math.abs(y() - before)).toBeLessThan(90);
  const restored = y();
  await clock.runFor(700);
  expect(y()).toBe(restored);
}, 16000);

test("Home composer stays at the bottom when scrolling, mentioning and previewing a file", async () => {
  const group = room("root");
  group.active_runs = team.map(m => ({ ...run(m.id, m.id, m.id), room_id: group.id }));
  const app = await openGroup(group, 900, Array.from({length: 8}, (_, i) => room("work-" + i)));
  await app.waitFor("发消息给 root…");
  await app.press("首页");
  await app.waitFor("首页输入框");
  const bottom = () => {
    const dock = app.layout("id:home-composer")!;
    return dock.y + dock.height;
  };
  const send = app.layout("Send")!;
  expect(bottom() > 758 && bottom() <= 780).toBe(true);
  expect(send.y + send.height > 734).toBe(true);
  const y = bottom();
  await app.scroll("id:home-content", 480);
  expect(bottom()).toBe(y);
  await app.type("首页输入框", "@");
  await app.waitFor("label:@Alice");
  expect(app.layout("label:@Alice")!.y < app.layout("首页输入框")!.y).toBe(true);
  expect(bottom()).toBe(y);
  await app.paste("首页输入框", {uris: [chatFile()]});
  await app.waitFor("预览附件 nsh.json");
  expect(app.layout("预览附件 nsh.json")!.y < app.layout("首页输入框")!.y).toBe(true);
  expect(bottom()).toBe(y);
  expect(app.layout("Send")!.y).toBe(send.y);
});

test("Home keeps a separate draft and creates a conversation with only the explicitly addressed teammate", async () => {
  const app = await openGroup();
  await app.waitFor("发消息给 root…");
  await app.type("发消息给 root…", "当前讨论的草稿");
  await app.press("首页");
  await app.waitFor("首页输入框");
  await app.type("首页输入框", "@Alice 只核对交互");
  await app.press("继续 root");
  await app.waitFor("发消息给 root…");
  expect(app.value("发消息给 root…")).toBe("当前讨论的草稿");
  await app.press("首页");
  expect(app.value("首页输入框")).toBe("@Alice 只核对交互");
  await app.press("Send");
  await app.waitUntil(()=>app.texts().some(t=>t.includes("请重试建群")));
  const attempts = app.requests().filter(r=>r.method==="POST" && r.url.endsWith("/api/rooms"));
  expect(attempts.length).toBe(1);
  expect(JSON.parse(attempts[0].body || "{}").agent_ids).toEqual(["b"]);
  expect(app.value("首页输入框")).toBe("@Alice 只核对交互");
  expect(app.requests().some(r=>r.method==="POST" && r.url.endsWith("/messages"))).toBe(false);
});

test("Home prioritizes decisions and opens the corresponding chat without other requests",async()=>{
  const busy=room("root");
  busy.active_runs=[{...run("q","q","a"),room_id:"root",question:"要保留这处变更吗？",status:"waiting_input"}];
  const app=await openGroup(busy,890,[room("recent")]);
  await app.waitFor("发消息给 root…");
  await app.press("首页");
  await app.waitFor("要保留这处变更吗？");
  expect(app.shows("继续工作")).toBe(true);
  expect(app.layout("text:要保留这处变更吗？")!.y < app.layout("text:继续工作")!.y).toBe(true);
  await app.press("label:a · q");
  await app.waitFor("发消息给 root…");
  expect(app.requests().some(r=>r.method==="POST")).toBe(false);
});

test("Home preselects the displayed recipient and supports deliberate multi-agent selection",async()=>{
  const app=await openGroup();
  await app.waitFor("发消息给 root…");
  await app.press("首页");
  await app.press("选择成员");
  await app.waitFor("已选 1 位");
  await app.press("label:A");
  await app.waitFor("已选 2 位");
  await app.press("完成");
  await app.waitFor("首页输入框");
  await app.type("首页输入框","给出两个独立判断");
  await app.press("Send");
  await app.waitUntil(()=>app.texts().some(t=>t.includes("请重试建群")));
  const create=app.requests().find(r=>r.method==="POST"&&r.url.endsWith("/api/rooms"));
  expect(JSON.parse(create?.body||"{}").agent_ids).toEqual(["lead","a"]);
});

test("Narrow navigation retains independent chat and home drafts with the send button in view", async () => {
  const app = await openGroup(room("root"), 520, [room("peer")]);
  const field = "发消息给 root…";
  await app.waitFor(field);
  const send = app.layout("Send")!;
  expect(send.x + send.width <= 520).toBe(true);
  await app.type(field, "保留聊天草稿");
  await app.press("会话列表");
  await app.press("首页");
  await app.waitFor("首页输入框");
  await app.type("首页输入框", "保留首页草稿");
  await app.press("会话列表");
  await app.press("label:root");
  await app.waitFor(field);
  expect(app.value(field)).toBe("保留聊天草稿");
  await app.press("任务记录");
  await app.waitFor("收起侧栏");
  expect(app.shows("并排查看此轮")).toBe(false);
  await app.press("收起侧栏");
  await app.waitFor(field);
  expect(app.value(field)).toBe("保留聊天草稿");
  await app.press("会话列表");
  await app.press("首页");
  expect(app.value("首页输入框")).toBe("保留首页草稿");
  expect(app.requests().some(r => r.method === "POST")).toBe(false);
});

test("A first delegated message replaces the empty transcript without switching chats", async () => {
  const next = { ...messages[0], id: "first", room_id: "root", content: "开始交叉复核", author_kind: "user" };
  const app = await openGroup(room("root"), 1180, [], [], false, [], undefined, [
    { body: 'data: ' + JSON.stringify({type: "message_upsert", room_id: "root", message: next}) + "\n\n", delay: 1000 },
  ]);
  if (!app.clock) throw new Error("Expected manual clock");
  await app.clock.runFor(200);
  await app.waitFor("从一句话开始协作");
  await app.clock.runFor(1300);
  await app.waitFor("开始交叉复核");
  expect(app.shows("从一句话开始协作")).toBe(false);
});

test("a failed setup is not counted as a returned opinion and its raw provider error stays out of the card", async () => {
  const a = room("a", "root"), b = room("b", "root");
  const one: Message = {
    ...messages[0], id: "a-card", run_id: "a-run", source_run_id: "lead-run", author_kind: "subthread",
    author_name: "A", subthread_id: a.id, subthread_title: "第一份检查", subthread_status: "done",
    task_recoveries: 1, content: "已核对成功",
  };
  const two: Message = {
    ...one, id: "b-card", run_id: "b-run", subthread_id: b.id, subthread_title: "第二份检查", author_name: "B",
    subthread_status: "error", task_issue: "catalog", content: "untrusted-provider-body",
  };
  const app = await openGroup(room("root"), 1180, [a, b], [...messages, one, two]);
  await app.waitFor("第二份检查");
  expect(app.shows("收到结果 1/2")).toBe(true);
  expect(app.shows("已恢复")).toBe(true);
  expect(app.shows("列表不可用")).toBe(true);
  expect(app.shows("untrusted-provider-body")).toBe(false);
  expect(stageLabel("稍后重连 · transport")).toBe("连接中断 · 等待重连");
  expect(verdictLabel(undefined, "error", 1, false, "model")).toBe("模型不可用");
  expect(failureText("ACP 切换模型 (demo) 失败: ACP error -32602: Unknown model ID: demo")).toBe("服务未识别所选模型，请检查成员的模型设置。");
  expect(failureText("API 401", "auth").includes("Codex")).toBe(false);
});

test("tool trail survives thinking and shows only reported totals after completion", async () => {
  const bot: Message = { ...messages[0], id: "tool-trail", author_name: "Lead", author_kind: "bot",
    status: "streaming", content: "", stage: "思考中…", thinking: "hidden thoughts" };
  const update = (patch: Partial<Message>) =>
    "data: " + JSON.stringify({type: "message_upsert", room_id: "root", message: {...bot, ...patch}}) + "\n\n";
  const stream = [
    {delay: 800, body: update({stage: "正在执行 git diff…"}) + update({stage: "正在执行 git diff…"})},
    {delay: 500, body: update({stage: "正在执行 go test…"}) + update({thinking:"still hidden"})},
    {delay: 2800, body: update({status:"done", stage:undefined, content:"评审结束", usage:{tool_calls:145}})},
  ];
  const app = await openGroup(room("root"), 1180, [], [...messages, bot], false, [], undefined, stream);
  await app.clock!.runFor(2000);
  await app.waitFor("go test");
  expect(app.count("git diff")).toBe(1);
  expect(app.shows("go test")).toBe(true);
  expect(app.shows("still hidden")).toBe(false);
  await app.clock!.runFor(3000);
  await app.waitFor("工具调用 145 次");
  expect(app.shows("go test")).toBe(false);
  await app.press("查看执行记录");
  await app.waitFor("go test");
  expect(app.shows("git diff")).toBe(true);
}, 15000);

test("tool trail historical totals do not invent steps and long thoughts open as a preview", async () => {
  const thinking = "开头" + "甲".repeat(700) + "结尾";
  const bot: Message = { ...messages[0], id: "old-reply", author_name: "Lead", author_kind: "bot",
    status: "done", content: "已回复", thinking, usage: {tool_calls: 145} };
  const app = await openGroup(room("root"), 1180, [], [...messages, bot]);
  await app.waitFor("工具调用 145 次");
  expect(app.shows("查看执行记录")).toBe(false);
  await app.press("查看调用统计");
  await app.waitFor("旧消息只保存了统计，无法还原逐条操作。");
  await app.press("查看调用统计");
  await app.press("思考过程");
  await app.waitFor("查看完整思考");
  expect(app.texts().includes(thinking)).toBe(false);
  await app.press("查看完整思考");
  await app.waitFor("只看最近片段");
  expect(app.texts().includes(thinking)).toBe(true);
});

test("persistent execution details reopen from history after an idle retry", async () => {
  const started = messages[0].created_at;
  const bot: Message = { ...messages[0], id:"persisted", author_kind:"bot", author_name:"Lead",
    content:"评审结果", usage:{tool_calls:9}, trace:{
      requests:[
        {started, engine:"openai",model:"review",gateway:"gateway.test",round:1,attempt:1,phase:"sent",sent_ms:12,elapsed_ms:300001,issue:"idle_timeout"},
        {started, engine:"openai",model:"review",gateway:"gateway.test",round:1,attempt:2,phase:"output",status:200,first_ms:481,elapsed_ms:698},
      ],
      tools:Array.from({length:9},(_,i)=>({id:String(i),name:"tomo_files",started,target:"file"+i+".go",state:"completed",elapsed_ms:17,result_bytes:245})),
    }};
  const app = await openGroup(room("root"),1180,[],[...messages,bot]);
  await app.waitFor("工具调用 9 次");
  await app.press("查看执行记录");
  await app.waitFor("请求诊断");
  const text=()=>app.texts().join("\n");
  expect(text().includes("gateway.test")).toBe(true);
  expect(text().includes("连续 5 分钟无新输出")).toBe(true);
  expect(text().includes("HTTP 200")).toBe(true);
  // Eight consecutive successful reads fold into one expandable row.
  expect(text().includes("8 次")).toBe(true);
  expect(text().includes("file8.go")).toBe(false);
  await app.press("展开连续读取 8 次");
  expect(text().includes("file8.go")).toBe(true);
  await app.press("更早");
  expect(text().includes("file0.go")).toBe(true);
  await app.press("查看执行记录");
  expect(app.shows("请求诊断")).toBe(false);
});

test("execution details render plan progress, interleaved thought steps, diff stats and expandable details", async () => {
  const started = messages[0].created_at;
  const thinking = "先检查网关超时逻辑然后补齐单元测试";
  const bot: Message = {
    ...messages[0],
    id: "rich-trace",
    author_kind: "bot",
    author_name: "Lead",
    content: "已完成修复",
    thinking,
    elapsed_ms: 14_200,
    usage: { tool_calls: 2 },
    trace: {
      requests: [{ started, engine: "pi", model: "deepseek", round: 1, attempt: 1, phase: "output", status: 200, elapsed_ms: 14_200 }],
      plan: [
        { label: "补齐桥接超时", status: "completed" },
        { label: "运行回归测试", status: "in_progress" },
      ],
      thoughts: [
        { start: 0, end: 9, after_tool: 0, started },
        { start: 9, end: 17, after_tool: 1, started },
      ],
      tools: [
        { id: "e1", name: "edit", target: "bridge.go", added: 12, removed: 3, has_detail: true, started, state: "completed", elapsed_ms: 18 },
        { id: "c1", name: "bash", target: "go test", has_detail: true, started, state: "completed", elapsed_ms: 920 },
      ],
    },
  };
  const app = await openGroup(room("root"), 1180, [], [...messages, bot]);
  await app.waitFor("计划 1/2");
  expect(app.shows("用时 14.2s")).toBe(true);
  expect(app.shows("已更改 1 个文件")).toBe(true);
  await app.press("查看执行记录");
  await app.waitFor("执行计划");
  const text = () => app.texts().join("\n");
  expect(text().includes("补齐桥接超时")).toBe(true);
  expect(text().includes("先检查网关超时逻辑")).toBe(true);
  expect(text().includes("+12")).toBe(true);
  expect(text().includes("-3")).toBe(true);
  await app.press("查看工具详情 bridge.go");
  await app.waitFor("该操作详情仅保留在本次会话内存中。");
});

test("waiting turn hides empty request details chrome and avoids duplicating PendingPill elapsed timer", async () => {
  const started = new Date(Date.now() - 8000).toISOString();
  const waitingBot: Message = {
    ...messages[0],
    id: "wait-quiet",
    author_kind: "bot",
    author_name: "Lead",
    status: "streaming",
    stage: "思考中…",
    content: "",
    created_at: started,
    trace: {
      requests: [{ started, engine: "agy", model: "gemini", round: 1, attempt: 1, phase: "headers" }],
      tools: [],
    },
  };
  const app = await openGroup(room("root"), 1180, [], [...messages, waitingBot]);
  await app.waitFor("Lead");
  expect(app.texts().some((t) => t.startsWith("思考中…"))).toBe(true);
  expect(app.shows("请求详情")).toBe(false);
  expect(app.texts().some((t) => t.includes("已处理"))).toBe(false);
});

test("single request keeps completed thoughts and diagnostics compact", async () => {
  const thinking = "用户发来一句问候，可以直接用中文回应。";
  const bot: Message = {
    ...messages[0], id: "simple-reply", author_name: "Lead", author_kind: "bot",
    status: "done", content: "你好！有什么可以帮你的吗？", thinking, elapsed_ms: 333,
    trace: {
      tools: [],
      requests: [{
        started: messages[0].created_at, engine: "openai", model: "deepseek-v4.1-flash",
        gateway: "gateway.test", round: 1, attempt: 1, phase: "output", status: 200,
        sent_ms: 61, headers_ms: 272, first_ms: 273, elapsed_ms: 334,
      }],
    },
  };
  const app = await openGroup(room("root"), 1180, [], [...messages, bot]);
  await app.waitFor("请求详情");
  expect(app.shows(thinking)).toBe(false);
  await app.press("查看执行记录");
  await app.waitFor("HTTP 200");
  expect(app.shows("请求诊断")).toBe(false);
  expect(app.shows("已收到模型活动")).toBe(false);
  await app.press("思考过程");
  await app.waitFor(thinking);
});

test("budget profile defaults to coding and can switch to daily", async () => {
  const app = await openGroup({ ...room("root"), handoff_budget: 0 });
  await app.waitFor("会话设置");
  await app.press("会话设置");
  await app.waitFor("自主协作预算");
  await app.waitFor("15M Token · 90 分钟 · 24 次派发 · 最多 5 轮复核");
  await app.press("日常");
  const patch = app.requests().find(r => r.method === "PATCH" && r.body?.includes("budget_profile"));
  expect(JSON.parse(patch?.body || "{}")).toEqual({ budget_profile: "daily", handoff_budget: 0 });
});

test("budget pause gives explicit choices scoped to the active step", async () => {
  const r = room("root");
  r.active_runs = [{ ...run("held", "held", "a"), step: 3, status: "waiting_input", question: "Token 已达上限",
    budget_profile: "coding", budget_choice: "choice1", budget_paused: true }];
  const app = await openGroup(r);
  await app.waitFor("追加预算并继续");
  await app.press("调整预算");
  await app.waitFor("结束并汇总");
  await app.press("追加预算并继续");
  const request = app.requests().find(q => q.url.includes("/runs/held/budget"));
  expect(JSON.parse(request?.body || "{}")).toEqual({ step: 3, choice: "choice1", action: "coding" });
});
