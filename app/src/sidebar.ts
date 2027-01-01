import type { Room } from "./types";
import { isBusy, needsAttention } from "./collaboration";

export interface SidebarContext {
  shown: string[];
  drafts: Record<string, string>;
  focused?: boolean;
  project?: string;
}

export interface SidebarTreeOptions {
  /** Room ids that must remain visible even when their parent group is collapsed. */
  pinnedIds?: ReadonlySet<string>;
  /** Explicit user expand/collapse overrides keyed by root room id. */
  expandedMap?: Record<string, boolean>;
  /** Focus view stays flat (never pulls inactive ancestors back into view) with parent title hints. */
  focused?: boolean;
}

export interface SidebarGroup {
  root: Room;
  /** Parent room title when this row is displayed standalone in focus mode or without a visible parent. */
  parentTitle?: string;
  /** All visible descendants under this root (flattened to depth 2 for narrow sidebars). */
  children: Room[];
  /** Children rendered right now (all when expanded; pinned/urgent children when collapsed). */
  visibleChildren: Room[];
  /** Count of children currently tucked away while collapsed. */
  hiddenCount: number;
  expanded: boolean;
  /** Number of children waiting on user approval/input. */
  attentionCount: number;
  /** Number of children currently running. */
  activeCount: number;
}

// Visibility is independent of permission inheritance and task ancestry.
// A reusable chat, a manual branch or a changed working copy stays visible.
// Delegated temporary child threads stay hidden inside their parent task card
// while running silently, surfacing whenever they fail, need human input or
// approval, are explicitly opened, or have a user draft.
export function canFile(room: Room) {
  if (!room.temporary || room.copy_base || room.linked_room_ids?.length) return false;
  if (
    room.status === "waiting_input" ||
    room.status === "waiting_approval" ||
    room.active_runs?.some(needsAttention)
  ) {
    return false;
  }
  if (room.status === "error" && room.resolution !== "recovered") return false;
  if (
    room.parent_id &&
    (room.status === "working" || room.status === "waiting_children" || room.status === "waiting_dependencies") &&
    (!room.active_runs?.length || room.active_runs.every((r) => Boolean(r.parent_id)))
  ) {
    return true;
  }
  if (isBusy(room)) return false;
  return room.status === "done" || room.status === "cancelled" || room.resolution === "recovered";
}

export function sidebarSections(rooms: Room[], context: SidebarContext) {
  const shown = new Set(context.shown);
  const primary: Room[] = [];
  const filed: Room[] = [];
  for (const room of rooms) {
    if (context.project !== undefined && (room.work_dir ?? "") !== context.project) continue;
    if (shown.has(room.id) || (isBusy(room) && !canFile(room)) || context.drafts[room.id]?.trim()) {
      primary.push(room);
    } else if (!context.focused) {
      (canFile(room) ? filed : primary).push(room);
    }
  }
  return { primary, filed };
}

export function sidebarRooms(rooms: Room[], focus?: SidebarContext) {
  return focus
    ? sidebarSections(rooms, { ...focus, focused: true }).primary
    : rooms.filter((room) => !canFile(room));
}

function isUrgentOrActive(room: Room, pinned: ReadonlySet<string>): boolean {
  return (
    pinned.has(room.id) ||
    isBusy(room) ||
    Boolean(room.active_runs?.some(needsAttention))
  );
}

/**
 * Groups derived conversations under their root parent conversation (max 2 visual levels)
 * so spawned subchats stay neatly nested without ever hiding active/waiting/open children.
 */
export function sidebarTree(
  visible: Room[],
  allRooms: Room[],
  options: SidebarTreeOptions = {},
): SidebarGroup[] {
  const pinned = options.pinnedIds ?? new Set<string>();
  const expandedMap = options.expandedMap ?? {};
  const allById = new Map(allRooms.map((r) => [r.id, r]));

  if (options.focused) {
    return visible.map((room) => ({
      root: room,
      parentTitle: room.parent_id ? allById.get(room.parent_id)?.title : undefined,
      children: [],
      visibleChildren: [],
      hiddenCount: 0,
      expanded: true,
      attentionCount: 0,
      activeCount: 0,
    }));
  }

  const visibleById = new Map(visible.map((r) => [r.id, r]));
  const rootFor = (room: Room): Room => {
    let highestVisible = room;
    let cursor: Room | undefined = room;
    const seen = new Set<string>([room.id]);
    while (cursor?.parent_id && !seen.has(cursor.parent_id)) {
      seen.add(cursor.parent_id);
      const parent = allById.get(cursor.parent_id);
      if (!parent) break;
      if (visibleById.has(parent.id)) {
        highestVisible = parent;
      }
      cursor = parent;
    }
    return highestVisible;
  };

  const order: string[] = [];
  const childrenByRoot = new Map<string, Room[]>();
  const ensureRoot = (rootId: string) => {
    if (!childrenByRoot.has(rootId)) {
      childrenByRoot.set(rootId, []);
      order.push(rootId);
    }
  };

  for (const room of visible) {
    const root = rootFor(room);
    ensureRoot(root.id);
    if (root.id !== room.id) {
      childrenByRoot.get(root.id)!.push(room);
    }
  }

  return order.map((rootId) => {
    const root = visibleById.get(rootId)!;
    const children = childrenByRoot.get(rootId) ?? [];
    const attentionCount = children.filter((c) => c.active_runs?.some(needsAttention)).length;
    const activeCount = children.filter((c) => isBusy(c)).length;
    const hasUrgentChild = children.some((c) => isUrgentOrActive(c, pinned));

    // Auto-expand groups with urgent/active children or <= 2 children; auto-collapse larger quiet groups.
    const defaultExpanded = children.length <= 2 || hasUrgentChild;
    const expanded =
      rootId in expandedMap ? Boolean(expandedMap[rootId]) : defaultExpanded;

    const visibleChildren = expanded
      ? children
      : children.filter((c) => isUrgentOrActive(c, pinned));

    return {
      root,
      parentTitle: root.parent_id ? allById.get(root.parent_id)?.title : undefined,
      children,
      visibleChildren,
      hiddenCount: Math.max(0, children.length - visibleChildren.length),
      expanded,
      attentionCount,
      activeCount,
    };
  });
}

export function initialConversation(rooms: Room[]) {
  // A late task update should not cause the next launch to open in a
  // temporary conversation instead of the chat the user started.
  return (rooms.find((room) => !room.temporary) ?? rooms.find((room) => !canFile(room)) ?? rooms[0])?.id ?? "";
}
