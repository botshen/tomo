package model

import "time"

// EngineKind identifies the runtime backend behind a bot member.
type EngineKind string

const (
	EngineDemo        EngineKind = "demo"
	EngineCodex       EngineKind = "codex"
	EngineClaude      EngineKind = "claude"
	EnginePi          EngineKind = "pi"
	EngineAntigravity EngineKind = "agy"
	EngineOpenAI      EngineKind = "openai"
	EngineOllama      EngineKind = "ollama"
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

// CatalogItem describes an invitable bot/model grouped by engine.
type CatalogItem struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Alias       string     `json:"alias"`
	Engine      EngineKind `json:"engine"`
	EngineLabel string     `json:"engine_label"`
	EndpointID  string     `json:"endpoint_id,omitempty"`
	Model       string     `json:"model"`
	Subtitle    string     `json:"subtitle"`
	AvatarColor string     `json:"avatar_color"`
	AvatarGlyph string     `json:"avatar_glyph"`
	Available   bool       `json:"available"`
}

// Member represents a bot participant inside a Tomo session.
type Member struct {
	ID          string     `json:"id"`
	Alias       string     `json:"alias"`
	Engine      EngineKind `json:"engine"`
	EndpointID  string     `json:"endpoint_id,omitempty"`
	Model       string     `json:"model"`
	Soul        string     `json:"soul,omitempty"`
	AvatarColor string     `json:"avatar_color"`
	AvatarGlyph string     `json:"avatar_glyph"`
	IsSteward   bool       `json:"is_steward"`
}

// Room is Tomo's unified session primitive:
// - Direct chat: ParentID == "" and 1 member
// - Group chat:  ParentID == "" and Steward + members
// - Sub-thread:  ParentID != "" (an independent direct session owned by one Agent, spawned from a parent room)
type Room struct {
	ID            string    `json:"id"`
	Kind          RoomKind  `json:"kind"`
	ParentID      string    `json:"parent_id,omitempty"`
	OwnerMemberID string    `json:"owner_member_id,omitempty"`
	Title         string    `json:"title"`
	Members       []Member  `json:"members"`
	StewardID     string    `json:"steward_id,omitempty"`
	HandoffBudget int       `json:"handoff_budget"` // 0 = unlimited, -1 = manual @ only, >0 = N turns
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
