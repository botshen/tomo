import { watchRoom, type RoomEvent } from "./roomStream";
import type {
  AgentProfile,
  ContextReference,
  ContextMode,
  RunRecord,
  RunListItem,
  Outcome,
  TeamMode,
  CatalogItem,
  CLIStatus,
  LocalConfig,
  Member,
  MemberPatch,
  Message,
  Room,
} from "./types";

// Two fixed local destinations. Never take an API URL from a room, a link or
// the user's shell, and never fall back to the work service on a failed probe.
let BASE_URL = "http://127.0.0.1:4789";
export let development = false;
export function useDevProfile() {
  development = true;
  BASE_URL = "http://127.0.0.1:4790";
}

function profileFetch(url: Parameters<typeof fetch>[0], init?: RequestInit) {
  const profile = development ? "dev" : "work";
  return fetch(url, { ...init, headers: { ...init?.headers, "X-Tomo-Profile": profile } });
}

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

export async function reqJSON<T>(path: string, init?: RequestInit): Promise<T> {
  // Streaming readers and the native directory picker control their own lifetime.
  const controller = init?.signal || path === "/api/fs/pick-dir" ? undefined : new AbortController();
  const timeout = controller ? setTimeout(() => controller.abort(), path === "/api/health" ? 5000 : 30000) : undefined;
  try {
    const res = await profileFetch(`${BASE_URL}${path}`, {
      ...init,
      signal: init?.signal ?? controller?.signal,
      headers: {
        ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
        ...(init?.headers ?? {}),
      },
    });
    if (!res.ok) {
      const txt = await res.text().catch(() => "");
      let reason = txt;
      try { reason = JSON.parse(txt).error || txt; } catch { /* plain-text status */ }
      throw new Error(reason || `HTTP ${res.status}`);
    }
    return (await res.json()) as T;
  } finally {
    clearTimeout(timeout);
  }
}

export function retrySave() {
  return reqJSON<{saved:boolean}>("/api/storage/retry", {method:"POST"});
}

export async function fetchToolDetail(
  roomId: string,
  messageId: string,
  toolId: string,
): Promise<{ kind?: "diff" | "command" | "search" | "read" | "other"; summary?: string; diff?: string; output?: string } | null> {
  if (!roomId || !messageId || !toolId) return null;
  try {
    return await reqJSON<{ kind?: "diff" | "command" | "search" | "read" | "other"; summary?: string; diff?: string; output?: string }>(
      `/api/rooms/${encodeURIComponent(roomId)}/messages/${encodeURIComponent(messageId)}/tools/${encodeURIComponent(toolId)}`,
    );
  } catch {
    return null;
  }
}

