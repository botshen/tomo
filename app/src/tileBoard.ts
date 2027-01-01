import { development } from "./api";
import { computed, signal, Storage, windowSize } from "nsh";
import { descendants } from "./collaboration";
import { word } from "./collabText";
import type { Message, Room, RunRecord } from "./types";

type Layout = { ids: string[]; grid: boolean; chosen?: boolean };
type Boards = Record<string, Layout>;
const layoutKey = (development ? "dev." : "") + "tomo.panes.v1";

// Legacy layouts were limited to one branch. Only layouts explicitly pinned
// by the user in the new UI may restore a mix of unrelated conversations.
export function restoreLayout(value: unknown, root: string, rooms: Room[]): Layout | undefined {
  if (!value || typeof value !== "object") return;
  const data = value as Partial<Layout>;
  if (!Array.isArray(data.ids)) return;
  const valid = new Set(
    data.chosen === true ? rooms.map((r) => r.id) : [root, ...descendants(rooms, root).map((r) => r.id)],
  );
  const ids = [...new Set(data.ids.filter((id) => typeof id === "string" && valid.has(id)))].slice(0, 4);
  if (ids.length >= 2) return { ids, grid: data.grid === true };
}

export function paneRows(ids: string[], grid: boolean) {
  if (!grid || ids.length < 3) return [{ row: 0, ids }];
  // Three working areas get a wide top pane, four get an even two-by-two.
  const at = ids.length === 3 ? 1 : 2;
  return [
    { row: 0, ids: ids.slice(0, at) },
    { row: 1, ids: ids.slice(at) },
  ];
}

// A room can be reused several times in one plan. Choose the most recent
// assignment in the selected tree, still allowing individual card previews.
export function taskPanes(runs: RunRecord[]) {
  const latest: Record<string, RunRecord> = {};
  for (const r of runs) {
    const old = latest[r.room_id];
    if (!old || Date.parse(r.created_at) >= Date.parse(old.created_at)) latest[r.room_id] = r;
  }
  const ids = Object.keys(latest);
  const history: Record<string, string> = {};
  for (const id of ids) {
    const item = latest[id];
    if (["cancelled", "interrupted", "done", "error"].includes(item.status)) history[id] = item.id;
  }
  return { ids, history };
}

// Prefer this task's participants. A chat used for many tasks should not
// bring back every previous collaborator just because it shares a workspace.
export function initialPanes(room: Room, rooms: Room[], messages: Message[]) {
  const roots = new Set(room.active_runs?.map((r) => r.root_id));
  const working = rooms.filter((r) => r.active_runs?.some((run) => roots.has(run.root_id)));
  if (working.some((r) => r.id !== room.id))
    return [room.id, ...working.filter((r) => r.id !== room.id).map((r) => r.id)];
  const last = room.last_run_id;
  if (last) {
    const batch = new Set<string>();
    for (const m of messages) {
      if (m.run_id === last && m.caller_alias && m.source_room_id) batch.add(m.source_room_id);
      if (m.source_run_id === last && m.subthread_id) batch.add(m.subthread_id);
    }
    const present = [...batch].filter((id) => rooms.some((r) => r.id === id));
    if (present.length) return [room.id, ...present];
  }
  return [
    room.id,
    ...rooms
      .filter((r) => r.parent_id === room.id || r.id === room.parent_id)
      .slice(0, 3)
      .map((r) => r.id),
  ];
}

// Room updates move an active thread to the top of the chat list. Keep
// the tab strip still for this whole board session, including newly opened
// workers. Its labels and status still come from the latest room records.
export function orderedTabs(branch: Room[], previous: string[]) {
  const current = new Map(branch.map((r) => [r.id, r]));
  const order = new Set([...previous, ...current.keys()]);
  return [...order].flatMap((id) => (current.has(id) ? [current.get(id)!] : []));
}

// A docked terminal can live beside the comparison. Never squeeze a
// transcript below a useful width, or silently discard chosen panels.
export function boardGeometry(width: number, height: number, count: number, docked: boolean, preferred?: number) {
  const targetWidth = Math.min(500, Math.max(420, width - 770));
  const wide = height >= 700 && width >= 780;
  const needed = wide ? 2 : Math.min(4, Math.max(2, count));
  const dockWidth = docked && width - targetWidth >= needed * 355
    ? Math.min(width - needed * 355, Math.max(380, preferred ?? targetWidth))
    : 0;
  const columns = Math.max(2, Math.min(4, Math.floor((width - dockWidth) / 355)));
  return { dockWidth, columns, wide, forcedGrid: wide && dockWidth > 0 && count > columns };
}

