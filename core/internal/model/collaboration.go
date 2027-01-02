package model

import "time"

// A run follows one assignment, including all of its model calls, questions
// and joins. Each model call still gets its own immutable message ID.
type RunStatus string

const (
	RunQueued      RunStatus = "queued"
	RunRunning     RunStatus = "running"
	RunChildren    RunStatus = "waiting_children"
	RunBlocked     RunStatus = "waiting_dependencies"
	RunInput       RunStatus = "waiting_input"
	RunApproval    RunStatus = "waiting_approval"
	RunDone        RunStatus = "done"
	RunError       RunStatus = "error"
	RunStopping    RunStatus = "stopping"
	RunCancelled   RunStatus = "cancelled"
	RunInterrupted RunStatus = "interrupted"
)

func (s RunStatus) Terminal() bool {
	switch s {
	case RunDone, RunError, RunCancelled, RunInterrupted:
		return true
	}
	return false
}

// RunSummary is small enough for room snapshots and sidebar updates.
type RunSummary struct {
	AnalysisOnly  bool       `json:"analysis_only,omitempty"`
	HostOutcome   string     `json:"host_outcome,omitempty"`
	TokensUsed    int        `json:"tokens_used,omitempty"`
	ElapsedMS     int64      `json:"elapsed_ms,omitempty"`
	BudgetReason  string     `json:"budget_reason,omitempty"`
	BudgetChoice  string     `json:"budget_choice,omitempty"`
	BudgetProfile string     `json:"budget_profile,omitempty"`
	BudgetPaused  bool       `json:"budget_paused,omitempty"`
	Progress      string     `json:"progress,omitempty"`
	Activity      string     `json:"activity,omitempty"`
	ActivityAt    *time.Time `json:"activity_at,omitempty"`
	ActivitySeq   int        `json:"activity_seq,omitempty"`
	NextPhaseID   string     `json:"next_phase_id,omitempty"`
	Phase         string     `json:"phase,omitempty"`
	Round         int        `json:"round,omitempty"`
	Verdict       string     `json:"verdict,omitempty"`
	Issue         string     `json:"issue,omitempty"`
	Recoveries    int        `json:"recoveries,omitempty"`
	Transfers     int        `json:"transfers,omitempty"`
	PriorAlias    string     `json:"prior_alias,omitempty"`
	ID            string     `json:"id"`
	RootID        string     `json:"root_id"`
	CallerRoomID  string     `json:"caller_room_id,omitempty"`
	CallerAlias   string     `json:"caller_alias,omitempty"`
	ParentID      string     `json:"parent_id,omitempty"`
	RoomID        string     `json:"room_id"`
	MemberID      string     `json:"member_id"`
	Alias         string     `json:"alias"`
	Status        RunStatus  `json:"status"`
	Title         string     `json:"title"`
	Step          int        `json:"step"`
	AwaitingPeer  string     `json:"awaiting_peer,omitempty"`
	PeerLabel     string     `json:"peer_label,omitempty"`
	Question      string     `json:"question,omitempty"`
	WaitingSince  *time.Time `json:"waiting_since,omitempty"`
	Pending       int        `json:"pending,omitempty"`
	Remaining     int        `json:"remaining,omitempty"`
	Total         int        `json:"total,omitempty"`
	ApprovalCount int        `json:"approval_count,omitempty"`
	JobCount      int        `json:"job_count,omitempty"`
	AutoResume    bool       `json:"auto_resume"`
}

// TerminalJob intentionally retains no command or terminal text.
type TerminalJob struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"` // waiting_approval, declined, running, done, error, cancelled, interrupted
	ExitCode int    `json:"exit_code"`
}

