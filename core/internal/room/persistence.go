package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tomo.dev/core/internal/localfile"
	"tomo.dev/core/internal/model"
)

const (
	currentStorageVersion = 3
	runBucketCount        = 32
	blobThinkingThreshold = 4096
)

// stateStore abstracts durable room/message/run persistence so a future
// backend can replace the sharded JSON store without changing Service.
type stateStore interface {
	Load() (ps *persistedState, migrated bool, err error)
	CommitBatch(batch *saveBatch) error
}

type roomShard struct {
	RoomID   string             `json:"room_id"`
	Messages []model.Message    `json:"messages"`
	Blobs    map[string]blobRef `json:"blobs,omitempty"`
}

type runBucketShard struct {
	Bucket int                   `json:"bucket"`
	Runs   map[string]*model.Run `json:"runs"`
}

type blobRef struct {
	File        string `json:"file,omitempty"`
	HasThinking bool   `json:"has_thinking,omitempty"`
	HasTrace    bool   `json:"has_trace,omitempty"`
}

type messageBlob struct {
	MessageID string           `json:"message_id"`
	Thinking  string           `json:"thinking,omitempty"`
	Trace     *model.TurnTrace `json:"trace,omitempty"`
}

// dirtyState tracks monotonic sequence-numbered mutations under Service.mu so
// incremental saves freeze only changed rooms and run buckets.
type dirtyState struct {
	seq          uint64
	metaSeq      uint64
	rooms        map[string]uint64
	runBuckets   map[int]uint64
	deletedRooms map[string]uint64
	knownRooms   map[string]int
	knownRuns    int
	needsFull    bool
}

func newDirtyState() dirtyState {
	return dirtyState{
		rooms:        make(map[string]uint64),
		runBuckets:   make(map[int]uint64),
		deletedRooms: make(map[string]uint64),
		knownRooms:   make(map[string]int),
	}
}

func runBucketFor(runID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(runID))
	return int(h.Sum32() % runBucketCount)
}

func runBucketKey(bucket int) string {
	return fmt.Sprintf("%02d", bucket)
}

type shardedFileStore struct {
	dir                 string
	generation          uint64
	committedRoomShards map[string]string
	committedRunBuckets map[string]string
	roomBlobs           map[string]map[string]bool
	committedBlobs      map[string]bool
}

func newShardedFileStore(dir string) *shardedFileStore {
	return &shardedFileStore{
		dir:                 dir,
		committedRoomShards: make(map[string]string),
		committedRunBuckets: make(map[string]string),
		roomBlobs:           make(map[string]map[string]bool),
		committedBlobs:      make(map[string]bool),
	}
}

