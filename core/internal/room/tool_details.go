package room

import (
	"sync"

	"tomo.dev/core/internal/model"
)

const maxToolDetailEntries = 512

// Ephemeral in-memory ring cache of redacted tool inspection previews (unified
// diffs, commands, command/error outputs). Kept strictly out of TurnTrace so
// persisted state.json / room shards remain compact and free of raw tool IO.
var toolDetails = struct {
	mu    sync.RWMutex
	order []string
	items map[string]model.ToolDetail
}{
	items: map[string]model.ToolDetail{},
}

func toolDetailKey(roomID, msgID, toolID string) string {
	return roomID + "\x00" + msgID + "\x00" + toolID
}

func recordToolDetail(roomID, msgID, toolID string, next *model.ToolDetail) {
	if next == nil || roomID == "" || msgID == "" || toolID == "" {
		return
	}
	if next.Summary == "" && next.Diff == "" && next.Output == "" {
		return
	}
	key := toolDetailKey(roomID, msgID, toolID)
	toolDetails.mu.Lock()
	defer toolDetails.mu.Unlock()
	cur, exists := toolDetails.items[key]
	if next.Kind != "" && cur.Kind == "" {
		cur.Kind = next.Kind
	}
	if next.Summary != "" {
		cur.Summary = next.Summary
	}
	if next.Diff != "" {
		cur.Diff = next.Diff
	}
	if next.Output != "" {
		cur.Output = next.Output
	}
	if !exists {
		if len(toolDetails.order) >= maxToolDetailEntries {
			evict := toolDetails.order[0]
			toolDetails.order = toolDetails.order[1:]
			delete(toolDetails.items, evict)
		}
		toolDetails.order = append(toolDetails.order, key)
	}
	toolDetails.items[key] = cur
}

// ToolDetail looks up the in-memory redacted preview for one tool call.
func (s *Service) ToolDetail(roomID, msgID, toolID string) (model.ToolDetail, bool) {
	if roomID == "" || msgID == "" || toolID == "" {
		return model.ToolDetail{}, false
	}
	toolDetails.mu.RLock()
	defer toolDetails.mu.RUnlock()
	d, ok := toolDetails.items[toolDetailKey(roomID, msgID, toolID)]
	return d, ok
}
