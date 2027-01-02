package room

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	rt "tomo.dev/core/internal/runtime"
)

func modelChunk(delta string) rt.Chunk { return rt.Chunk{TextDelta: delta} }

var benchBaseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func deterministicService(b testing.TB, stateDir string, numRooms, msgsPerRoom, numRuns int) *Service {
	b.Helper()
	s := NewService(stateDir, nil)
	now := benchBaseTime
	s.nowFn = func() time.Time { return now }
	s.mu.Lock()
	for r := 0; r < numRooms; r++ {
		rid := fmt.Sprintf("room_%03d", r)
		rm := model.Room{
			ID:        rid,
			Kind:      model.RoomKindGroup,
			Title:     fmt.Sprintf("Room %03d", r),
			Members:   []model.Member{{ID: fmt.Sprintf("mem_%03d_a", r), Alias: "alpha", Engine: model.EngineOpenAI, Model: "m1", IsSteward: true}},
			StewardID: fmt.Sprintf("mem_%03d_a", r),
			Status:    "idle",
			UpdatedAt: benchBaseTime.Add(time.Duration(r) * time.Second),
		}
		s.rooms[rid] = rm
		msgs := make([]model.Message, msgsPerRoom)
		for m := 0; m < msgsPerRoom; m++ {
			ts := benchBaseTime.Add(time.Duration(r*1000+m) * time.Second)
			msg := model.Message{
				ID:         fmt.Sprintf("msg_%03d_%04d", r, m),
				RoomID:     rid,
				AuthorKind: "bot",
				AuthorName: "alpha",
				Content:    fmt.Sprintf("deterministic content for room %03d message %04d: %s", r, m, strings.Repeat("abc123 ", 16)),
				Status:     model.StatusDone,
				CreatedAt:  ts,
			}
			if m%25 == 0 {
				msg.Trace = &model.TurnTrace{
					Tools: []model.ToolRecord{{ID: fmt.Sprintf("t_%03d_%04d", r, m), Name: "tomo_files", Target: "core/main.go", State: "completed"}},
				}
			}
			msgs[m] = msg
		}
		s.messages[rid] = msgs
	}
	for i := 0; i < numRuns; i++ {
		rid := fmt.Sprintf("room_%03d", i%max(1, numRooms))
		runID := fmt.Sprintf("run_%04d", i)
		ts := benchBaseTime.Add(time.Duration(i) * time.Second)
		s.runs[runID] = &model.Run{
			RunSummary: model.RunSummary{
				ID:            runID,
				RootID:        runID,
				RoomID:        rid,
				MemberID:      fmt.Sprintf("mem_%03d_a", i%max(1, numRooms)),
				Alias:         "alpha",
				Status:        model.RunDone,
				Title:         fmt.Sprintf("Task %04d", i),
				Step:          2,
				BudgetProfile: "coding",
				TokensUsed:    1200 + i,
				ElapsedMS:     500 + int64(i),
			},
			Goal:      fmt.Sprintf("Deterministic goal for run %04d", i),
			Result:    fmt.Sprintf("Completed result %04d", i),
			Budget:    24,
			CreatedAt: ts,
			UpdatedAt: ts,
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	return s
}

// B1: Persistence Save across room/run scales and single-dirty vs all-dirty triggers.
func BenchmarkSave(b *testing.B) {
	cases := []struct {
		name        string
		rooms       int
		msgs        int
		runs        int
		mode        string // "1room", "1run", "all"
		sampleLocks bool
	}{
		{"rooms=1_runs=50_dirty=1room", 1, 20, 50, "1room", false},
		{"rooms=10_runs=50_dirty=1room", 10, 20, 50, "1room", false},
		{"rooms=50_runs=500_dirty=1room", 50, 20, 500, "1room", false},
		{"rooms=50_runs=500_dirty=1run", 50, 20, 500, "1run", false},
		{"rooms=50_runs=500_dirty=1room_lockprof", 50, 20, 500, "1room", true},
		{"rooms=50_runs=500_dirty=1run_lockprof", 50, 20, 500, "1run", true},
		{"rooms=10_runs=50_dirty=all", 10, 20, 50, "all", false},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			dir := b.TempDir()
			s := deterministicService(b, dir, tc.rooms, tc.msgs, tc.runs)
			pm := &persistenceMetrics{}
			s.mu.Lock()
			s.persistMetrics = pm
			if tc.sampleLocks {
				s.lockProf = &lockProfiler{}
			}
			s.mu.Unlock()
			pm.reset()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tWait := time.Now()
				s.mu.Lock()
				tHold := time.Now()
				switch tc.mode {
				case "1room":
					rid := "room_000"
					msgs := s.messages[rid]
					if len(msgs) > 0 {
						msgs[len(msgs)-1].Content = fmt.Sprintf("updated-content-%06d", i)
					}
					s.markRoomDirtyLocked(rid)
				case "1run":
					run := s.runs["run_0000"]
					run.Step = i + 3
					run.TokensUsed = 1200 + i
					run.ElapsedMS = 500 + int64(i)
					s.markRunDirtyLocked("run_0000")
				case "all":
					for r := 0; r < tc.rooms; r++ {
						rid := fmt.Sprintf("room_%03d", r)
						msgs := s.messages[rid]
						if len(msgs) > 0 {
							msgs[len(msgs)-1].Content = fmt.Sprintf("all-updated-%03d-%06d", r, i)
						}
						s.markRoomDirtyLocked(rid)
					}
				}
				s.saveHotLocked()
				holdNS := time.Since(tHold).Nanoseconds()
				s.mu.Unlock()
				if tc.sampleLocks && s.lockProf != nil {
					s.lockProf.record(tHold.Sub(tWait).Nanoseconds(), holdNS)
				}
			}
			b.StopTimer()
			// Drain any async writer so Shutdown is clean and full throughput/metrics are captured.
			s.Shutdown(context.Background())

			n := float64(max(1, b.N))
			b.ReportMetric(float64(pm.HashCalls.Load())/n, "hash/op")
			b.ReportMetric(float64(pm.RoomWrites.Load()+pm.RunBucketWrites.Load()+pm.IndexWrites.Load())/n, "writes/op")
			b.ReportMetric(float64(pm.BytesWritten.Load())/n, "disk_B/op")
			if tc.sampleLocks && s.lockProf != nil {
				_, _, _, _, holdP95, holdP99 := s.lockProf.summary()
				b.ReportMetric(float64(holdP95)/1e3, "lock_p95_us")
				b.ReportMetric(float64(holdP99)/1e3, "lock_p99_us")
			}
		})
	}
}