func safeShardName(id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\:`+"\x00") {
		return "", fmt.Errorf("invalid shard id %q", id)
	}
	return id + ".json", nil
}

func safeFileName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`+"\x00") || !strings.HasSuffix(name, ".json") {
		return fmt.Errorf("invalid shard filename %q", name)
	}
	return nil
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
func (st *shardedFileStore) runsDir() string  { return filepath.Join(st.dir, "runs") }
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
	if ps.StorageVersion < 2 {
		if ps.Rooms == nil && ps.Messages == nil {
			return nil, false, errors.New("empty state")
		}
		// One-time safety backup before migrating a legacy monolithic snapshot.
		if len(ps.Messages) > 0 || len(ps.Runs) > 0 {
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
	if ps.Runs == nil {
		ps.Runs = make(map[string]*model.Run)
	}

	if ps.StorageVersion == 2 {
		// One-time safety backup before migrating v2 sharded rooms to v3 manifest+run-buckets.
		bak := filepath.Join(st.dir, "state.json.pre-v3.bak")
		if _, statErr := os.Stat(bak); errors.Is(statErr, os.ErrNotExist) {
			_ = os.WriteFile(bak, raw, 0o600)
		}
		if err := st.loadV2Rooms(&ps); err != nil {
			return nil, false, err
		}
		return &ps, true, nil
	}

	if ps.StorageVersion != currentStorageVersion {
		return nil, false, fmt.Errorf("unsupported storage version %d", ps.StorageVersion)
	}

	st.generation = ps.Generation
	for _, r := range ps.Rooms {
		fname, ok := ps.RoomShards[r.ID]
		if !ok || fname == "" {
			if _, exists := ps.Messages[r.ID]; !exists {
				ps.Messages[r.ID] = nil
			}
			continue
		}
		if err := safeFileName(fname); err != nil {
			return nil, false, err
		}
		shardRaw, err := os.ReadFile(filepath.Join(st.roomsDir(), fname))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, fmt.Errorf("missing room shard %s", fname)
			}
			return nil, false, err
		}
		var shard roomShard
		if err := json.Unmarshal(shardRaw, &shard); err != nil {
			return nil, false, err
		}
		blobSet, err := st.rehydrateBlobs(&shard)
		if err != nil {
			return nil, false, err
		}
		ps.Messages[r.ID] = shard.Messages
		st.committedRoomShards[r.ID] = fname
		if len(blobSet) > 0 {
			st.roomBlobs[r.ID] = blobSet
		}
	}

	for bucketKey, fname := range ps.RunBuckets {
		if err := safeFileName(fname); err != nil {
			return nil, false, err
		}
		bucketRaw, err := os.ReadFile(filepath.Join(st.runsDir(), fname))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, fmt.Errorf("missing run bucket %s", fname)
			}
			return nil, false, err
		}
		var shard runBucketShard
		if err := json.Unmarshal(bucketRaw, &shard); err != nil {
			return nil, false, err
		}
		for id, run := range shard.Runs {
			if run != nil {
				ps.Runs[id] = run
			}
		}
		st.committedRunBuckets[bucketKey] = fname
	}
	return &ps, false, nil
}

func (st *shardedFileStore) loadV2Rooms(ps *persistedState) error {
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
			return err
		}
		var shard roomShard
		if err := json.Unmarshal(shardRaw, &shard); err != nil {
			return err
		}
		if _, err := st.rehydrateBlobs(&shard); err != nil {
			return err
		}
		ps.Messages[r.ID] = shard.Messages
	}
	return nil
}

func (st *shardedFileStore) rehydrateBlobs(shard *roomShard) (map[string]bool, error) {
	if len(shard.Blobs) == 0 {
		return nil, nil
	}
	blobSet := make(map[string]bool, len(shard.Blobs))
	for i := range shard.Messages {
		m := &shard.Messages[i]
		ref, ok := shard.Blobs[m.ID]
		if !ok {
			continue
		}
		blobName := ref.File
		if blobName == "" {
			var err error
			blobName, err = safeShardName(m.ID)
			if err != nil {
				return nil, fmt.Errorf("invalid blob reference for message %q: %w", m.ID, err)
			}
		} else if err := safeFileName(blobName); err != nil {
			return nil, err
		}
		blobRaw, err := os.ReadFile(filepath.Join(st.blobsDir(), blobName))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("missing message blob %s", blobName)
			}
			return nil, err
		}
		var blob messageBlob
		if err := json.Unmarshal(blobRaw, &blob); err != nil {
			return nil, err
		}
		if ref.HasThinking && m.Thinking == "" {
			m.Thinking = blob.Thinking
		}
		if ref.HasTrace && m.Trace == nil {
			m.Trace = blob.Trace
		}
		blobSet[blobName] = true
		st.committedBlobs[blobName] = true
	}
	return blobSet, nil
}

