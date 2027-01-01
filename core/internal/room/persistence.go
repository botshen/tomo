package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tomo.dev/core/internal/localfile"
	"tomo.dev/core/internal/model"
)

const (
	currentStorageVersion = 2
	blobThinkingThreshold = 4096
)

// stateStore abstracts durable room/message persistence so a future backend
// (such as SQLite) can replace the sharded JSON store without changing Service.
type stateStore interface {
	Load() (ps *persistedState, migrated bool, err error)
	Save(index *persistedState, messages map[string][]model.Message) error
}

type roomShard struct {
	RoomID   string             `json:"room_id"`
	Messages []model.Message    `json:"messages"`
	Blobs    map[string]blobRef `json:"blobs,omitempty"`
}

type blobRef struct {
	HasThinking bool `json:"has_thinking,omitempty"`
	HasTrace    bool `json:"has_trace,omitempty"`
}

type messageBlob struct {
	MessageID string           `json:"message_id"`
	Thinking  string           `json:"thinking,omitempty"`
	Trace     *model.TurnTrace `json:"trace,omitempty"`
}

type shardedFileStore struct {
	dir        string
	roomHashes map[string]string
	blobHashes map[string]string
}

func newShardedFileStore(dir string) *shardedFileStore {
	return &shardedFileStore{
		dir:        dir,
		roomHashes: make(map[string]string),
		blobHashes: make(map[string]string),
	}
}

