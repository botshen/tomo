// Package observer implements Tomo's side notes. A note is a private UI
// suggestion, never a message, a run, a permission request or an agent tool.
package observer

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	DefaultEvery = 5
	MaxEvery     = 50
	remember     = 200
	dedupeWindow = 30 * 24 * time.Hour
)

type Card struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Detail   string `json:"detail"`
	SourceID string `json:"source_id"`
	Quote    string `json:"quote"`
	Author   string `json:"author"`
}

type Feedback struct {
	Known      int `json:"known"`
	Understood int `json:"understood"`
	Irrelevant int `json:"not_relevant"`
	Unhelpful  int `json:"not_helpful"`
	Dismissed  int `json:"dismissed"`
	Discussed  int `json:"discussed"`
}

// Only local fingerprints are shared between rooms. The observer is never
// given topic names, past cards or a reader profile from a different chat.
type Seen struct {
	Key      string    `json:"key"`
	Evidence string    `json:"evidence,omitempty"`
	At       time.Time `json:"at"`
}

type Record struct {
	Turns     int    `json:"turns,omitempty"`
	InputID   string `json:"input_id,omitempty"`
	LastCheck string `json:"last_check,omitempty"`
	Card      *Card  `json:"card,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Reader    string `json:"reader,omitempty"`
}

type Store struct {
	Disabled bool               `json:"disabled,omitempty"`
	Every    int                `json:"every,omitempty"`
	Records  map[string]*Record `json:"records,omitempty"`
	Seen     []Seen             `json:"seen,omitempty"`
	Known    []string           `json:"known,omitempty"`
	Feedback Feedback           `json:"feedback"`
}

func (s *Store) Frequency() int {
	if s.Every < 1 || s.Every > MaxEvery {
		return DefaultEvery
	}
	return s.Every
}

func (s *Store) Record(room string) *Record {
	if s.Records == nil {
		s.Records = make(map[string]*Record)
	}
	if s.Records[room] == nil {
		s.Records[room] = &Record{}
	}
	return s.Records[room]
}

func (r *Record) Clear() {
	r.Card, r.Topic, r.Reader = nil, "", ""
}

func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TopicKey(s string) string {
	key := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
	if key == "" {
		return ""
	}
	return Fingerprint(key)
}

// A fresh observer can name the same problem differently or quote a
// different part of the same message. Keep one note per source message in
// the recent window. Only the topic can be muted across conversations.
func evidenceKey(source string) string {
	if source == "" {
		return ""
	}
	return Fingerprint("message:" + source)
}

func (s *Store) Suppressed(key, source string, now time.Time) bool {
	evidence := evidenceKey(source)
	return key == "" || slices.Contains(s.Known, key) || slices.ContainsFunc(s.Seen, func(item Seen) bool {
		return (item.Key == key || evidence != "" && item.Evidence == evidence) && now.Sub(item.At) < dedupeWindow
	})
}

// Mark only source rows already present in this reader's sample. Never send a
// list of topics or any past note text to a different member or provider.
func (s *Store) MarkRecentSources(lines []Line, now time.Time) {
	if len(s.Seen) == 0 {
		return
	}
	recent := make(map[string]bool, len(s.Seen))
	for _, item := range s.Seen {
		if item.Evidence != "" && now.Sub(item.At) < dedupeWindow {
			recent[item.Evidence] = true
		}
	}
	for i := range lines {
		lines[i].Flagged = recent[evidenceKey(lines[i].ID)]
	}
}

func (s *Store) MarkShown(key, source string, now time.Time) {
	s.Seen = slices.DeleteFunc(s.Seen, func(item Seen) bool {
		return item.Key == key || now.Sub(item.At) >= dedupeWindow
	})
	s.Seen = append(s.Seen, Seen{Key: key, Evidence: evidenceKey(source), At: now})
	if len(s.Seen) > remember {
		s.Seen = slices.Clone(s.Seen[len(s.Seen)-remember:])
	}
}

// Rate always refers to a specific visible card. An old window cannot
// dismiss, discuss or permanently suppress the card that replaced it.
func (s *Store) Rate(r *Record, id, action string) bool {
	if r == nil || r.Card == nil || id == "" || id != r.Card.ID {
		return false
	}
	switch action {
	case "known", "notrelevant":
		if action == "known" {
			s.Feedback.Known++
		} else {
			s.Feedback.Irrelevant++
		}
		if r.Topic != "" && !slices.Contains(s.Known, r.Topic) {
			s.Known = append(s.Known, r.Topic)
			if len(s.Known) > remember {
				s.Known = slices.Clone(s.Known[len(s.Known)-remember:])
			}
		}
	case "understood":
		s.Feedback.Understood++
	case "nothelpful":
		s.Feedback.Unhelpful++
		// The idea may be useful in different words.
		s.Seen = slices.DeleteFunc(s.Seen, func(item Seen) bool { return item.Key == r.Topic })
	case "chat":
		s.Feedback.Discussed++
	case "dismiss":
		s.Feedback.Dismissed++
	default:
		return false
	}
	if action != "nothelpful" && r.Topic != "" {
		s.MarkShown(r.Topic, r.Card.SourceID, time.Now())
	}
	r.Clear()
	return true
}

// A side note never goes through Submit: no messages, run IDs, tool grants,
// visible "working" state, turn budget, or implicit change of addressee.
type State struct {
	Enabled  bool     `json:"enabled"`
	Every    int      `json:"every"`
	Turns    int      `json:"turns"`
	Feedback Feedback `json:"feedback"`
	Card     *Card    `json:"card,omitempty"`
	Busy     string   `json:"busy,omitempty"`
	Notice   string   `json:"notice,omitempty"`
}

type Command struct {
	Action string `json:"action"`
	CardID string `json:"card_id,omitempty"`
	Every  int    `json:"every,omitempty"`
}