export async function fetchHealth(): Promise<boolean> {
  try {
    const data = await reqJSON<{ ok: boolean; profile?: string }>("/api/health");
    return Boolean(data.ok && (development ? data.profile === "dev" : data.profile === "work" || data.profile === undefined));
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

export async function fetchRuntimes(): Promise<CLIStatus[]> {
  return (await reqJSON<{ clis: CLIStatus[] }>("/api/clis")).clis ?? [];
}

export async function fetchConfig() {
  return reqJSON<{ config: LocalConfig; clis: CLIStatus[]; locale_update?: boolean }>("/api/config");
}

export function saveLocale(locale: NonNullable<LocalConfig["locale"]>) {
  return reqJSON<{locale: string}>("/api/config/locale", {
    method: "PUT",
    body: JSON.stringify({ locale }),
  });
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

export async function fetchRooms(signal?: AbortSignal): Promise<Room[]> {
  const data = await reqJSON<{ rooms: Room[] }>("/api/rooms", { signal });
  return data.rooms ?? [];
}

export async function fetchMessages(roomId: string, signal?: AbortSignal): Promise<Message[]> {
  const data = await reqJSON<{ messages: Message[] }>(`/api/rooms/${roomId}/messages`, { signal });
  return data.messages ?? [];
}

export async function createRoom(
  title: string,
  agentIds: string[],
  members?: Omit<Member, "id">[],
  workDir?: string,
): Promise<Room> {
  const data = await reqJSON<{ room: Room }>("/api/rooms", {
    method: "POST",
    body: JSON.stringify({ title, agent_ids: agentIds, members, work_dir: workDir }),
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
  payload: {
    member_id?: string; alias?: string; title?: string; prompt?: string;
    context?: ContextMode; cutoff?: string; references?: string[]; auto_resume?: boolean;
  },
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

function messagePost(data: object, files?: File[]): RequestInit {
  if (!files?.length) return { method: "POST", body: JSON.stringify(data) };
  const body = new FormData();
  body.append("message", JSON.stringify(data));
  for (const file of files) body.append("file", file, file.name);
  return { method: "POST", body, headers: { "X-Tomo-Local": "interactive" } };
}

export async function attachmentBlob(room: string, message: string, file: string, preview: boolean, signal: AbortSignal) {
  const path = `/api/rooms/${encodeURIComponent(room)}/messages/${encodeURIComponent(message)}/attachments/${encodeURIComponent(file)}`;
  const res = await profileFetch(BASE_URL + path + (preview ? "?preview=1" : ""), {
    headers: { "X-Tomo-Local": "interactive" }, signal,
  });
  if (!res.ok) throw new Error("Attachment unavailable");
  return res.blob();
}

export async function resolveBudget(id: string, step: number, choice: string, action: string) {
  return reqJSON(`/api/runs/${encodeURIComponent(id)}/budget`, {
    method: "POST", body: JSON.stringify({ step, choice, action }),
  });
}

export async function replyQuestion(id: string, step: number, content: string, files?: File[]) {
  return reqJSON<{ user_message: Message; bot_messages: Message[] }>(`/api/runs/${encodeURIComponent(id)}/reply`, {
    ...messagePost({ step, content }, files),
  });
}

export async function sendMessage(
  roomId: string,
  content: string,
  target: string,
  mode: "steer" | "queue" = "queue",
  run_id?: string,
  files?: File[],
): Promise<{ user_message: Message; bot_messages: Message[] }> {
  return reqJSON<{ user_message: Message; bot_messages: Message[] }>(
    `/api/rooms/${roomId}/messages`,
    messagePost({ content, target, mode, run_id }, files),
  );
}

export async function patchRoom(id: string, patch: Partial<Pick<Room, "title" | "budget_profile" | "handoff_budget" | "work_dir" | "steward_id">>): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
  return data.room;
}

export const updateWorkspace = (id: string, dir: string) => patchRoom(id, { work_dir: dir });

export interface DirEntry {
  name: string;
  path: string;
  is_git?: boolean;
}

export interface ListDirsResult {
  path: string;
  parent: string;
  dirs: DirEntry[];
  shortcuts: DirEntry[];
}

export async function listDirs(path = ""): Promise<ListDirsResult> {
  const q = path ? `?path=${encodeURIComponent(path)}` : "";
  return reqJSON<ListDirsResult>(`/api/fs/dirs${q}`);
}

export async function pickDirectory(): Promise<{ cancelled: boolean; path: string }> {
  return reqJSON<{ cancelled: boolean; path: string }>("/api/fs/pick-dir", {
    method: "POST",
    body: "{}",
  });
}

export function subscribeRoom(id: string, emit: (event: RoomEvent) => void, extra: string[] = [], onConnection?: (online: boolean) => void) {
  const others = extra.map((key) => `&also=${encodeURIComponent(key)}`).join("");
  return watchRoom(`${BASE_URL}/api/events?room=${encodeURIComponent(id)}${others}`, emit, async (signal) => {
    const [rooms, messages, ...otherHistories] = await Promise.all([
      fetchRooms(signal),
      id ? fetchMessages(id, signal) : Promise.resolve([]),
      ...extra.map((key) => fetchMessages(key, signal)),
    ] as const);
    const histories: Record<string, Message[]> = {};
    extra.forEach((key, i) => { histories[key] = otherHistories[i]; });
    return { type: "snapshot", room_id: id, rooms, messages, histories };
  }, profileFetch, onConnection);
}
export async function setConversationLink(room: string, other: string, enabled: boolean): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${encodeURIComponent(room)}/links`, {
    method: "PATCH", headers: { "X-Tomo-Local": "interactive" },
    body: JSON.stringify({ room_id: other, enabled }),
  });
  return data.room;
}

export async function setTeamMode(roomId: string, mode: TeamMode): Promise<Room> {
  const data = await reqJSON<{ room: Room }>(`/api/rooms/${roomId}/team`, {
    method: "PATCH", body: JSON.stringify({ mode }),
  });
  return data.room;
}

export async function fetchContext(roomId: string): Promise<ContextReference[]> {
  const data = await reqJSON<{ references: ContextReference[] }>(`/api/rooms/${roomId}/context`);
  return data.references;
}

export async function fetchRun(id: string): Promise<RunRecord> {
  const data = await reqJSON<{ run: RunRecord }>(`/api/runs/${id}`);
  return data.run;
}

export async function fetchOutcomes(issues:boolean,signal:AbortSignal):Promise<Outcome[]> {
  const query = "/api/outcomes?limit=30&issues=" + issues;
  const data = await reqJSON<{ outcomes: Outcome[] }>(query,{signal,headers:{"X-Tomo-Local":"interactive"}});
  return data.outcomes;
}

export async function fetchRunHistory(room: string, signal: AbortSignal): Promise<RunListItem[]> {
  const data = await reqJSON<{ runs: RunListItem[] }>(`/api/runs?room_id=${encodeURIComponent(room)}&view=history`, {signal});
  return data.runs;
}

export async function fetchRunTree(root: string, signal: AbortSignal): Promise<RunRecord[]> {
  const data = await reqJSON<{ runs: RunRecord[] }>(`/api/runs?root_id=${encodeURIComponent(root)}`, {signal});
  return data.runs;
}

export async function stopRun(id: string) {
  return reqJSON<{ run: RunRecord }>(`/api/runs/${id}/stop`, { method: "POST" });
}

export async function resumeRun(id: string, instruction = "") {
  return reqJSON<{ run: RunRecord }>(`/api/runs/${id}/resume`, {
    method: "POST", body: JSON.stringify({ instruction }),
  });
}

export interface DiffReview {
  base: string;
  directory: string;
  files: { path:string; added:number; removed:number; binary?:boolean }[];
  patch?: string;
  patch_file?: string;
  patch_truncated?: boolean;
}
export const getChanges = (id:string,signal:AbortSignal) => reqJSON<DiffReview>(
  `/api/rooms/${encodeURIComponent(id)}/changes?patch=true`,
  {signal,headers:{"X-Tomo-Local":"interactive"}},
);
export const getWorkspaceDiff = (id:string,file:string|undefined,signal:AbortSignal,patch=true) => {
  const params = [`patch=${patch ? "true" : "false"}`];
  if (file) params.push(`file=${encodeURIComponent(file)}`);
  return reqJSON<DiffReview>(
    `/api/rooms/${encodeURIComponent(id)}/diff?${params.join("&")}`,
    {signal,headers:{"X-Tomo-Local":"interactive"}},
  );
};

export async function dangerMode(enabled?: boolean): Promise<boolean> {
  const data = await reqJSON<{ enabled: boolean }>("/api/danger-mode", {
    headers: { "X-Tomo-Local": "interactive" },
    ...(enabled === undefined ? {} : { method: "PATCH", body: JSON.stringify({ enabled }) }),
  });
  if (typeof data.enabled !== "boolean") throw new Error("Invalid access setting");
  return data.enabled;
}

export async function setProjectAccess(room: Room, enabled: boolean): Promise<Room> {
  const data = await reqJSON<{room: Room}>(`/api/rooms/${encodeURIComponent(room.id)}/project-access`, {
    method: "PATCH", headers: { "X-Tomo-Local": "interactive" },
    body: JSON.stringify({ work_dir: room.work_dir, enabled }),
  });
  return data.room;
}

export async function setCodexSandbox(room:Room,mode:import("./types").CodexSandbox) {
  const data=await reqJSON<{room:Room}>(`/api/rooms/${encodeURIComponent(room.id)}/codex-sandbox`,{
    method:"PATCH",headers:{"X-Tomo-Local":"interactive"},
    body:JSON.stringify({mode,work_dir:mode==="workspace-write"?room.work_dir:undefined}),
  });
  return data.room;
}

export async function setCopyAccess(id:string,enabled:boolean) {
  const data=await reqJSON<{room:Room}>(`/api/rooms/${encodeURIComponent(id)}/copies`,{
    method:"PATCH",headers:{"X-Tomo-Local":"interactive"},body:JSON.stringify({enabled}),
  });
  return data.room;
}

export interface SearchHit {
  room_id: string;
  message_id: string;
  room_title: string;
  author: string;
  excerpt: string;
  created_at: string;
}

export async function findMessages(query:string,signal:AbortSignal) {
  const {hits} = await reqJSON<{hits: SearchHit[]}>("/api/search", {
    method:"POST", signal, headers:{"X-Tomo-Local":"interactive"},
    body:JSON.stringify({query,limit:16}),
  });
  return hits;
}

export interface Approval {
  id:string;
  room_id:string;
  run_id:string;
  alias:string;
  title:string;
  directory:string;
  command:string;
  view:string;
  created_at:string;
}

export async function getApprovals(signal:AbortSignal) {
  const {approvals}=await reqJSON<{approvals:Approval[]}>("/api/approvals",{
    signal,headers:{"X-Tomo-Local":"interactive"},
  });
  return approvals;
}

export function decideApproval(id:string, allow:boolean) {
  return reqJSON<{resolved:boolean}>("/api/approvals/"+encodeURIComponent(id), {
    method:"POST",headers:{"X-Tomo-Local":"interactive"},body:JSON.stringify({allow}),
  });
}

export interface WorkflowTemplate {
  id: string;
  title: string;
  title_en?: string;
  description: string;
  description_en?: string;
  source: "builtin" | "project";
  file?: string;
  mode?: string;
  tags?: string[];
  prompt: string;
}

export interface RepoPolicy {
  active: boolean;
  source?: string;
  ask_first?: string[];
  deny_commands?: string[];
  protected_paths?: string[];
  rules?: string[];
  max_repeat_steps?: number;
  parse_error?: string;
}

export async function fetchRoomWorkflows(roomId: string, signal?: AbortSignal): Promise<WorkflowTemplate[]> {
  const data = await reqJSON<{ workflows?: WorkflowTemplate[] }>(
    `/api/rooms/${encodeURIComponent(roomId)}/workflows`,
    { signal },
  );
  return data.workflows ?? [];
}

export async function fetchRoomPolicy(roomId: string, signal?: AbortSignal): Promise<RepoPolicy> {
  const data = await reqJSON<{ policy?: RepoPolicy }>(
    `/api/rooms/${encodeURIComponent(roomId)}/policy`,
    { signal },
  );
  return data.policy ?? { active: false };
}