// CommitBatch writes immutable versioned blobs, room shards, and run buckets,
// syncs directories, and atomically publishes state.json last so crashes never
// observe mixed-generation shards. Superseded files are only removed after the
// manifest commit succeeds.
func (st *shardedFileStore) CommitBatch(batch *saveBatch) error {
	if batch == nil || batch.Index == nil {
		return nil
	}
	metrics := batch.Metrics
	// Always consume a fresh monotonic generation before writing any shard
	// files so a failed attempt's retry never overwrites files from an earlier
	// or already-published generation.
	st.generation++
	gen := st.generation
	activeRooms := make(map[string]bool, len(batch.Index.Rooms))
	for _, r := range batch.Index.Rooms {
		activeRooms[r.ID] = true
	}

	var nextRoomShards map[string]string
	var nextRunBuckets map[string]string
	var nextRoomBlobs map[string]map[string]bool
	if batch.FullSync {
		nextRoomShards = make(map[string]string, len(batch.DirtyRooms))
		nextRunBuckets = make(map[string]string, len(batch.DirtyBuckets))
		nextRoomBlobs = make(map[string]map[string]bool, len(batch.DirtyRooms))
	} else {
		nextRoomShards = maps.Clone(st.committedRoomShards)
		nextRunBuckets = maps.Clone(st.committedRunBuckets)
		nextRoomBlobs = make(map[string]map[string]bool, len(st.roomBlobs)+len(batch.DirtyRooms))
		for rid, set := range st.roomBlobs {
			nextRoomBlobs[rid] = set
		}
	}

	for id := range batch.DeletedRooms {
		delete(nextRoomShards, id)
		delete(nextRoomBlobs, id)
	}
	for id := range nextRoomShards {
		if !activeRooms[id] {
			delete(nextRoomShards, id)
			delete(nextRoomBlobs, id)
		}
	}

	newlyCommittedBlobs := make(map[string]bool)
	touchedBlobs := false
	touchedRooms := false
	touchedRuns := false

	// 1. Write dirty room shards and immutable content-addressed blobs.
	for roomID, msgs := range batch.DirtyRooms {
		if !activeRooms[roomID] {
			continue
		}
		if _, err := safeShardName(roomID); err != nil {
			continue
		}
		shard := roomShard{
			RoomID:   roomID,
			Messages: make([]model.Message, len(msgs)),
		}
		var roomBlobSet map[string]bool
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
				if metrics != nil {
					metrics.HashCalls.Add(1)
				}
				h := hashJSON(blob)
				if len(h) > 16 {
					h = h[:16]
				}
				if _, bErr := safeShardName(m.ID); bErr == nil && h != "" {
					blobFile := fmt.Sprintf("%s.%s.json", m.ID, h)
					ref.File = blobFile
					if shard.Blobs == nil {
						shard.Blobs = make(map[string]blobRef)
					}
					shard.Blobs[m.ID] = ref
					if roomBlobSet == nil {
						roomBlobSet = make(map[string]bool)
					}
					roomBlobSet[blobFile] = true
					if !st.committedBlobs[blobFile] && !newlyCommittedBlobs[blobFile] {
						n, err := localfile.WriteJSONMeasured(st.blobsDir(), blobFile, blob, "")
						if err != nil {
							return err
						}
						touchedBlobs = true
						newlyCommittedBlobs[blobFile] = true
						if metrics != nil {
							metrics.BlobWrites.Add(1)
							metrics.FsyncCalls.Add(1)
							metrics.BytesWritten.Add(n)
						}
					}
				}
			}
			shard.Messages[i] = m
		}
		shardFile := fmt.Sprintf("%s.%d.json", roomID, gen)
		n, err := localfile.WriteJSONMeasured(st.roomsDir(), shardFile, shard, "")
		if err != nil {
			return err
		}
		touchedRooms = true
		nextRoomShards[roomID] = shardFile
		if len(roomBlobSet) > 0 {
			nextRoomBlobs[roomID] = roomBlobSet
		} else {
			delete(nextRoomBlobs, roomID)
		}
		if metrics != nil {
			metrics.RoomWrites.Add(1)
			metrics.FsyncCalls.Add(1)
			metrics.BytesWritten.Add(n)
		}
	}

	// 2. Write dirty run buckets into immutable versioned files.
	for bucket, runs := range batch.DirtyBuckets {
		bKey := runBucketKey(bucket)
		if len(runs) == 0 {
			delete(nextRunBuckets, bKey)
			continue
		}
		bucketFile := fmt.Sprintf("bucket-%s.%d.json", bKey, gen)
		payload := runBucketShard{Bucket: bucket, Runs: runs}
		n, err := localfile.WriteJSONMeasured(st.runsDir(), bucketFile, payload, "")
		if err != nil {
			return err
		}
		touchedRuns = true
		nextRunBuckets[bKey] = bucketFile
		if metrics != nil {
			metrics.RunBucketWrites.Add(1)
			metrics.FsyncCalls.Add(1)
			metrics.BytesWritten.Add(n)
		}
	}

	// 3. Sync touched shard directories before publishing manifest.
	if touchedBlobs {
		if err := localfile.SyncDir(st.blobsDir()); err != nil {
			return err
		}
	}
	if touchedRooms {
		if err := localfile.SyncDir(st.roomsDir()); err != nil {
			return err
		}
	}
	if touchedRuns {
		if err := localfile.SyncDir(st.runsDir()); err != nil {
			return err
		}
	}

	// 4. Atomically publish slim v3 manifest last. Once Rename succeeds, the
	// new generation is durably committed on disk and must never be rolled back.
	slim := *batch.Index
	slim.StorageVersion = currentStorageVersion
	slim.Generation = gen
	slim.Messages = nil
	slim.Runs = nil
	slim.RoomShards = nextRoomShards
	slim.RunBuckets = nextRunBuckets
	n, err := localfile.WriteJSONMeasured(st.dir, "state.json", slim, "")
	if err != nil {
		return err
	}
	if metrics != nil {
		metrics.IndexWrites.Add(1)
		metrics.FsyncCalls.Add(1)
		metrics.BytesWritten.Add(n)
	}

	// 5. Commit point passed: update committed manifest state immediately,
	// flush parent directory best-effort, and remove superseded files.
	oldRoomShards := st.committedRoomShards
	oldRunBuckets := st.committedRunBuckets
	st.committedRoomShards = nextRoomShards
	st.committedRunBuckets = nextRunBuckets
	st.roomBlobs = nextRoomBlobs
	for bf := range newlyCommittedBlobs {
		st.committedBlobs[bf] = true
	}
	_ = localfile.SyncDir(st.dir)

	for id, oldFile := range oldRoomShards {
		if nextRoomShards[id] != oldFile {
			_ = os.Remove(filepath.Join(st.roomsDir(), oldFile))
		}
	}
	for bKey, oldFile := range oldRunBuckets {
		if nextRunBuckets[bKey] != oldFile {
			_ = os.Remove(filepath.Join(st.runsDir(), oldFile))
		}
	}

	activeBlobs := make(map[string]bool)
	for _, set := range st.roomBlobs {
		for bf := range set {
			activeBlobs[bf] = true
		}
	}
	for bf := range st.committedBlobs {
		if !activeBlobs[bf] {
			_ = os.Remove(filepath.Join(st.blobsDir(), bf))
			delete(st.committedBlobs, bf)
		}
	}

	// Sweep any legacy/orphan files after full sync or room deletions.
	if batch.FullSync || len(batch.DeletedRooms) > 0 {
		st.sweepOrphans(activeBlobs)
	}
	return nil
}

