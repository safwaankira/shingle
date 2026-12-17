package caps

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// R2 finding 8: a clock that steps back does not reset the daily counters.
func TestBackwardClockKeepsCounters(t *testing.T) {
	c := start()
	cp := open(t, t.TempDir(), c)
	for i := 0; i < DraftsPerDay; i++ {
		if err := cp.SpendOperatorTx(true, 1000); err != nil {
			t.Fatal(err)
		}
	}
	c.t = c.t.Add(-24 * time.Hour)
	if err := cp.SpendOperatorTx(true, 1000); err == nil {
		t.Fatal("clock stepped back a day and the draft cap reset")
	}
	if s := cp.Snapshot(); s.Drafts != DraftsPerDay {
		t.Fatalf("snapshot %+v", s)
	}
	c.t = c.t.Add(48 * time.Hour)
	if err := cp.SpendOperatorTx(true, 1000); err != nil {
		t.Fatalf("next real day: %v", err)
	}
}

// R2 finding 10: concurrent spends never pass a cap (run with -race).
func TestConcurrentCapsStress(t *testing.T) {
	dir := t.TempDir()
	cp := open(t, dir, start())
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, drafts, models := 0, 0, 0
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := cp.SpendOperatorTx(i%2 == 0, 100_000); err == nil {
				mu.Lock()
				ok++
				if i%2 == 0 {
					drafts++
				}
				mu.Unlock()
			}
			if err := cp.ReserveModel(ModelNanoUSD / 10); err == nil {
				mu.Lock()
				models++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	s := cp.Snapshot()
	if ok > OperatorTxPerDay || drafts > DraftsPerDay || s.OperatorTxs != ok || s.Drafts != drafts || s.Ugnot != int64(ok)*100_000 {
		t.Fatalf("ok %d drafts %d state %+v", ok, drafts, s)
	}
	if models != 10 || s.ModelNano != ModelNanoUSD {
		t.Fatalf("model reservations %d, spent %d", models, s.ModelNano)
	}
	// Persisted state matches memory; no temp file left behind.
	re := open(t, dir, start())
	if re.Snapshot() != s {
		t.Fatalf("reloaded %+v, want %+v", re.Snapshot(), s)
	}
	if _, err := os.Stat(filepath.Join(dir, "caps.json.tmp")); !os.IsNotExist(err) {
		t.Fatal("temp file left")
	}
}
