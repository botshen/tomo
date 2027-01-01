import { describe, expect, test } from "nsh/test";
import { roomLabel, roomLabels } from "./collaboration";
import { sidebarSections, sidebarTree } from "./sidebar";
import type { Room } from "./types";

function mkRoom(id: string, patch: Partial<Room> = {}): Room {
  return {
    id,
    kind: patch.parent_id ? "subthread" : "group",
    title: id,
    members: [],
    handoff_budget: 8,
    status: "idle",
    updated_at: "2027-01-01T00:00:00Z",
    ...patch,
  };
}

describe("sidebar project filter", () => {
  test("distinguishes identical folder names, blank chats and filed work", () => {
    const rooms = [
      mkRoom("a", { work_dir: "/team/app" }),
      mkRoom("b", { work_dir: "/personal/app" }),
      mkRoom("c"),
      mkRoom("d", { temporary: true, status: "done", work_dir: "/team/app" }),
    ];
    const list = (project?: string) => sidebarSections(rooms, { project, shown: ["b"], drafts: { b: "Keep" } });
    expect(list().primary.map(r => r.id)).toEqual(["a", "b", "c"]);
    expect(list("").primary.map(r => r.id)).toEqual(["c"]);
    expect(list("/team/app").primary.map(r => r.id)).toEqual(["a"]);
    expect(list("/team/app").filed.map(r => r.id)).toEqual(["d"]);
    expect(list("/personal/app").filed).toEqual([]);
    expect(list("/personal/app").primary.map(r => r.id)).toEqual(["b"]);
  });

  test("hides running temporary delegated subthreads until opened, failed, or needing human attention", () => {
    const parent = mkRoom("main", { work_dir: "/team/app" });
    const runningChild = mkRoom("sub-run", {
      parent_id: "main",
      temporary: true,
      status: "working",
      work_dir: "/team/app",
      active_runs: [{
        id: "run_child", root_id: "run_root", parent_id: "run_root", room_id: "sub-run",
        member_id: "m1", alias: "A", status: "running", title: "work", step: 1,
        auto_resume: false,
      }],
    });
    const failedChild = mkRoom("sub-err", { parent_id: "main", temporary: true, status: "error", work_dir: "/team/app" });
    const askingChild = mkRoom("sub-ask", {
      parent_id: "main",
      temporary: true,
      status: "waiting_input",
      work_dir: "/team/app",
      active_runs: [{
        id: "run_1", root_id: "run_root", parent_id: "run_root", room_id: "sub-ask",
        member_id: "m1", alias: "A", status: "waiting_input", title: "ask", step: 1,
        question: "Approve merge?", auto_resume: false,
      }],
    });
    const rooms = [parent, runningChild, failedChild, askingChild];
    const sections = sidebarSections(rooms, { project: "/team/app", shown: [], drafts: {} });
    expect(sections.primary.map(r => r.id)).toEqual(["main", "sub-err", "sub-ask"]);
    expect(sections.filed.map(r => r.id)).toEqual(["sub-run"]);

    const opened = sidebarSections(rooms, { project: "/team/app", shown: ["sub-run"], drafts: {} });
    expect(opened.primary.map(r => r.id)).toEqual(["main", "sub-run", "sub-err", "sub-ask"]);
  });

  test("precomputed labels match individual room labels even outside the visible project", () => {
    const rooms = [
      mkRoom("room_1234", { title: "Build" }),
      mkRoom("room_2345", { title: "Build", work_dir: "/team/app" }),
      mkRoom("room_3456", { title: "Review" }),
    ];
    const label = roomLabels(rooms);
    expect(label()).toBe("");
    expect(rooms.map(label)).toEqual(rooms.map(r => roomLabel(r, rooms)));
    expect(label(rooms[0])).toBe("Build · 1234");
    expect(roomLabels(rooms.slice(1))(rooms[1])).toBe("Build");
  });
});

describe("sidebarTree grouping", () => {
  test("groups direct and grandchild subthreads under their visible root without losing order", () => {
    const root = mkRoom("main");
    const childA = mkRoom("sub-a", { parent_id: "main" });
    const grandChild = mkRoom("sub-b", { parent_id: "sub-a" });
    const solo = mkRoom("solo");
    const rooms = [root, childA, grandChild, solo];

    const groups = sidebarTree(rooms, rooms);
    expect(groups.map((g) => g.root.id)).toEqual(["main", "solo"]);
    expect(groups[0].children.map((c) => c.id)).toEqual(["sub-a", "sub-b"]);
    expect(groups[0].expanded).toBe(true);
    expect(groups[0].visibleChildren.map((c) => c.id)).toEqual(["sub-a", "sub-b"]);
  });

  test("auto-collapses quiet groups with >= 3 children while keeping pinned/active children visible", () => {
    const root = mkRoom("main");
    const c1 = mkRoom("c1", { parent_id: "main" });
    const c2 = mkRoom("c2", { parent_id: "main" });
    const c3 = mkRoom("c3", { parent_id: "main" });
    const rooms = [root, c1, c2, c3];

    const quiet = sidebarTree(rooms, rooms);
    expect(quiet[0].expanded).toBe(false);
    expect(quiet[0].visibleChildren).toEqual([]);
    expect(quiet[0].hiddenCount).toBe(3);

    const collapsedWithPinned = sidebarTree(rooms, rooms, {
      expandedMap: { main: false },
      pinnedIds: new Set(["c2"]),
    });
    expect(collapsedWithPinned[0].expanded).toBe(false);
    expect(collapsedWithPinned[0].visibleChildren.map((c) => c.id)).toEqual(["c2"]);
    expect(collapsedWithPinned[0].hiddenCount).toBe(2);
  });

  test("focus mode stays flat and annotates child rows with parent title", () => {
    const root = mkRoom("main", { title: "Main War Room" });
    const busyChild = mkRoom("worker", { parent_id: "main", status: "working" });
    const groups = sidebarTree([busyChild], [root, busyChild], { focused: true });

    expect(groups.length).toBe(1);
    expect(groups[0].root.id).toBe("worker");
    expect(groups[0].parentTitle).toBe("Main War Room");
    expect(groups[0].children).toEqual([]);
  });
});