func (st *shardedFileStore) sweepOrphans(activeBlobs map[string]bool) {
	activeRoomFiles := make(map[string]bool, len(st.committedRoomShards))
	for _, f := range st.committedRoomShards {
		activeRoomFiles[f] = true
	}
	if entries, err := os.ReadDir(st.roomsDir()); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") && !activeRoomFiles[entry.Name()] {
				_ = os.Remove(filepath.Join(st.roomsDir(), entry.Name()))
			}
		}
	}
	activeRunFiles := make(map[string]bool, len(st.committedRunBuckets))
	for _, f := range st.committedRunBuckets {
		activeRunFiles[f] = true
	}
	if entries, err := os.ReadDir(st.runsDir()); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") && !activeRunFiles[entry.Name()] {
				_ = os.Remove(filepath.Join(st.runsDir(), entry.Name()))
			}
		}
	}
	if entries, err := os.ReadDir(st.blobsDir()); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") && !activeBlobs[entry.Name()] {
				_ = os.Remove(filepath.Join(st.blobsDir(), entry.Name()))
			}
		}
	}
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

func (s *Service) ensureWriterLocked() *snapshotWriter {
	if s.stateDir == "" {
		return nil
	}
	if s.store == nil {
		s.store = newShardedFileStore(s.stateDir)
	}
	if s.writer == nil {
		s.writer = newSnapshotWriter(s.store, s.handleAsyncWriteResult)
	}
	return s.writer
}

