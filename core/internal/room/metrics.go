package room

import (
	"slices"
	"sync"
	"sync/atomic"
)

// lockProfiler optionally samples lock wait and hold durations for benchmarks
// and diagnostics. When nil on Service, the production path performs only a
// single pointer check with zero allocations.
type lockProfiler struct {
	mu    sync.Mutex
	waits []int64
	holds []int64
}

func (p *lockProfiler) record(waitNS, holdNS int64) {
	p.mu.Lock()
	p.waits = append(p.waits, waitNS)
	p.holds = append(p.holds, holdNS)
	p.mu.Unlock()
}

func (p *lockProfiler) reset() {
	p.mu.Lock()
	p.waits = p.waits[:0]
	p.holds = p.holds[:0]
	p.mu.Unlock()
}

func percentileNS(samples []int64, pct float64) int64 {
	if len(samples) == 0 {
		return 0
	}
	cp := slices.Clone(samples)
	slices.Sort(cp)
	idx := int(float64(len(cp)-1) * pct)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func (p *lockProfiler) summary() (waitP50, waitP95, waitP99, holdP50, holdP95, holdP99 int64) {
	p.mu.Lock()
	w := slices.Clone(p.waits)
	h := slices.Clone(p.holds)
	p.mu.Unlock()
	return percentileNS(w, 0.50), percentileNS(w, 0.95), percentileNS(w, 0.99),
		percentileNS(h, 0.50), percentileNS(h, 0.95), percentileNS(h, 0.99)
}

// persistenceMetrics records deterministic stage counters during persistence
// benchmarks and stress tests without altering persistence semantics.
type persistenceMetrics struct {
	SaveCalls        atomic.Int64
	HashCalls        atomic.Int64
	RoomWrites       atomic.Int64
	RunBucketWrites  atomic.Int64
	BlobWrites       atomic.Int64
	IndexWrites      atomic.Int64
	BytesWritten     atomic.Int64
	FsyncCalls       atomic.Int64
	FreezeNanos      atomic.Int64
	MarshalNanos     atomic.Int64
	MaxLagSeq        atomic.Int64
	PeakPendingBytes atomic.Int64
	LoadHashNanos    atomic.Int64
}

func (m *persistenceMetrics) reset() {
	if m == nil {
		return
	}
	m.SaveCalls.Store(0)
	m.HashCalls.Store(0)
	m.RoomWrites.Store(0)
	m.RunBucketWrites.Store(0)
	m.BlobWrites.Store(0)
	m.IndexWrites.Store(0)
	m.BytesWritten.Store(0)
	m.FsyncCalls.Store(0)
	m.FreezeNanos.Store(0)
	m.MarshalNanos.Store(0)
	m.MaxLagSeq.Store(0)
	m.PeakPendingBytes.Store(0)
	m.LoadHashNanos.Store(0)
}

func recordMaxAtomic(dst *atomic.Int64, val int64) {
	for {
		cur := dst.Load()
		if val <= cur || dst.CompareAndSwap(cur, val) {
			return
		}
	}
}
