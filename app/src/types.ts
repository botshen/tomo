export type EngineKind = "codex" | "agy" | "acp" | "pi" | "claude" | "openai" | "ollama" | "demo";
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
  /** "" = auto (Pi for workspace turns when installed), "pi", "chat" */
  harness?: "" | "pi" | "chat";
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

export type CodexSandbox = "read-only" | "workspace-write" | "full";

export interface Room {
  id: string;
  kind: RoomKind;
  parent_id?: string;
  owner_member_id?: string;
  title: string;
  members: Member[];
  steward_id?: string;
  follow_member_id?: string;
  follow_run_id?: string;
  temporary?: boolean;
  linked_room_ids?: string[];
  handoff_budget: number;
  budget_profile?: BudgetProfile;
  work_dir?: string;
  copy_grant?: string;
  copy_base?: string;
  copy_ready?: boolean;
  codex_write?: boolean;
  codex_sandbox?: CodexSandbox;
  status: string;
  team_mode?: TeamMode;
  active_runs?: RunSummary[];
  last_run_id?: string;
  resolution?: Resolution;
  context_mode?: ContextMode;
  context_count?: number;
  context_cutoff?: string;
  delegated?: boolean;
  project_access?: boolean;
  danger_mode?: boolean;
  shared_tools?: boolean;
  last_preview?: string;
  updated_at: string;
}

export type MessageStatus = "waiting" | "streaming" | "done" | "error" | "cancelled";

export interface Attachment {
  id: string;
  name: string;
  size: number;
  type: string;
  width?: number;
  height?: number;
}

export interface Message {
  trace?: import("./ui/toolTrail").TurnTrace;
  id: string;
  room_id: string;
  attachments?: Attachment[];
  author_kind: "user" | "bot" | "system" | "subthread" | "relay";
  run_id?: string;
  source_room_id?: string;
  source_run_id?: string;
  caller_alias?: string;
  source_message_id?: string;
  reply_message_id?: string;
  peer_question?: boolean;
  in_reply_to?: string;
  answered_by?: string;
  machine_answered?: boolean;
  delivery_targets?: { run_id: string; alias: string }[];
  deliveries?: Record<string, "queued" | "delivered" | "steered" | "restarted" | "cancelled">;
  delivery?: "queued" | "delivered" | "steered" | "restarted" | "cancelled" | "partial";
  step?: number;
  member_id?: string;
  author_name: string;
  avatar_color?: string;
  avatar_glyph?: string;
  is_steward?: boolean;
  engine?: EngineKind;
  model?: string;
  stage?: string;
  progress?: string;
  thinking?: string;
  content: string;
  status: MessageStatus;
  error?: string;
  elapsed_ms?: number;
  completion_tokens?: number;
  live_tps?: number;
  live_at_ms?: number;
  usage?: {
    conditions?: {
      access: "danger" | "shared" | "project" | "readonly" | "copy";
      terminal: "off" | "ask" | "on";
      tools: string[];
    };
    prompt_bytes?: number;
    input_tokens?: number;
    output_tokens?: number;
    reasoning_tokens?: number;
    generation_tps?: number;
    generation_source?: "provider" | "stream";
    generation_samples?: number;
    generation_requests?: number;
    cache_read_tokens?: number;
    cache_write_tokens?: number;
    context_used?: number;
    first_text_ms?: number;
    first_output_ms?: number;
    tool_calls?: number;
    compactions?: number;
  };
  tps?: number;
  task_activity?: string;
  task_activity_at?: string;
  task_started_at?: string;
  task_tool_calls?: number;
  task_overview?: string;
  task_phase?: "review" | "revision";
  task_round?: number;
  task_forwarded?: boolean;
  task_verdict?: Verdict;
  task_issue?: string;
  task_no_answer?: boolean;
  task_resolution?: Resolution | "unresolved";
  task_recoveries?: number;
  task_retry_of?: string;
  // Derived for display from later cards in this same chat.
  replacement_status?: string;
  prior_alias?: string;
  subthread_id?: string;
  subthread_title?: string;
  subthread_status?: string;
  created_at: string;
}
export type TeamMode = "invited" | "roster" | "off";
export type ContextMode = "empty" | "relevant" | "snapshot" | "selected";
export type RunStatus = "queued" | "running" | "waiting_children" | "waiting_input" |
  "waiting_approval" | "waiting_dependencies" | "done" | "stopping" | "error" | "cancelled" | "interrupted";

export type Verdict = "pass" | "revise" | "blocked";
export type Resolution = "recovering" | "recovered";
export interface RunEvent {
  at: string;
  step: number;
  alias: string;
  kind: string;
  detail?: string;
}

export interface RunSummary {
  analysis_only?: boolean;
  host_outcome?: "done" | "failed" | "needs_verification" | "cancelled";
  tokens_used?: number;
  elapsed_ms?: number;
  budget_paused?: boolean;
  budget_choice?: string;
  budget_profile?: BudgetProfile;
  budget_reason?: string;
  progress?: string;
  activity?: string;
  activity_seq?: number;
  activity_at?: string;
  phase?: "review" | "revision";
  round?: number;
  next_phase_id?: string;
  verdict?: Verdict;
  issue?: string;
  recoveries?: number;
  prior_alias?: string;
  transfers?: number;
  id: string;
  root_id: string;
  caller_room_id?: string;
  caller_alias?: string;
  parent_id?: string;
  room_id: string;
  member_id: string;
  alias: string;
  status: RunStatus;
  title: string;
  step: number;
  pending?: number;
  question?: string;
  awaiting_peer?: string;
  peer_label?: string;
  waiting_since?: string;
  remaining?: number;
  total?: number;
  job_count?: number;
  approval_count?: number;
  auto_resume: boolean;
}

export interface Outcome {
  member_id?: string;
  resolution?: Resolution;
  recovered?: number;
  recovering?: number;
  id: string;
  room_id: string;
  message_id?: string;
  alias: string;
  title: string;
  status: RunStatus;
  finished_at: string;
  preview: string;
  tasks: number;
  jobs: number;
  failures: number;
  declined: number;
}

export type BudgetProfile = "daily" | "coding" | "deep";

export interface RunRecord extends RunSummary {
  resolution?: Resolution;
  failures?: number;
  events?: RunEvent[];
  checkpoint?: { summary: string; next?: string; step: number; at: string };
  evidence?: { path?: string; line?: number; contains?: string; job_id?: string }[];
  proof_head?: string;
  proof_sum?: string;
  proof_stale?: boolean;
  finding?: string;
  subject_id?: string;
  retry_of?: string;
  replaced_by?: string;
  resumed_from?: string;
  follows_id?: string;
  unanswered?: string;
  goal: string;
  children?: string[];
  jobs?: {id:string; title:string; status:"running"|"done"|"error"|"cancelled"|"interrupted"|"waiting_approval"|"declined";exit_code:number}[];
  dependencies?: string[];
  depth: number;
  review?: boolean;
  used?: number;
  budget: number;
  input_tokens?: number;
  output_tokens?: number;
  cache_read_tokens?: number;
  cache_write_tokens?: number;
  estimated_usd?: number;
  cost_limit_usd?: number;
  unpriced?: boolean;
  token_limit?: number;
  duration_limit_ms?: number;
  result?: string;
  error?: string;
  created_at: string;
  updated_at: string;
}

export type RunListItem = Pick<RunRecord,
  "id" | "root_id" | "alias" | "title" | "status" | "created_at" | "resolution" | "failures">;

export interface ContextReference {
  room_id: string;
  message_id: string;
  author: string;
  kind: string;
  text: string;
  truncated?: boolean;
}
