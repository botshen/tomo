package model

import "time"

// Stored with the message. Never store raw tool arguments, command output,
// credentials, request bodies or URL paths in this record.
type TurnTrace struct {
	Requests []RequestTrace `json:"requests,omitempty"`
	Tools    []ToolRecord   `json:"tools,omitempty"`
	Thoughts []ThoughtSpan  `json:"thoughts,omitempty"`
	Plan     []PlanStep     `json:"plan,omitempty"`
	Dropped  int            `json:"dropped,omitempty"`
}

// ThoughtSpan slices Message.Thinking by UTF-16 code-unit offsets so the UI
// can interleave reasoning passes and tool calls in chronological order without
// duplicating thinking text in storage.
type ThoughtSpan struct {
	Start     int       `json:"start"`
	End       int       `json:"end"`
	AfterTool int       `json:"after_tool"`
	Started   time.Time `json:"started"`
}

type PlanStep struct {
	Label  string `json:"label"`
	Status string `json:"status"` // "pending" | "in_progress" | "completed"
}

type RequestTrace struct {
	Attempt   int        `json:"attempt"`
	Round     int        `json:"round"`
	Started   time.Time  `json:"started"`
	Engine    EngineKind `json:"engine"`
	Model     string     `json:"model,omitempty"`
	Gateway   string     `json:"gateway,omitempty"`
	Phase     string     `json:"phase"`
	Status    int        `json:"status,omitempty"`
	SentMS    *int64     `json:"sent_ms,omitempty"`
	HeadersMS *int64     `json:"headers_ms,omitempty"`
	FirstMS   *int64     `json:"first_ms,omitempty"`
	ElapsedMS *int64     `json:"elapsed_ms,omitempty"`
	Issue     string     `json:"issue,omitempty"`
}
type ToolRecord struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Target      string    `json:"target,omitempty"`
	Lines       string    `json:"lines,omitempty"`
	Added       int       `json:"added,omitempty"`
	Removed     int       `json:"removed,omitempty"`
	HasDetail   bool      `json:"has_detail,omitempty"`
	State       string    `json:"state"`
	Started     time.Time `json:"started"`
	ElapsedMS   *int64    `json:"elapsed_ms,omitempty"`
	ResultBytes *int      `json:"result_bytes,omitempty"`
	ExitCode    *int      `json:"exit_code,omitempty"`
}

// ToolDetail holds redacted, bounded inspection previews (unified diff,
// command text, command/error output) kept strictly in memory and served on
// demand when the user clicks a tool row — never persisted into TurnTrace.
type ToolDetail struct {
	Kind    string `json:"kind,omitempty"`    // "diff" | "command" | "search" | "read" | "other"
	Summary string `json:"summary,omitempty"` // command line, search query, or path
	Diff    string `json:"diff,omitempty"`    // compact unified diff lines (- / +)
	Output  string `json:"output,omitempty"`  // redacted command/error output tail
}
