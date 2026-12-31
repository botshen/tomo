package model

import "time"

// EngineKind identifies the runtime backend behind an agent or model.
type EngineKind string

const (
	EngineCodex       EngineKind = "codex"
	EngineAntigravity EngineKind = "agy"
	EnginePi          EngineKind = "pi"
	EngineClaude      EngineKind = "claude"
	EngineOpenAI      EngineKind = "openai"
	EngineOllama      EngineKind = "ollama"
	EngineDemo        EngineKind = "demo" // used strictly in unit tests
)

// RoomKind distinguishes top-level chats from child sub-threads spawned under a parent room.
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

// Room is Tomo's unified session primitive:
// - Direct chat: ParentID == "" and 1 member
// - Group chat:  ParentID == "" and Steward + members
// - Sub-thread:  ParentID != "" (independent direct session owned by one Agent)
type Room struct {
	ID            string    `json:"id"`
	Kind          RoomKind  `json:"kind"`
	ParentID      string    `json:"parent_id,omitempty"`
	OwnerMemberID string    `json:"owner_member_id,omitempty"`
	Title         string    `json:"title"`
	Members       []Member  `json:"members"`
	StewardID     string    `json:"steward_id,omitempty"`
	HandoffBudget int       `json:"handoff_budget"`
	WorkDir       string    `json:"work_dir,omitempty"`
	Status        string    `json:"status"` // "idle" | "working" | "done" | "error"
	LastPreview   string    `json:"last_preview,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// MessageStatus tracks the lifecycle of a room message.
type MessageStatus string

const (
	StatusWaiting   MessageStatus = "waiting"
	StatusStreaming MessageStatus = "streaming"
	StatusDone      MessageStatus = "done"
	StatusError     MessageStatus = "error"
)

// Message is a single user, bot, system, or live sub-thread card inside a room.
type Message struct {
	ID               string        `json:"id"`
	RoomID           string        `json:"room_id"`
	AuthorKind       string        `json:"author_kind"` // "user" | "bot" | "system" | "subthread"
	MemberID         string        `json:"member_id,omitempty"`
	AuthorName       string        `json:"author_name"`
	AvatarColor      string        `json:"avatar_color,omitempty"`
	AvatarGlyph      string        `json:"avatar_glyph,omitempty"`
	IsSteward        bool          `json:"is_steward,omitempty"`
	Engine           EngineKind    `json:"engine,omitempty"`
	Model            string        `json:"model,omitempty"`
	Stage            string        `json:"stage,omitempty"`
	Thinking         string        `json:"thinking,omitempty"`
	Content          string        `json:"content"`
	Status           MessageStatus `json:"status"`
	Error            string        `json:"error,omitempty"`
	ElapsedMS        int64         `json:"elapsed_ms,omitempty"`
	CompletionTokens int           `json:"completion_tokens,omitempty"`
	TPS              float64       `json:"tps,omitempty"`
	SubthreadID      string        `json:"subthread_id,omitempty"`
	SubthreadTitle   string        `json:"subthread_title,omitempty"`
	SubthreadStatus  string        `json:"subthread_status,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
}

// StreamEvent is broadcast over SSE whenever a room or message updates.
type StreamEvent struct {
	Type    string   `json:"type"` // "message_upsert" | "room_updated"
	RoomID  string   `json:"room_id"`
	Message *Message `json:"message,omitempty"`
	Room    *Room    `json:"room,omitempty"`
}