// B2: Stream delta accumulation and publish under Service.mu.
func BenchmarkStreamDelta(b *testing.B) {
	cases := []struct {
		name      string
		subs      int
		batchSize int
		deltaLen  int
	}{
		{"subs=0_batch=1_short", 0, 1, 24},
		{"subs=8_batch=1_short", 8, 1, 24},
		{"subs=64_batch=1_short", 64, 1, 24},
		{"subs=8_batch=100_short", 8, 100, 24},
		{"subs=8_batch=100_long", 8, 100, 256},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			s := deterministicService(b, "", 1, 200, 1)
			fakeNow := benchBaseTime
			s.nowFn = func() time.Time { return fakeNow }
			s.afterFn = func(d time.Duration, fn func()) *time.Timer { return nil }

			stops := make([]func(), 0, tc.subs)
			done := make(chan struct{})
			var wg sync.WaitGroup
			for i := 0; i < tc.subs; i++ {
				ch, stop := s.Subscribe("room_000")
				stops = append(stops, stop)
				wg.Add(1)
				go func(c <-chan model.StreamEvent) {
					defer wg.Done()
					for {
						select {
						case _, ok := <-c:
							if !ok {
								return
							}
						case <-done:
							return
						}
					}
				}(ch)
			}
			defer func() {
				close(done)
				for _, stop := range stops {
					stop()
				}
				wg.Wait()
			}()

			s.mu.Lock()
			msg := model.Message{
				ID:         "msg_stream",
				RoomID:     "room_000",
				AuthorKind: "bot",
				AuthorName: "alpha",
				Status:     model.StatusStreaming,
				CreatedAt:  benchBaseTime,
			}
			s.messages["room_000"] = append(s.messages["room_000"], msg)
			e := &execution{run: s.runs["run_0000"]}
			delta := strings.Repeat("a", tc.deltaLen)
			s.mu.Unlock()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s.mu.Lock()
				e.stream.reset()
				m := &s.messages["room_000"][len(s.messages["room_000"])-1]
				m.Content = ""
				for k := 0; k < tc.batchSize; k++ {
					fakeNow = fakeNow.Add(10 * time.Millisecond)
					if e.stream.apply(m, modelChunk(delta)) {
						s.queueStreamLocked(e, m)
					}
				}
				s.publishStreamLocked(e, m, fakeNow)
				s.mu.Unlock()
			}
			b.StopTimer()
		})
	}
}