func safeShardName(id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\:`+"\x00") {
		return "", fmt.Errorf("invalid shard id %q", id)
	}
	return id + ".json", nil
}

func hashJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (st *shardedFileStore) roomsDir() string { return filepath.Join(st.dir, "rooms") }
func (st *shardedFileStore) blobsDir() string { return filepath.Join(st.dir, "blobs") }

func (st *shardedFileStore) Load() (*persistedState, bool, error) {
	raw, err := os.ReadFile(filepath.Join(st.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, os.ErrNotExist
	}
	if err != nil {
		return nil, false, err
	}
	var ps persistedState
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, false, err
	}
	if ps.StorageVersion < currentStorageVersion {
		if ps.Rooms == nil && ps.Messages == nil {
			return nil, false, errors.New("empty state")
		}
		// One-time safety backup before migrating a legacy monolithic snapshot.
		if len(ps.Messages) > 0 {
			bak := filepath.Join(st.dir, "state.json.pre-shard.bak")
			if _, statErr := os.Stat(bak); errors.Is(statErr, os.ErrNotExist) {
				_ = os.WriteFile(bak, raw, 0o600)
			}
			return &ps, true, nil
		}
		return &ps, false, nil
	}
	if ps.Rooms == nil {
		return nil, false, errors.New("missing rooms in sharded index")
	}
	if ps.Messages == nil {
		ps.Messages = make(map[string][]model.Message, len(ps.Rooms))
	}
	for _, r := range ps.Rooms {
		name, err := safeShardName(r.ID)
		if err != nil {
			continue
		}
		shardRaw, err := os.ReadFile(filepath.Join(st.roomsDir(), name))
		if errors.Is(err, os.ErrNotExist) {
			if _, exists := ps.Messages[r.ID]; !exists {
				ps.Messages[r.ID] = nil
			}
			continue
		}
		if err != nil {
			return nil, false, err
		}
		var shard roomShard
		if err := json.Unmarshal(shardRaw, &shard); err != nil {
			return nil, false, err
		}
		if len(shard.Blobs) > 0 {
			for i := range shard.Messages {
				m := &shard.Messages[i]
				ref, ok := shard.Blobs[m.ID]
				if !ok {
					continue
				}
				blobName, err := safeShardName(m.ID)
				if err != nil {
					continue
				}
				blobRaw, err := os.ReadFile(filepath.Join(st.blobsDir(), blobName))
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					return nil, false, err
				}
				var blob messageBlob
				if err := json.Unmarshal(blobRaw, &blob); err != nil {
					return nil, false, err
				}
				if ref.HasThinking && m.Thinking == "" {
					m.Thinking = blob.Thinking
				}
				if ref.HasTrace && m.Trace == nil {
					m.Trace = blob.Trace
				}
				st.blobHashes[m.ID] = hashJSON(blob)
			}
		}
		ps.Messages[r.ID] = shard.Messages
		st.roomHashes[r.ID] = hashJSON(shard.Messages)
	}
	return &ps, false, nil
}

func (st *shardedFileStore) Save(index *persistedState, messages map[string][]model.Message) error {
	pendingRoomHashes := make(map[string]string, len(messages))
	pendingBlobHashes := make(map[string]string)
	activeRooms := make(map[string]bool, len(index.Rooms))
	for _, r := range index.Rooms {
		activeRooms[r.ID] = true
	}

	for roomID, msgs := range messages {
		if !activeRooms[roomID] && len(msgs) == 0 {
			continue
		}
		roomHash := hashJSON(msgs)
		if st.roomHashes[roomID] == roomHash {
			// Verify the shard file still exists on disk before skipping.
			if name, err := safeShardName(roomID); err == nil {
				if _, statErr := os.Stat(filepath.Join(st.roomsDir(), name)); statErr == nil {
					continue
				}
			}
		}
		name, err := safeShardName(roomID)
		if err != nil {
			continue
		}
		shard := roomShard{
			RoomID:   roomID,
			Messages: make([]model.Message, len(msgs)),
		}
		for i, m := range msgs {
			needsThinkingBlob := len(m.Thinking) > blobThinkingThreshold
			needsTraceBlob := m.Trace != nil
			if needsThinkingBlob || needsTraceBlob {
				blob := messageBlob{MessageID: m.ID}
				ref := blobRef{}
				if needsThinkingBlob {
					blob.Thinking = m.Thinking
					m.Thinking = ""
					ref.HasThinking = true
				}
				if needsTraceBlob {
					blob.Trace = m.Trace
					m.Trace = nil
					ref.HasTrace = true
				}
				if shard.Blobs == nil {
					shard.Blobs = make(map[string]blobRef)
				}
				shard.Blobs[m.ID] = ref
				blobHash := hashJSON(blob)
				if st.blobHashes[m.ID] != blobHash {
					blobName, bErr := safeShardName(m.ID)
					if bErr == nil {
						if err := localfile.WriteJSON(st.blobsDir(), blobName, blob, ""); err != nil {
							return err
						}
						pendingBlobHashes[m.ID] = blobHash
					}
				}
			}
			shard.Messages[i] = m
		}
		if err := localfile.WriteJSON(st.roomsDir(), name, shard, ""); err != nil {
			return err
		}
		pendingRoomHashes[roomID] = roomHash
	}

	// Write slim sharded index last so a failed index write preserves prior state.
	slim := *index
	slim.StorageVersion = currentStorageVersion
	slim.Messages = nil
	if err := localfile.WriteJSON(st.dir, "state.json", slim, ""); err != nil {
		return err
	}

	for id, h := range pendingRoomHashes {
		st.roomHashes[id] = h
	}
	for id, h := range pendingBlobHashes {
		st.blobHashes[id] = h
	}
	// Clean up shard files for rooms that no longer exist.
	for id := range st.roomHashes {
		if !activeRooms[id] {
			if name, err := safeShardName(id); err == nil {
				_ = os.Remove(filepath.Join(st.roomsDir(), name))
			}
			delete(st.roomHashes, id)
		}
	}
	return nil
}

// StorageIssue never includes file paths, chat content, or OS diagnostics.
func (s *Service) StorageIssue() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.storageIssue
}

// Workload includes turns waiting for another agent or human input. A managed
// update never cancels these, even if a checkpoint could restore some of them.
func (s *Service) Workload() (tasks, checks, terminals int, storage string) {
	s.mu.RLock()
	tasks, checks, storage = len(s.live), len(s.checks), s.storageIssue
	s.mu.RUnlock()
	for _, t := range s.terminals.List("") {
		if !t.Ended {
			terminals++
		}
	}
	return
}

// RetrySave persists the current snapshot without reissuing a message, tool
// call or turn. Unreadable source data must not be replaced by an empty state.
func (s *Service) RetrySave() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageIssue == "pending" {
		s.saveLocked()
	}
	return s.storageIssue == ""
}

func (s *Service) saveLocked() {
	if s.closing || s.stateDir == "" || s.storageIssue == "unreadable" {
		return
	}
	next := ""
	if err := s.writeSnapshotLocked(); err != nil {
		next = "pending"
	}
	if next != s.storageIssue {
		s.storageIssue = next
		s.broadcastLocked(model.StreamEvent{Type: "storage_changed", Storage: next})
	}
}

func (s *Service) writeSnapshotLocked() error {
	if s.store == nil {
		s.store = newShardedFileStore(s.stateDir)
	}
	ps := persistedState{
		StorageVersion:      currentStorageVersion,
		DangerMode:          &s.dangerMode,
		Observer:            s.observations,
		ConversationVersion: 1,
		ProjectAccess:       s.projectAccess,
		Waiters:             s.checkpointsLocked(),
		Rooms:               make([]model.Room, 0, len(s.rooms)),
		Runs:                s.runs,
		References:          s.references,
	}
	for _, r := range s.rooms {
		r.CopyGrant = ""
		r.DangerMode = false
		r.ProjectAccess, r.SharedTools = false, false
		ps.Rooms = append(ps.Rooms, r)
	}
	slices.SortFunc(ps.Rooms, func(a, b model.Room) int { return strings.Compare(a.ID, b.ID) })
	return s.store.Save(&ps, s.messages)
}

// Shutdown is called after the daemon stops accepting requests. Save a single
// consistent cut *before* cancellation. A running step is interrupted on load,
// a human decision stays pending, and no cancellation callback can reschedule
// another provider or replace the snapshot with a user-initiated stop.
func (s *Service) Shutdown(ctx context.Context) {
	s.mu.Lock()
	if !s.closing {
		s.saveLocked()
		s.closing = true
		for id := range s.checks {
			s.cancelCheckLocked(id)
		}
		for _, e := range s.live {
			e.grant = ""
			if e.unwatch != nil {
				e.unwatch()
			}
			if e.cancel != nil {
				e.cancel()
			}
		}
		clear(s.live)
		clear(s.approvals)
	}
	s.mu.Unlock()
	s.terminals.Shutdown(ctx)
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	select {
	case <-ctx.Done():
	case <-done:
	}
}