// handleAsyncWriteResult avoids acquiring Service.mu on the common success path
// when no storage issue is active, and spawns a bounded one-shot update only on
// state transitions so writer never blocks on Service.mu and no idle goroutines leak.
func (s *Service) handleAsyncWriteResult(res writeResult) {
	if res.Err == nil && !s.issueActive.Load() {
		return
	}
	go func() {
		s.mu.Lock()
		if !s.closing {
			s.applyWriteResultLocked(res)
		}
		s.mu.Unlock()
	}()
}

func (s *Service) applyWriteResultLocked(res writeResult) {
	if s.storageIssue == "unreadable" {
		return
	}
	if res.Seq < s.storageIssueSeq {
		return // Never let a stale earlier success clear a newer failure.
	}
	s.storageIssueSeq = res.Seq
	next := ""
	if res.Err != nil {
		next = "pending"
	}
	s.issueActive.Store(next != "")
	if next != s.storageIssue {
		s.storageIssue = next
		s.broadcastLocked(model.StreamEvent{Type: "storage_changed", Storage: next})
	}
}

func (s *Service) indexRunLocked(r *model.Run) {
	if r == nil || r.ID == "" {
		return
	}
	b := runBucketFor(r.ID)
	if s.runBuckets[b] == nil {
		s.runBuckets[b] = make(map[string]*model.Run)
	}
	s.runBuckets[b][r.ID] = r
}

func (s *Service) rebuildRunBucketsLocked() {
	for i := range s.runBuckets {
		s.runBuckets[i] = nil
	}
	for _, r := range s.runs {
		s.indexRunLocked(r)
	}
	s.dirty.knownRuns = len(s.runs)
}

func (s *Service) markRoomDirtyLocked(roomID string) {
	if roomID == "" {
		return
	}
	s.dirty.seq++
	s.dirty.rooms[roomID] = s.dirty.seq
	delete(s.dirty.deletedRooms, roomID)
}

func (s *Service) markRoomDeletedLocked(roomID string) {
	if roomID == "" {
		return
	}
	s.dirty.seq++
	delete(s.dirty.rooms, roomID)
	delete(s.dirty.knownRooms, roomID)
	s.dirty.deletedRooms[roomID] = s.dirty.seq
}

func (s *Service) markRunDirtyLocked(runID string) {
	if runID == "" {
		return
	}
	if r := s.runs[runID]; r != nil {
		s.indexRunLocked(r)
	} else {
		b := runBucketFor(runID)
		delete(s.runBuckets[b], runID)
	}
	s.dirty.seq++
	s.dirty.runBuckets[runBucketFor(runID)] = s.dirty.seq
}

func (s *Service) markMetaDirtyLocked() {
	s.dirty.seq++
	s.dirty.metaSeq = s.dirty.seq
}

func (s *Service) markAllDirtyLocked() {
	s.dirty.needsFull = true
	s.dirty.seq++
	s.dirty.metaSeq = s.dirty.seq
	for id := range s.rooms {
		s.dirty.rooms[id] = s.dirty.seq
	}
	s.rebuildRunBucketsLocked()
	for b := 0; b < runBucketCount; b++ {
		if len(s.runBuckets[b]) > 0 {
			s.dirty.runBuckets[b] = s.dirty.seq
		}
	}
}