// Activity deliberately contains only a typed public milestone, never a tool
// payload, a private thought, a provider diagnostic or a terminal transcript.
type Activity struct {
	Kind   string    `json:"kind"`
	Step   int       `json:"step"`
	Alias  string    `json:"alias"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

type Checkpoint struct {
	Summary string    `json:"summary"`
	Next    string    `json:"next,omitempty"`
	Step    int       `json:"step"`
	At      time.Time `json:"at"`
}

type Evidence struct {
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Contains string `json:"contains,omitempty"`
	JobID    string `json:"job_id,omitempty"`
}

type Run struct {
	// Derived on read. A later repair never rewrites the original status.
	Resolution string      `json:"resolution,omitempty"`
	Failures   int         `json:"failures,omitempty"`
	Events     []Activity  `json:"events,omitempty"`
	Checkpoint *Checkpoint `json:"checkpoint,omitempty"`
	Evidence   []Evidence  `json:"evidence,omitempty"`
	ProofHead  string      `json:"proof_head,omitempty"`
	ProofSum   string      `json:"proof_sum,omitempty"`
	ProofStale bool        `json:"proof_stale,omitempty"`
	Finding    string      `json:"finding,omitempty"`
	SubjectID  string      `json:"subject_id,omitempty"`
	RetryOf    string      `json:"retry_of,omitempty"`
	ReplacedBy string      `json:"replaced_by,omitempty"`
	ProjectDir string      `json:"project_dir,omitempty"`
	Fresh      bool        `json:"fresh,omitempty"`
	Fallback   string      `json:"fallback,omitempty"`
	// CorrectionIDs retain the order of the user's updates across providers.
	CorrectionIDs []string `json:"correction_ids,omitempty"`
	RunSummary
	Goal             string        `json:"goal"`
	Unanswered       string        `json:"unanswered,omitempty"`
	ExternalAction   bool          `json:"external_action,omitempty"`
	ResumedFrom      string        `json:"resumed_from,omitempty"`
	FollowsID        string        `json:"follows_id,omitempty"`
	InputID          string        `json:"input_id,omitempty"`
	MessageID        string        `json:"message_id,omitempty"`
	Children         []string      `json:"children,omitempty"`
	Jobs             []TerminalJob `json:"jobs,omitempty"`
	AwaitingMessage  string        `json:"awaiting_message,omitempty"`
	Dependencies     []string      `json:"dependencies,omitempty"`
	Review           bool          `json:"review,omitempty"`
	Depth            int           `json:"depth"`
	Used             int           `json:"used,omitempty"`
	Budget           int           `json:"budget"`
	InputTokens      int           `json:"input_tokens,omitempty"`
	OutputTokens     int           `json:"output_tokens,omitempty"`
	CacheReadTokens  int           `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int           `json:"cache_write_tokens,omitempty"`
	EstimatedUSD     float64       `json:"estimated_usd,omitempty"`
	CostLimitUSD     float64       `json:"cost_limit_usd,omitempty"`
	Unpriced         bool          `json:"unpriced,omitempty"`
	TokenLimit       int           `json:"token_limit,omitempty"`
	DurationLimitMS  int64         `json:"duration_limit_ms,omitempty"`
	Result           string        `json:"result,omitempty"`
	Error            string        `json:"error,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
	FinishedAt       *time.Time    `json:"finished_at,omitempty"`
}

// A reference freezes the text visible to the user at the point of delegation.
// No credentials, thinking, streaming content or provider-specific state.
type Reference struct {
	RoomID    string `json:"room_id"`
	MessageID string `json:"message_id"`
	Author    string `json:"author"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// A dependency names another assignment in this batch. Review starts the
// initial analysis immediately and waits for dependencies before sign-off.
type Assignment struct {
	Attachments []string `json:"attachments,omitempty"`
	ReadOnly    bool     `json:"read_only,omitempty"`
	Fallback    string   `json:"fallback,omitempty"`
	Draft       bool     `json:"draft,omitempty"`
	View        string   `json:"view,omitempty"`
	References  []string `json:"references,omitempty"`
	Cutoff      string   `json:"cutoff,omitempty"`
	Key         string   `json:"key,omitempty"`
	Member      string   `json:"member"`
	Title       string   `json:"title,omitempty"`
	Prompt      string   `json:"prompt"`
	Context     string   `json:"context,omitempty"`
	After       []string `json:"after,omitempty"`
	Review      bool     `json:"review,omitempty"`
	RoomID      string   `json:"room_id,omitempty"`
}

type Plan struct {
	View     string       `json:"view,omitempty"`
	Tasks    []Assignment `json:"tasks"`
	Continue string       `json:"continue,omitempty"`
}

type Dispatch struct {
	ContextMode  string `json:"context_mode"`
	ContextCount int    `json:"context_count"`
	RunID        string `json:"run_id"`
	RoomID       string `json:"room_id"`
	Member       string `json:"member"`
	Title        string `json:"title"`
}

// RunListItem is one row of the task inspector. Only the selected run
// needs its prompt, events, terminal jobs, evidence and full result.
type RunListItem struct {
	ID         string    `json:"id"`
	RootID     string    `json:"root_id"`
	Alias      string    `json:"alias"`
	Title      string    `json:"title"`
	Status     RunStatus `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	Failures   int       `json:"failures,omitempty"`
	Resolution string    `json:"resolution,omitempty"`
}

// Outcome is a bounded, user-visible overview of an entire finished tree.
// No job command, terminal data, model instructions, or unfinished output.
type Outcome struct {
	Resolution string    `json:"resolution,omitempty"`
	Recovered  int       `json:"recovered,omitempty"`
	Recovering int       `json:"recovering,omitempty"`
	ID         string    `json:"id"`
	RoomID     string    `json:"room_id"`
	MessageID  string    `json:"message_id,omitempty"`
	MemberID   string    `json:"member_id,omitempty"`
	Alias      string    `json:"alias"`
	Title      string    `json:"title"`
	Status     RunStatus `json:"status"`
	FinishedAt time.Time `json:"finished_at"`
	Preview    string    `json:"preview"`
	Tasks      int       `json:"tasks"`
	Jobs       int       `json:"jobs"`
	Failures   int       `json:"failures"`
	Declined   int       `json:"declined"`
}
