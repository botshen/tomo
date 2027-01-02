package model

import "time"

// EngineKind identifies the runtime backend behind an agent or model.
type EngineKind string

const (
	EngineCodex       EngineKind = "codex"
	EngineAntigravity EngineKind = "agy"
	EngineACP         EngineKind = "acp"
	EnginePi          EngineKind = "pi"
	EngineClaude      EngineKind = "claude"
	EngineOpenAI      EngineKind = "openai"
	EngineOllama      EngineKind = "ollama"
	EngineDemo        EngineKind = "demo" // used strictly in unit tests
)

// RoomKind preserves the wire format of earlier clients. It never determines who may speak or delegate.
type RoomKind string

const (
	RoomKindGroup     RoomKind = "group"
	RoomKindDirect    RoomKind = "direct"
	RoomKindSubthread RoomKind = "subthread"
)

// OpenAIEndpoint stores a user-configured OpenAI-compatible provider locally.
type OpenAIEndpoint struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"base_url"`
	APIKey  string   `json:"api_key"`
	Models  []string `json:"models"`
	// Harness: "" = auto (Pi for workspace turns when installed), "pi", "chat".
	Harness string `json:"harness,omitempty"`
}

// LocalConfig holds user-local daemon preferences (stored under ~/.tomo/config.json).
type LocalConfig struct {
	Locale          string           `json:"locale,omitempty"` // "zh" | "en"
	OpenAIEndpoints []OpenAIEndpoint `json:"openai_endpoints,omitempty"`
}

// AgentProfile is a user-created reusable Bot in the user's personal roster (~/.tomo/agents.json).
// Tomo ships with zero built-in agents; users create each Bot and invite it into any room.
type AgentProfile struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Engine      EngineKind `json:"engine"`
	EndpointID  string     `json:"endpoint_id,omitempty"`
	Model       string     `json:"model"`
	Effort      string     `json:"effort,omitempty"` // "" | "low" | "medium" | "high" | "xhigh"
	Soul        string     `json:"soul,omitempty"`
	AvatarColor string     `json:"avatar_color"`
	AvatarGlyph string     `json:"avatar_glyph"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CatalogItem describes a real model discovered from local CLIs or configured OpenAI endpoints.
type CatalogItem struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Alias         string     `json:"alias"`
	Engine        EngineKind `json:"engine"`
	EngineLabel   string     `json:"engine_label"`
	EndpointID    string     `json:"endpoint_id,omitempty"`
	Model         string     `json:"model"`
	Subtitle      string     `json:"subtitle"`
	Efforts       []string   `json:"efforts,omitempty"`
	DefaultEffort string     `json:"default_effort,omitempty"`
	AvatarColor   string     `json:"avatar_color"`
	AvatarGlyph   string     `json:"avatar_glyph"`
	Available     bool       `json:"available"`
}

// Member represents a Bot participant inside a Tomo room (instantiated from an AgentProfile).
type Member struct {
	ID          string     `json:"id"`
	AgentID     string     `json:"agent_id,omitempty"`
	Alias       string     `json:"alias"`
	Engine      EngineKind `json:"engine"`
	EndpointID  string     `json:"endpoint_id,omitempty"`
	Model       string     `json:"model"`
	Effort      string     `json:"effort,omitempty"`
	Soul        string     `json:"soul,omitempty"`
	AvatarColor string     `json:"avatar_color"`
	AvatarGlyph string     `json:"avatar_glyph"`
	IsSteward   bool       `json:"is_steward"`
}

