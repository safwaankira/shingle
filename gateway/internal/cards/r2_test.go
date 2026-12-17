package cards

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// R2 finding 4: concurrent misses for one path share one upstream lookup.
func TestResolveSingleflight(t *testing.T) {
	f := newFake(t)
	f.mainnetWugnot()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		f.serve(w, r)
	}))
	t.Cleanup(slow.Close)
	c := &chain.Client{RPC: slow.URL, Gnoweb: slow.URL, ChainID: "gnoland-1", Registry: reg, HTTP: slow.Client()}
	r := New(c)
	r.Log = f.resolver().Log
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Resolve(context.Background(), "gno.land/r/gnoland/wugnot"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// One resolution = agent-card qrender + registry qrender + help GET.
	if n := atomic.LoadInt32(&f.hits); n != 3 {
		t.Fatalf("upstream hits %d, want 3", n)
	}
}

// R2 finding 4: "not found" is cached for 30 s.
func TestResolveNotFoundCached(t *testing.T) {
	f := newFake(t)
	r := f.resolver()
	now := time.Unix(1_800_000_000, 0)
	r.Now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if _, err := r.Resolve(context.Background(), "gno.land/r/nobody/nothere"); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
	first := atomic.LoadInt32(&f.hits)
	if first != 3 {
		t.Fatalf("hits %d, want 3 (one lookup)", first)
	}
	now = now.Add(31 * time.Second)
	r.Resolve(context.Background(), "gno.land/r/nobody/nothere")
	if n := atomic.LoadInt32(&f.hits); n != 2*first {
		t.Fatalf("hits after 31 s %d, want %d", n, 2*first)
	}
}
