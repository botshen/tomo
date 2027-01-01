package discover

import (
	"sync"
	"sync/atomic"
	"testing"

	"tomo.dev/core/internal/model"
)

func TestCoalescedEmptyCatalog(t *testing.T) {
	InvalidateCache()
	t.Cleanup(InvalidateCache)
	var count atomic.Int32
	probe := func() (codex, agy, pi, ollama []model.CatalogItem) {
		count.Add(1)
		return
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cachedProbe(probe)
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("empty catalog caused repeated probes", count.Load())
	}
	InvalidateCache()
	cachedProbe(probe)
	if count.Load() != 2 {
		t.Fatal("manual refresh ignored")
	}
}
