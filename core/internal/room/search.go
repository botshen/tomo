package room

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tomo.dev/core/internal/model"
)

// A match contains only visible text and enough information to navigate back.
// Terminal buffers, prompt instructions, progress and reasoning are not searched.
type SearchHit struct {
	RoomID    string    `json:"room_id"`
	MessageID string    `json:"message_id"`
	RoomTitle string    `json:"room_title"`
	Author    string    `json:"author"`
	Excerpt   string    `json:"excerpt"`
	CreatedAt time.Time `json:"created_at"`
}

func searchable(m model.Message) bool {
	return m.Status == model.StatusDone && (m.AuthorKind == "bot" || m.AuthorKind == "user" || m.AuthorKind == "relay") &&
		m.Delivery != "queued" && m.Delivery != "cancelled" && m.Content != ""
}

func (s *Service) Search(ctx context.Context, roomID, query string, limit int) ([]SearchHit, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	n := utf8.RuneCountInString(q)
	if n == 0 || n > 120 || limit < 0 || limit > 100 {
		return nil, ErrInvalid
	}
	if limit == 0 {
		limit = 20
	}
	// Copy only immutable display fields while holding the read lock. A lengthy
	// Unicode search must not stall streaming replies or user interventions.
	s.mu.RLock()
	if _, ok := s.rooms[roomID]; roomID != "" && !ok {
		s.mu.RUnlock()
		return nil, ErrRoomNotFound
	}
	var candidates []SearchHit
	for id, rm := range s.rooms {
		if roomID != "" && id != roomID {
			continue
		}
		for _, m := range s.messages[id] {
			if searchable(m) {
				candidates = append(candidates, SearchHit{RoomID: id, MessageID: m.ID, RoomTitle: rm.Title, Author: m.AuthorName, Excerpt: m.Content, CreatedAt: m.CreatedAt})
			}
		}
	}
	s.mu.RUnlock()
	hits := make([]SearchHit, 0, limit)
	for _, c := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		folded := strings.ToLower(c.Excerpt)
		idx := strings.Index(folded, q)
		if idx < 0 {
			continue
		}
		at, _ := slices.BinarySearchFunc(hits, c, func(a, b SearchHit) int {
			if t := b.CreatedAt.Compare(a.CreatedAt); t != 0 {
				return t
			}
			return strings.Compare(b.MessageID, a.MessageID)
		})
		if at >= limit {
			continue
		}
		// A lower-case rune may have a different UTF-8 byte length.
		start := utf8.RuneCountInString(folded[:idx])
		text := []rune(c.Excerpt)
		left, right := max(0, start-24), min(len(text), start+n+48)
		c.Excerpt = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, string(text[left:right]))
		if left > 0 {
			c.Excerpt = "…" + c.Excerpt
		}
		if right < len(text) {
			c.Excerpt += "…"
		}
		hits = slices.Insert(hits, at, c)
		if len(hits) > limit {
			hits = hits[:limit]
		}
	}
	return hits, nil
}