export function createTileBoard(
  rooms: () => Room[],
  root: () => string,
  terminal: () => boolean = () => false,
  dockSize: () => number | undefined = () => undefined,
) {
  const ids = signal<string[]>([]);
  const grid = signal(false);
  const history = signal<Record<string, string>>({});
  const pinned = signal<Boards>({});
  const tabOrder = signal<string[]>([]);
  // A working set is local to this board. Keep dismissed participants
  // available to re-open. The + picker can bring in any unrelated room.
  const tabs = computed(() => {
    if (!ids().length) return [];
    const order = [...new Set([...ids(), ...tabOrder()])];
    const known = new Set(order);
    return orderedTabs(
      rooms().filter((r) => known.has(r.id)),
      order,
    );
  });
  const pending = signal(false);
  const loaded = signal(false);
  const issue = signal("");
  const geometry = computed(() =>
    boardGeometry(windowSize().width, windowSize().height, ids().length, terminal(), dockSize()),
  );
  const wide = computed(() => geometry().wide);
  const columns = computed(() => geometry().columns);
  const dockWidth = computed(() => geometry().dockWidth);
  const forcedGrid = computed(() => geometry().forcedGrid);
  const useGrid = computed(() => (grid() || forcedGrid()) && wide() && ids().length >= 3);
  const visible = computed(() => ids().slice(0, useGrid() ? 4 : columns()));
  const rows = computed(() => paneRows(visible(), useGrid()));
  const saved = computed(() => restoreLayout(pinned()[root()], root(), rooms()));
  const matches = computed(
    () => !!saved() && saved()?.ids.join(",") === visible().join(",") && saved()?.grid === grid(),
  );
  const canPin = computed(
    () => loaded() && !pending() && visible().length > 1 && !visible().some((id) => history()[id]),
  );
  const pin = async () => {
    if (!canPin()) return;
    const value = { ...pinned() };
    if (matches()) delete value[root()];
    else value[root()] = { ids: visible(), grid: grid(), chosen: true };
    pending.set(true);
    issue.set("");
    try {
      await Storage.setItem(layoutKey, JSON.stringify(value));
      pinned.set(value);
    } catch {
      issue.set(word("layoutFailed"));
    } finally {
      pending.set(false);
    }
  };
  void Storage.getItem(layoutKey)
    .then((raw) => {
      const data: unknown = JSON.parse(raw ?? "{}");
      if (data && typeof data === "object" && !Array.isArray(data)) pinned.set(data as Boards);
    })
    .catch(() => {})
    .finally(() => loaded.set(true));
  const close = () => {
    ids.set([]);
    history.set({});
    issue.set("");
    grid.set(false);
  };
  const open = (
    rootId: string,
    initial: string[],
    remember: boolean,
    filter: Record<string, string> = {},
  ) => {
    const layout = remember ? restoreLayout(pinned()[rootId], rootId, rooms()) : undefined;
    const chosen = layout?.ids ?? [...new Set(initial.filter(Boolean))].slice(0, 4);
    history.set(filter);
    grid.set(layout?.grid ?? (chosen.length > columns() && wide()));
    ids.set(chosen);
    tabOrder.set([...new Set([rootId, ...chosen, ...(layout ? [] : initial)])]);
  };
  const toggle = (id: string) => {
    const previous = visible();
    if (previous.includes(id)) {
      const left = previous.filter((x) => x !== id);
      if (!left.length) {
        close();
        return;
      }
      ids.set(left);
      return;
    }
    if (!tabOrder().includes(id)) tabOrder.set([...tabOrder(), id]);
    const capacity = wide() ? 4 : columns();
    if (previous.length >= columns() && wide()) grid.set(true);
    ids.set([...previous.slice(0, capacity - 1), id]);
  };
  const latest = (id: string) => history.update((prev) => ({ ...prev, [id]: "" }));
  const reveal = (id: string, task: string) => {
    if (!visible().includes(id)) toggle(id);
    history.update((prev) => ({ ...prev, [id]: task }));
  };
  return {
    ids,
    tabs,
    dockWidth,
    forcedGrid,
    visible,
    rows,
    open,
    toggle,
    reveal,
    close,
    pin,
    saved,
    matches,
    canPin,
    pending,
    issue,
    grid,
    wide,
    useGrid,
    history,
    latest,
  };
}
