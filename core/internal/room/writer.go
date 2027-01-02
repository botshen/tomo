package room

import (
	"context"
	"sync"

	"tomo.dev/core/internal/model"
)

// saveBatch is an immutable deep-frozen snapshot submitted from Service.mu to
// the single out-of-lock snapshotWriter worker. Once submitted, Service never
// mutates any object reachable from saveBatch.
type saveBatch struct {
	Seq          uint64
	Index        *persistedState
	DirtyRooms   map[string][]model.Message
	DirtyBuckets map[int]map[string]*model.Run
	DeletedRooms map[string]uint64
	FullSync     bool
	Barrier      bool
	Metrics      *persistenceMetrics
}

func mergeBatches(older, newer *saveBatch) *saveBatch {
	if older == nil {
		return newer
	}
	if newer == nil {
		return older
	}
	merged := &saveBatch{
		Seq:          max(older.Seq, newer.Seq),
		Index:        newer.Index,
		DirtyRooms:   make(map[string][]model.Message, len(older.DirtyRooms)+len(newer.DirtyRooms)),
		DirtyBuckets: make(map[int]map[string]*model.Run, len(older.DirtyBuckets)+len(newer.DirtyBuckets)),
		DeletedRooms: make(map[string]uint64, len(older.DeletedRooms)+len(newer.DeletedRooms)),
		FullSync:     older.FullSync || newer.FullSync,
		Barrier:      older.Barrier || newer.Barrier,
		Metrics:      newer.Metrics,
	}
	if merged.Metrics == nil {
		merged.Metrics = older.Metrics
	}
	if merged.Index == nil {
		merged.Index = older.Index
	}
	for id, msgs := range older.DirtyRooms {
		merged.DirtyRooms[id] = msgs
	}
	for id, seq := range older.DeletedRooms {
		merged.DeletedRooms[id] = seq
	}
	for id, msgs := range newer.DirtyRooms {
		delete(merged.DeletedRooms, id)
		merged.DirtyRooms[id] = msgs
	}
	for id, seq := range newer.DeletedRooms {
		delete(merged.DirtyRooms, id)
		merged.DeletedRooms[id] = seq
	}
	for b, runs := range older.DirtyBuckets {
		merged.DirtyBuckets[b] = runs
	}
	for b, runs := range newer.DirtyBuckets {
		merged.DirtyBuckets[b] = runs
	}
	return merged
}

type writeResult struct {
	Seq uint64
	Err error
}

type batchCommitter interface {
	CommitBatch(b *saveBatch) error
}

// snapshotWriter serializes all durable persistence off Service.mu using an
// on-demand single worker goroutine (zero idle goroutines when quiescent).
// Invariant: snapshotWriter NEVER acquires Service.mu, making deadlock with
// Service callers impossible even during synchronous Flush barriers.
type snapshotWriter struct {
	committer batchCommitter
	onResult  func(writeResult)

	mu         sync.Mutex
	cond       *sync.Cond
	pending    *saveBatch
	retryReady bool
	inFlight   bool
	running    bool
	durableSeq uint64
	failedSeq  uint64
	lastErr    error
	closing    bool
}

func newSnapshotWriter(committer batchCommitter, onResult func(writeResult)) *snapshotWriter {
	w := &snapshotWriter{
		committer: committer,
		onResult:  onResult,
	}
	w.cond = sync.NewCond(&w.mu)
	return w
}

// Submit enqueues an immutable batch without ever blocking on disk I/O.
func (w *snapshotWriter) Submit(b *saveBatch) {
	if b == nil {
		return
	}
	w.mu.Lock()
	if w.closing {
		w.mu.Unlock()
		return
	}
	w.pending = mergeBatches(w.pending, b)
	w.retryReady = true
	if b.Metrics != nil && b.Seq > w.durableSeq {
		recordMaxAtomic(&b.Metrics.MaxLagSeq, int64(b.Seq-w.durableSeq))
	}
	if !w.running {
		w.running = true
		go w.drainLoop()
	}
	w.cond.Broadcast()
	w.mu.Unlock()
}

// ReplacePendingIndex replaces the pending index after a rolled-back sync
// barrier so a rolled-back policy/setting can never be written on a later retry.
func (w *snapshotWriter) ReplacePendingIndex(idx *persistedState) {
	w.mu.Lock()
	if w.pending != nil {
		w.pending.Index = idx
	}
	w.mu.Unlock()
}

// Flush waits until durableSeq >= targetSeq, or until a write covering
// targetSeq fails, or until ctx is canceled.
func (w *snapshotWriter) Flush(ctx context.Context, targetSeq uint64) error {
	if targetSeq == 0 {
		return nil
	}
	stopCancel := func() {}
	if ctx != nil && ctx.Done() != nil {
		stop := context.AfterFunc(ctx, func() {
			w.mu.Lock()
			w.cond.Broadcast()
			w.mu.Unlock()
		})
		stopCancel = func() { stop() }
	}
	defer stopCancel()

	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		if w.durableSeq >= targetSeq {
			return nil
		}
		if w.lastErr != nil && w.failedSeq >= targetSeq && !w.inFlight && !w.retryReady {
			return w.lastErr
		}
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if w.closing && !w.running {
			if w.lastErr != nil {
				return w.lastErr
			}
			return context.Canceled
		}
		w.cond.Wait()
	}
}

// Close drains any active/ready pending work (respecting ctx) and stops the writer.
func (w *snapshotWriter) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	stopCancel := func() {}
	if ctx.Done() != nil {
		stop := context.AfterFunc(ctx, func() {
			w.mu.Lock()
			w.cond.Broadcast()
			w.mu.Unlock()
		})
		stopCancel = func() { stop() }
	}
	defer stopCancel()

	w.mu.Lock()
	w.closing = true
	w.cond.Broadcast()
	for w.running && ctx.Err() == nil {
		w.cond.Wait()
	}
	err := w.lastErr
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	w.mu.Unlock()
	return err
}

func (w *snapshotWriter) drainLoop() {
	for {
		w.mu.Lock()
		if w.pending == nil || !w.retryReady {
			w.running = false
			w.cond.Broadcast()
			w.mu.Unlock()
			return
		}
		batch := w.pending
		w.pending = nil
		w.retryReady = false
		w.inFlight = true
		w.mu.Unlock()

		err := w.committer.CommitBatch(batch)

		w.mu.Lock()
		w.inFlight = false
		if err != nil {
			w.pending = mergeBatches(batch, w.pending)
			w.failedSeq = max(w.failedSeq, batch.Seq)
			w.lastErr = err
		} else {
			if batch.Seq > w.durableSeq {
				w.durableSeq = batch.Seq
			}
			if w.durableSeq >= w.failedSeq {
				w.lastErr = nil
			}
		}
		w.cond.Broadcast()
		cb := w.onResult
		w.mu.Unlock()

		if cb != nil {
			cb(writeResult{Seq: batch.Seq, Err: err})
		}
	}
}