// B3: Concurrent status/heartbeat transitions + concurrent readers (in-memory store).
func BenchmarkConcurrentTransitions(b *testing.B) {
	for _, numRuns := range []int{50, 500} {
		b.Run(fmt.Sprintf("runs=%d", numRuns), func(b *testing.B) {
			s := deterministicService(b, "", 20, 20, numRuns)
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				idx := 0
				for pb.Next() {
					idx++
					if idx%4 == 0 {
						_ = s.ListRooms("")
						continue
					}
					runID := fmt.Sprintf("run_%04d", idx%numRuns)
					s.mu.Lock()
					if r := s.runs[runID]; r != nil {
						r.Step++
						r.TokensUsed += 10
						r.ElapsedMS += 5
						s.markRunDirtyLocked(runID)
					}
					s.mu.Unlock()
				}
			})
			b.StopTimer()
			s.Shutdown(context.Background())
		})
	}
}

// B4: Cold LoadService with pre-warmed OS page cache.
func BenchmarkLoadService(b *testing.B) {
	for _, msgsPerRoom := range []int{20, 200} {
		b.Run(fmt.Sprintf("rooms=50_runs=500_msgs=%d", msgsPerRoom), func(b *testing.B) {
			dir := b.TempDir()
			s := deterministicService(b, dir, 50, msgsPerRoom, 500)
			s.Shutdown(context.Background())
			// Warm page cache once before timing.
			warm := NewService(dir, nil)
			warm.Shutdown(context.Background())

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				loaded := NewService(dir, nil)
				b.StopTimer()
				loaded.Shutdown(context.Background())
				b.StartTimer()
			}
		})
	}
}

// B5: Broadcast fanout across empty / near-full / full subscriber channels.
func BenchmarkBroadcastFanout(b *testing.B) {
	cases := []struct {
		name      string
		subs      int
		payloadB  int
		chanState string // "empty", "near_full", "full"
	}{
		{"subs=8_512B_empty", 8, 512, "empty"},
		{"subs=64_512B_empty", 64, 512, "empty"},
		{"subs=64_8KB_empty", 64, 8192, "empty"},
		{"subs=64_512B_full_disconnect", 64, 512, "full"},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			s := deterministicService(b, "", 1, 5, 1)
			payload := strings.Repeat("p", tc.payloadB)
			ev := model.StreamEvent{
				Type:   "message_upsert",
				RoomID: "room_000",
				Message: &model.Message{
					ID: "msg_b", RoomID: "room_000", AuthorKind: "bot", Content: payload, Status: model.StatusStreaming,
				},
			}
			var disconnects int64
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				s.mu.Lock()
				clear(s.subs)
				chans := make([]chan model.StreamEvent, tc.subs)
				for j := 0; j < tc.subs; j++ {
					ch := make(chan model.StreamEvent, 64)
					if tc.chanState == "full" {
						for k := 0; k < 64; k++ {
							ch <- model.StreamEvent{Type: "filler", RoomID: "room_000"}
						}
					}
					chans[j] = ch
					s.subs[ch] = subscription{roomID: "room_000"}
				}
				b.StartTimer()
				s.broadcastLocked(ev)
				rem := len(s.subs)
				b.StopTimer()
				disconnects += int64(tc.subs - rem)
				clear(s.subs)
				s.mu.Unlock()
			}
			b.ReportMetric(float64(disconnects)/float64(max(1, b.N)), "disconnects/op")
		})
	}
}

// B6: Steady-state heap footprint for 50 rooms x 500 runs.
func BenchmarkMemoryFootprint(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		s := deterministicService(b, "", 50, 20, 500)
		runtime.GC()
		runtime.ReadMemStats(&after)
		var delta float64
		if after.HeapAlloc > before.HeapAlloc {
			delta = float64(after.HeapAlloc - before.HeapAlloc)
		}
		b.ReportMetric(delta, "heap_B")
		s.Shutdown(context.Background())
	}
}
