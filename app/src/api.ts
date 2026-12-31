import type { CatalogItem, CLIStatus, LocalConfig, Member, Message, Room } from "./types";

const BASE_URL = "http://127.0.0.1:4789";

export const FALLBACK_CATALOG: CatalogItem[] = [
  {
    id: "codex:default",
    name: "Codex (默认)",
    alias: "codex",
    engine: "codex",
    engine_label: "Codex CLI",
    model: "",
    subtitle: "Local Codex CLI",
    avatar_color: "#10B981",
    avatar_glyph: "⬡",
    available: true,
  },
  {
    id: "claude:sonnet",
    name: "Claude Sonnet",
    alias: "claude-sonnet",
    engine: "claude",
    engine_label: "Claude Code",
    model: "sonnet",
    subtitle: "Local Claude CLI",
    avatar_color: "#D97706",
    avatar_glyph: "✳",
    available: true,
  },
  {
    id: "pi:default",
    name: "Pi Agent",
    alias: "pi",
    engine: "pi",
    engine_label: "Pi CLI",
    model: "",
    subtitle: "Local Pi CLI",
    avatar_color: "#8B5CF6",
    avatar_glyph: "π",
    available: true,
  },
  {
    id: "demo:tomo-lead",
    name: "Tomo Lead (演示)",
    alias: "tomo-lead",
    engine: "demo",
    engine_label: "内置演示",
    model: "tomo-demo-fast",
    subtitle: "免配置模拟流式",
    avatar_color: "#22C55E",
    avatar_glyph: "◉",
    available: true,
  },
  {
    id: "demo:tomo-spark",
    name: "Tomo Spark (演示)",
    alias: "tomo-spark",
    engine: "demo",
    engine_label: "内置演示",
    model: "tomo-demo-creative",
    subtitle: "免配置并发协作者",
    avatar_color: "#3B82F6",
    avatar_glyph: "✦",
    available: true,
  },
];

export function fallbackStarterRoom(): { room: Room; messages: Message[] } {
  const now = new Date().toISOString();
  const room: Room = {
    id: "room_local_welcome",
    kind: "group",
    title: "欢迎小队",
    steward_id: "mem_lead",
    handoff_budget: 0,
    status: "idle",
    last_preview: "点下方 @所有人 或「⚡ 唤起子区」开启独立单聊！",
    updated_at: now,
    members: [
      {
        id: "mem_lead",
        alias: "tomo-lead",
        engine: "demo",
        model: "tomo-demo-fast",
        soul: "友好简洁的群总管，擅长拆解任务并唤起子区交给成员执行。",
        avatar_color: "#22C55E",
        avatar_glyph: "◉",
        is_steward: true,
      },
      {
        id: "mem_spark",
        alias: "tomo-spark",
        engine: "demo",
        model: "tomo-demo-creative",
        soul: "富有创意的系统架构师，善于提出清爽的替代方案。",
        avatar_color: "#3B82F6",
        avatar_glyph: "✦",
        is_steward: false,
      },
    ],
  };
  const messages: Message[] = [
    {
      id: "msg_welcome",
      room_id: room.id,
      author_kind: "system",
      author_name: "Tomo",
      content: "欢迎使用 Tomo！点击「+ 新建群聊」拉入本机真实模型，或点「⚡ 唤起子区」为任意成员开启独立单聊子区。",
      status: "done",
      created_at: now,
    },
  ];
  return { room, messages };
}

async function reqJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE_URL}${path}`, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(init?.headers ?? {}),
    },
  });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`);
  }
  return (await res.json()) as T;
}

export async function fetchHealth(): Promise<boolean> {
  try {
    const data = await reqJSON<{ ok: boolean }>("/api/health");
    return Boolean(data.ok);
  } catch {
    return false;
  }
}

export async function fetchCatalog(): Promise<CatalogItem[]> {
  const data = await reqJSON<{ items: CatalogItem[] }>("/api/catalog");
  return data.items ?? [];
}

export async function fetchConfig(): Promise<{ config: LocalConfig; clis: CLIStatus[] }> {
  return reqJSON<{ config: LocalConfig; clis: CLIStatus[] }>("/api/config");
}

export async function saveConfig(
  cfg: LocalConfig,
): Promise<{ config: LocalConfig; items: CatalogItem[] }> {
  return reqJSON<{ config: LocalConfig; items: CatalogItem[] }>("/api/config", {
    method: "PUT",
    body: JSON.stringify(cfg),
  });
}

export async function fetchRooms(): Promise<Room[]> {
  const data = await reqJSON<{ rooms: Room[] }>("/api/rooms");
  return data.rooms ?? [];
}

export async function fetchMessages(roomId: string): Promise<Message[]> {
  const data = await reqJSON<{ messages: Message[] }>(`/api/rooms/${roomId}/messages`);
  return data.messages ?? [];
}

export async function createRoom(title: string, members: Omit<Member, "id">[]): Promise<Room> {
  const data = await reqJSON<{ room: Room }>("/api/rooms", {
    method: "POST",
    body: JSON.stringify({ title, members }),
  });
  return data.room;
}

export async function inviteMembers(roomId: string, members: Omit<Member, "id">[]): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${roomId}/members`, {
    method: "POST",
    body: JSON.stringify({ members }),
  });
  return data.room;
}

export async function spawnSubthread(
  parentId: string,
  payload: { member_id?: string; alias?: string; title?: string; prompt?: string },
): Promise<{ subthread: Room; card: Message }> {
  return reqJSON<{ subthread: Room; card: Message }>(`/api/rooms/${parentId}/subthreads`, {
    method: "POST",
    body: JSON.stringify(payload),
  });
}

export async function updateMember(
  roomId: string,
  memberId: string,
  patch: { alias?: string; soul?: string; is_steward?: boolean },
): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${roomId}/members/${memberId}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
  return data.room;
}

export async function sendMessage(
  roomId: string,
  content: string,
  target: string,
): Promise<{ user_message: Message; bot_messages: Message[] }> {
  return reqJSON<{ user_message: Message; bot_messages: Message[] }>(
    `/api/rooms/${roomId}/messages`,
    {
      method: "POST",
      body: JSON.stringify({ content, target }),
    },
  );
}
