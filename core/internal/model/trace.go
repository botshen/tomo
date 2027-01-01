package model

import "time"

// Stored with the message. Never store raw tool arguments, command output,
// credentials, request bodies or URL paths in this record.
type TurnTrace struct {
	Requests []RequestTrace `json:"requests,omitempty"`
	Tools    []ToolRecord   `json:"tools,omitempty"`
	Dropped  int            `json:"dropped,omitempty"`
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
	State       string    `json:"state"`
	Started     time.Time `json:"started"`
	ElapsedMS   *int64    `json:"elapsed_ms,omitempty"`
	ResultBytes *int      `json:"result_bytes,omitempty"`
	ExitCode    *int      `json:"exit_code,omitempty"`
}