// reconcileUnmarkedLocked catches direct map mutations (e.g. unit tests poking
// s.rooms/s.messages/s.runs directly) in O(rooms) with zero hashing.
func (s *Service) reconcileUnmarkedLocked() {
	for id := range s.rooms {
		prevLen, known := s.dirty.knownRooms[id]
		curLen := len(s.messages[id])
		if !known || prevLen != curLen {
			s.dirty.seq++
			s.dirty.rooms[id] = s.dirty.seq
			delete(s.dirty.deletedRooms, id)
		}
	}
	for id := range s.dirty.knownRooms {
		if _, ok := s.rooms[id]; !ok {
			s.dirty.seq++
			delete(s.dirty.rooms, id)
			s.dirty.deletedRooms[id] = s.dirty.seq
		}
	}
	if len(s.runs) != s.dirty.knownRuns {
		s.rebuildRunBucketsLocked()
		s.dirty.seq++
		for b := 0; b < runBucketCount; b++ {
			s.dirty.runBuckets[b] = s.dirty.seq
		}
	}
}

func (s *Service) buildFrozenIndexLocked() *persistedState {
	danger := s.dangerMode
	ps := &persistedState{
		StorageVersion:      currentStorageVersion,
		DangerMode:          &danger,
		Observer:            cloneObserverStore(s.observations),
		ConversationVersion: 1,
		ProjectAccess:       maps.Clone(s.projectAccess),
		Waiters:             cloneWaiters(s.checkpointsLocked()),
		Rooms:               make([]model.Room, 0, len(s.rooms)),
		References:          cloneReferences(s.references),
	}
	for _, r := range s.rooms {
		rc := cloneRoom(r)
		rc.CopyGrant = ""
		rc.DangerMode = false
		rc.ProjectAccess, rc.SharedTools = false, false
		ps.Rooms = append(ps.Rooms, rc)
	}
	slices.SortFunc(ps.Rooms, func(a, b model.Room) int { return strings.Compare(a.ID, b.ID) })
	return ps
}

func (s *Service) freezeBatchLocked(barrier, forceFull bool) *saveBatch {
	start := time.Now()
	full := forceFull || s.dirty.needsFull
	if full {
		s.markAllDirtyLocked()
	} else {
		s.reconcileUnmarkedLocked()
	}
	s.dirty.seq++
	seq := s.dirty.seq

	batch := &saveBatch{
		Seq:          seq,
		Index:        s.buildFrozenIndexLocked(),
		DirtyRooms:   make(map[string][]model.Message, len(s.dirty.rooms)),
		DirtyBuckets: make(map[int]map[string]*model.Run, len(s.dirty.runBuckets)),
		DeletedRooms: maps.Clone(s.dirty.deletedRooms),
		FullSync:     full,
		Barrier:      barrier,
		Metrics:      s.persistMetrics,
	}

	for rid := range s.dirty.rooms {
		if _, ok := s.rooms[rid]; !ok {
			continue
		}
		batch.DirtyRooms[rid] = cloneMessages(s.messages[rid])
		s.dirty.knownRooms[rid] = len(s.messages[rid])
	}
	for rid := range s.dirty.deletedRooms {
		delete(s.dirty.knownRooms, rid)
	}
	for b := range s.dirty.runBuckets {
		bucketRuns := s.runBuckets[b]
		cloned := make(map[string]*model.Run, len(bucketRuns))
		for id := range bucketRuns {
			if liveRun, ok := s.runs[id]; ok && liveRun != nil {
				cloned[id] = cloneRunDeep(liveRun)
			}
		}
		batch.DirtyBuckets[b] = cloned
	}

	clear(s.dirty.rooms)
	clear(s.dirty.runBuckets)
	clear(s.dirty.deletedRooms)
	s.dirty.needsFull = false
	s.dirty.knownRuns = len(s.runs)

	if s.persistMetrics != nil {
		s.persistMetrics.SaveCalls.Add(1)
		s.persistMetrics.FreezeNanos.Add(time.Since(start).Nanoseconds())
	}
	return batch
}