// Room is an independent conversation. ParentID records where it started.
// The caller of a particular assignment is tracked by Run, not by the room.
// StewardID is only an optional default recipient for unaddressed messages.
type Room struct {
	ID            string   `json:"id"`
	Kind          RoomKind `json:"kind"`
	ParentID      string   `json:"parent_id,omitempty"`
	OwnerMemberID string   `json:"owner_member_id,omitempty"`
	Title         string   `json:"title"`
	Members       []Member `json:"members"`
	StewardID     string   `json:"steward_id,omitempty"`
	// The latest single human address, independent of completion order
	// and of the configured fallback. Background assignments cannot claim it.
	FollowMemberID string       `json:"follow_member_id,omitempty"`
	FollowRunID    string       `json:"follow_run_id,omitempty"`
	Temporary      bool         `json:"temporary,omitempty"`
	LinkedRoomIDs  []string     `json:"linked_room_ids,omitempty"`
	BudgetProfile  string       `json:"budget_profile,omitempty"`
	HandoffBudget  int          `json:"handoff_budget"`
	CodexWrite     bool         `json:"codex_write,omitempty"` // legacy display flag, never authorizes changes
	CodexSandbox   string       `json:"codex_sandbox,omitempty"`
	WorkDir        string       `json:"work_dir,omitempty"`
	Status         string       `json:"status"` // "idle" | "working" | "done" | "error"
	ActiveRuns     []RunSummary `json:"active_runs,omitempty"`
	LastRunID      string       `json:"last_run_id,omitempty"`
	Resolution     string       `json:"resolution,omitempty"`
	ContextMode    string       `json:"context_mode,omitempty"`
	ContextCount   int          `json:"context_count,omitempty"`
	ContextCutoff  string       `json:"context_cutoff,omitempty"`
	Delegated      bool         `json:"delegated,omitempty"`
	ProjectAccess  bool         `json:"project_access,omitempty"` // local user approved this directory
	DangerMode     bool         `json:"danger_mode,omitempty"`
	SharedTools    bool         `json:"shared_tools,omitempty"` // effective policy, derived by the service
	CopyGrant      string       `json:"copy_grant,omitempty"`   // session-only permission on the caller
	CopyBase       string       `json:"copy_base,omitempty"`    // immutable revision of an isolated coding room
	CopyReady      bool         `json:"copy_ready,omitempty"`
	TeamMode       string       `json:"team_mode,omitempty"`
	LastPreview    string       `json:"last_preview,omitempty"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// MessageStatus tracks the lifecycle of a room message.
type MessageStatus string

const (
	StatusCancelled MessageStatus = "cancelled"
	StatusWaiting   MessageStatus = "waiting"
	StatusStreaming MessageStatus = "streaming"
	StatusDone      MessageStatus = "done"
	StatusError     MessageStatus = "error"
)

// Attachment is a reference to an immutable local snapshot. Original paths,
// inline payloads and model-only context never belong in history or SSE.
type Attachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// DeliveryTarget records who received a group message at send time. A run
// can later hand off to a differently named member.
type DeliveryTarget struct {
	RunID string `json:"run_id"`
	Alias string `json:"alias"`
}

// Message is a single user, bot, system, or live sub-thread card inside a room.
type Message struct {
	ObserverScope    string            `json:"observer_scope,omitempty"`
	ID               string            `json:"id"`
	RoomID           string            `json:"room_id"`
	AuthorKind       string            `json:"author_kind"` // "user" | "bot" | "system" | "subthread"
	MemberID         string            `json:"member_id,omitempty"`
	AuthorName       string            `json:"author_name"`
	AvatarColor      string            `json:"avatar_color,omitempty"`
	AvatarGlyph      string            `json:"avatar_glyph,omitempty"`
	IsSteward        bool              `json:"is_steward,omitempty"`
	Engine           EngineKind        `json:"engine,omitempty"`
	Model            string            `json:"model,omitempty"`
	Stage            string            `json:"stage,omitempty"`
	Progress         string            `json:"progress,omitempty"`
	Thinking         string            `json:"thinking,omitempty"`
	Content          string            `json:"content"`
	Attachments      []Attachment      `json:"attachments,omitempty"`
	Status           MessageStatus     `json:"status"`
	Error            string            `json:"error,omitempty"`
	ElapsedMS        int64             `json:"elapsed_ms,omitempty"`
	Trace            *TurnTrace        `json:"trace,omitempty"`
	Usage            *ModelUsage       `json:"usage,omitempty"`
	CompletionTokens int               `json:"completion_tokens,omitempty"`
	TPS              float64           `json:"tps,omitempty"`
	LiveTPS          float64           `json:"live_tps,omitempty"`
	LiveAtMS         int64             `json:"live_at_ms,omitempty"`
	RunID            string            `json:"run_id,omitempty"`
	Step             int               `json:"step,omitempty"`
	SourceMessageID  string            `json:"source_message_id,omitempty"`
	ReplyMessageID   string            `json:"reply_message_id,omitempty"`
	SourceRoomID     string            `json:"source_room_id,omitempty"`
	PeerQuestion     bool              `json:"peer_question,omitempty"`
	InReplyTo        string            `json:"in_reply_to,omitempty"`
	AnsweredBy       string            `json:"answered_by,omitempty"`
	MachineAnswered  bool              `json:"machine_answered,omitempty"`
	CallerAlias      string            `json:"caller_alias,omitempty"`
	SourceRunID      string            `json:"source_run_id,omitempty"`
	Deliveries       map[string]string `json:"deliveries,omitempty"`
	DeliveryTargets  []DeliveryTarget  `json:"delivery_targets,omitempty"`
	Delivery         string            `json:"delivery,omitempty"`
	SubthreadID      string            `json:"subthread_id,omitempty"`
	SubthreadTitle   string            `json:"subthread_title,omitempty"`
	TaskActivity     string            `json:"task_activity,omitempty"`
	TaskActivityAt   *time.Time        `json:"task_activity_at,omitempty"`
	TaskStartedAt    *time.Time        `json:"task_started_at,omitempty"`
	TaskToolCalls    int               `json:"task_tool_calls,omitempty"`
	TaskOverview     string            `json:"task_overview,omitempty"`
	TaskPhase        string            `json:"task_phase,omitempty"`
	TaskRound        int               `json:"task_round,omitempty"`
	TaskForwarded    bool              `json:"task_forwarded,omitempty"`
	TaskVerdict      string            `json:"task_verdict,omitempty"`
	TaskIssue        string            `json:"task_issue,omitempty"`
	TaskNoAnswer     bool              `json:"task_no_answer,omitempty"`
	TaskResolution   string            `json:"task_resolution,omitempty"`
	PriorAlias       string            `json:"prior_alias,omitempty"`
	TaskRetryOf      string            `json:"task_retry_of,omitempty"`
	TaskRecoveries   int               `json:"task_recoveries,omitempty"`
	SubthreadStatus  string            `json:"subthread_status,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
}

// StreamEvent is broadcast over SSE whenever a room or message updates.
type StreamEvent struct {
	OutputTPS     float64              `json:"output_tps,omitempty"`
	OutputAtMS    int64                `json:"output_at_ms,omitempty"`
	ObserverRooms []string             `json:"observer_rooms,omitempty"`
	MessageID     string               `json:"message_id,omitempty"`
	Storage       string               `json:"storage,omitempty"`
	RoomIDs       []string             `json:"room_ids,omitempty"`
	TerminalID    string               `json:"terminal_id,omitempty"`
	Histories     map[string][]Message `json:"histories,omitempty"`
	View          string               `json:"view,omitempty"`
	Type          string               `json:"type"` // "snapshot" | "message_upsert" | "room_updated"
	Rooms         []Room               `json:"rooms,omitempty"`
	Messages      []Message            `json:"messages,omitempty"`
	RoomID        string               `json:"room_id"`
	Message       *Message             `json:"message,omitempty"`
	Room          *Room                `json:"room,omitempty"`
}
