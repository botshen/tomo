export type EngineKind = "codex" | "agy" | "pi" | "claude" | "openai" | "ollama" | "demo";
export type RoomKind = "group" | "direct" | "subthread";

export interface CLIStatus {
  engine: EngineKind;
  label: string;
  binary: string;
  path?: string;
  available: boolean;
}

export interface OpenAIEndpoint {
  id: string;
  name: string;
  base_url: string;
  api_key: string;
  models: string[];
}

export interface LocalConfig {
  locale?: "zh" | "en";
  openai_endpoints?: OpenAIEndpoint[];
}

export interface AgentProfile {
  id: string;
  name: string;
  engine: EngineKind;
  endpoint_id?: string;
  model: string;
  effort?: string;
  soul?: string;
  avatar_color: string;
  avatar_glyph: string;
  created_at?: string;
  updated_at?: string;
}

export interface CatalogItem {
  id: string;
  name: string;
  alias: string;
  engine: EngineKind;
  engine_label: string;
  endpoint_id?: string;
  model: string;
  subtitle: string;
  efforts?: string[];
  default_effort?: string;
  avatar_color: string;
  avatar_glyph: string;
  available: boolean;
}

export interface Member {
  id: string;
  agent_id?: string;
  alias: string;
  engine: EngineKind;
  endpoint_id?: string;
  model: string;
  effort?: string;
  soul?: string;
  avatar_color: string;
  avatar_glyph: string;
  is_steward: boolean;
}

export interface MemberPatch {
  alias?: string;
  soul?: string;
  effort?: string;
  avatar_color?: string;
  avatar_glyph?: string;
  engine?: EngineKind;
  endpoint_id?: string;
  model?: string;
  is_steward?: boolean;
}

export interface Room {
  id: string;
  kind: RoomKind;
  parent_id?: string;
  owner_member_id?: string;
  title: string;
  members: Member[];
  steward_id?: string;
  handoff_budget: number;
  work_dir?: string;
  status: string; // "idle" | "working" | "done" | "error"
  last_preview?: string;
  updated_at: string;
}

export type MessageStatus = "waiting" | "streaming" | "done" | "error";

export interface Message {
  id: string;
  room_id: string;
  author_kind: "user" | "bot" | "system" | "subthread";
  member_id?: string;
  author_name: string;
  avatar_color?: string;
  avatar_glyph?: string;
  is_steward?: boolean;
  engine?: EngineKind;
  model?: string;
  stage?: string;
  thinking?: string;
  content: string;
  status: MessageStatus;
  error?: string;
  elapsed_ms?: number;
  completion_tokens?: number;
  tps?: number;
  subthread_id?: string;
  subthread_title?: string;
  subthread_status?: string;
  created_at: string;
}