// RetrySave persists the current snapshot without reissuing a message, tool
// call or turn. Unreadable source data must not be replaced by an empty state.
// Waits for disk durability outside Service.mu so concurrent readers/writers
// are never blocked on disk I/O.
func (s *Service) RetrySave() bool {
	s.mu.Lock()
	if s.closing || s.stateDir == "" || s.storageIssue == "unreadable" {
		ok := s.storageIssue == ""
		s.mu.Unlock()
		return ok
	}
	if s.storageIssue != "pending" {
		s.mu.Unlock()
		return s.storageIssue == ""
	}
	w := s.ensureWriterLocked()
	batch := s.freezeBatchLocked(true, true)
	w.Submit(batch)
	s.mu.Unlock()

	err := w.Flush(context.Background(), batch.Seq)

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closing {
		s.applyWriteResultLocked(writeResult{Seq: batch.Seq, Err: err})
	}
	return s.storageIssue == ""
}

// saveHotLocked submits a coalesced async snapshot off Service.mu for
// high-frequency progress/run/message mutations.
func (s *Service) saveHotLocked() {
	if s.closing || s.stateDir == "" || s.storageIssue == "unreadable" {
		return
	}
	w := s.ensureWriterLocked()
	batch := s.freezeBatchLocked(false, false)
	w.Submit(batch)
}

// saveLocked executes a synchronous durability barrier for structural,
// security, revocation, approval, and recovery state transitions. Because
// snapshotWriter never acquires Service.mu, waiting on Flush cannot deadlock.
func (s *Service) saveLocked() {
	if s.closing || s.stateDir == "" || s.storageIssue == "unreadable" {
		return
	}
	err := s.writeSnapshotLocked()
	s.applyWriteResultLocked(writeResult{Seq: s.dirty.seq, Err: err})
}

func (s *Service) writeSnapshotLocked() error {
	if s.storageIssue == "unreadable" {
		return os.ErrPermission
	}
	if s.closing {
		return context.Canceled
	}
	if s.stateDir == "" {
		return nil
	}
	w := s.ensureWriterLocked()
	batch := s.freezeBatchLocked(true, false)
	w.Submit(batch)
	return w.Flush(context.Background(), batch.Seq)
}

// Shutdown is called after the daemon stops accepting requests. Save a single
// consistent cut *before* cancellation. A running step is interrupted on load,
// a human decision stays pending, and no cancellation callback can reschedule
// another provider or replace the snapshot with a user-initiated stop.
func (s *Service) Shutdown(ctx context.Context) {
	_ = s.ShutdownWithError(ctx)
}

// ShutdownWithError freezes the final snapshot under Service.mu, cancels active
// work, and drains the out-of-lock writer before returning any persistence error.
func (s *Service) ShutdownWithError(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var (
		w        *snapshotWriter
		finalSeq uint64
	)
	s.mu.Lock()
	if !s.closing {
		if s.stateDir != "" && s.storageIssue != "unreadable" {
			w = s.ensureWriterLocked()
			batch := s.freezeBatchLocked(true, false)
			finalSeq = batch.Seq
			w.Submit(batch)
		}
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

	var flushErr error
	if w != nil {
		if finalSeq > 0 {
			flushErr = w.Flush(ctx, finalSeq)
		}
		if closeErr := w.Close(ctx); flushErr == nil && closeErr != nil {
			flushErr = closeErr
		}
	}

	s.terminals.Shutdown(ctx)
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		if flushErr == nil {
			flushErr = ctx.Err()
		}
	case <-done:
	}
	return flushErr
}
