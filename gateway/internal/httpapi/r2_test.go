package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// countingServer is newServer with a counter of upstream status calls and a
// settable clock.
func countingServer(t *testing.T) (http.Handler, *int32, *time.Time) {
	up := upstream(t, false)
	var status int32
	inner := up.Config.Handler
	up.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			var req struct{ Method string }
			_ = json.Unmarshal(b, &req)
			if req.Method == "status" {
				atomic.AddInt32(&status, 1)
			}
			r.Body = io.NopCloser(bytesReader(b))
		}
		inner.ServeHTTP(w, r)
	})
	c := &chain.Client{RPC: up.URL, Gnoweb: up.URL, ChainID: "gnoland-1", Registry: reg, HTTP: up.Client()}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	res := cards.New(c)
	res.Log = log
	now := time.Unix(1_800_000_000, 0)
	s := &Server{Chain: c, Resolver: res, Log: log, Now: func() time.Time { return now }}
	return s.Handler(), &status, &now
}

// R2 finding 4: GET routes are rate limited per client key (120/min).
func TestGETRateLimited(t *testing.T) {
	h, _, _ := countingServer(t)
	for i := 0; i < GetPerMin; i++ {
		if w := get(h, "/card/gno.land/r/nobody/x"); w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d limited", i+1)
		}
	}
	if w := get(h, "/card/gno.land/r/nobody/x"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("request %d: status %d, want 429", GetPerMin+1, w.Code)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/card/gno.land/r/nobody/x", nil)
	r.RemoteAddr = "198.51.100.200:1"
	h.ServeHTTP(w, r)
	if w.Code == http.StatusTooManyRequests {
		t.Fatal("other client limited")
	}
}

// R2 finding 4: /healthz hits the chain at most once per 5 s.
func TestHealthzCached(t *testing.T) {
	h, status, now := countingServer(t)
	for i := 0; i < 5; i++ {
		if w := get(h, "/healthz"); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	if n := atomic.LoadInt32(status); n != 1 {
		t.Fatalf("status calls %d, want 1", n)
	}
	*now = now.Add(6 * time.Second)
	get(h, "/healthz")
	if n := atomic.LoadInt32(status); n != 2 {
		t.Fatalf("status calls after 6 s %d, want 2", n)
	}
}

func bytesReader(b []byte) io.Reader { return &sliceReader{b: b} }

type sliceReader struct{ b []byte }

func (s *sliceReader) Read(p []byte) (int, error) {
	if len(s.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.b)
	s.b = s.b[n:]
	return n, nil
}

// R2 finding 9: statusWriter exposes the underlying writer (Flush etc.).
func TestStatusWriterUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec, status: 200}
	if sw.Unwrap() != rec {
		t.Fatal("Unwrap")
	}
	if err := http.NewResponseController(sw).Flush(); err != nil {
		t.Fatalf("flush through statusWriter: %v", err)
	}
}
