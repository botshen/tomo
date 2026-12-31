import type {
  AgentProfile,
  CatalogItem,
  CLIStatus,
  LocalConfig,
  Member,
  MemberPatch,
  Message,
  Room,
} from "./types";

const BASE_URL = "http://127.0.0.1:4789";

export const FALLBACK_CATALOG: CatalogItem[] = [
  {
    id: "codex:gpt-5.4",
    name: "Codex",
    alias: "codex",
    engine: "codex",
    engine_label: "Codex 订阅",
    model: "gpt-5.4",
    subtitle: "Codex 订阅",
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    avatar_color: "#10B981",
    avatar_glyph: "◉",
    available: true,
  },
  {
    id: "agy:gemini-4-neon",
    name: "Gemini Neon",
    alias: "gemini-4-neon",
    engine: "agy",
    engine_label: "Antigravity (agy)",
    model: "gemini-4-neon",
    subtitle: "Antigravity (agy)",
    efforts: ["low", "medium", "high", "xhigh"],
    default_effort: "high",
    avatar_color: "#F97316",
    avatar_glyph: "✦",
    available: true,
  },
  {
    id: "claude:sonnet",
    name: "Claude Sonnet",
    alias: "claude-sonnet",
    engine: "claude",
    engine_label: "Claude Code",
    model: "sonnet",
    subtitle: "Claude Code CLI",
    efforts: ["low", "medium", "high"],
    default_effort: "medium",
    avatar_color: "#D97706",
    avatar_glyph: "✳",
    available: true,
  },
];

async function reqJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE_URL}${path}`, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(init?.headers ?? {}),
    },
  });
  if (!res.ok) {
    const txt = await res.text().catch(() => "");
    throw new Error(txt || `HTTP ${res.status}`);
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

export async function fetchAgents(): Promise<AgentProfile[]> {
  const data = await reqJSON<{ agents: AgentProfile[] }>("/api/agents");
  return data.agents ?? [];
}

export async function createAgent(
  input: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
): Promise<AgentProfile> {
  const data = await reqJSON<{ agent: AgentProfile }>("/api/agents", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return data.agent;
}

export async function updateAgent(
  id: string,
  input: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
): Promise<AgentProfile> {
  const data = await reqJSON<{ agent: AgentProfile }>(`/api/agents/${id}`, {
    method: "PATCH",
    body: JSON.stringify(input),
  });
  return data.agent;
}

export async function deleteAgent(id: string): Promise<void> {
  await reqJSON<{ ok: boolean }>(`/api/agents/${id}`, { method: "DELETE" });
}

export async function fetchCatalog(): Promise<CatalogItem[]> {
  const data = await reqJSON<{ items: CatalogItem[] }>("/api/catalog");
  return data.items ?? [];
}

export async function refreshCatalog(): Promise<CatalogItem[]> {
  const data = await reqJSON<{ items: CatalogItem[] }>("/api/catalog/refresh", {
    method: "POST",
  });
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

export async function probeProviderModels(
  baseUrl: string,
  apiKey: string,
): Promise<string[]> {
  const data = await reqJSON<{ ok: boolean; models: string[] }>("/api/providers/probe", {
    method: "POST",
    body: JSON.stringify({ base_url: baseUrl, api_key: apiKey }),
  });
  return data.models ?? [];
}

export async function fetchRooms(): Promise<Room[]> {
  const data = await reqJSON<{ rooms: Room[] }>("/api/rooms");
  return data.rooms ?? [];
}

export async function fetchMessages(roomId: string): Promise<Message[]> {
  const data = await reqJSON<{ messages: Message[] }>(`/api/rooms/${roomId}/messages`);
  return data.messages ?? [];
}

export async function createRoom(
  title: string,
  agentIds: string[],
  members?: Omit<Member, "id">[],
): Promise<Room> {
  const data = await reqJSON<{ room: Room }>("/api/rooms", {
    method: "POST",
    body: JSON.stringify({ title, agent_ids: agentIds, members }),
  });
  return data.room;
}

export async function inviteMembers(
  roomId: string,
  agentIds: string[],
  members?: Omit<Member, "id">[],
): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${roomId}/members`, {
    method: "POST",
    body: JSON.stringify({ agent_ids: agentIds, members }),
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
  patch: MemberPatch,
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
