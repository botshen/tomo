import { describe, expect, test } from "nsh/test";
import { sidebarTree } from "./sidebar";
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
