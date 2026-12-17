package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// R2 round 2, finding 3: /healthz is not behind the GET limiter, so a client
// flooding GETs can't make Fly's health check fail.
func TestHealthzNotRateLimited(t *testing.T) {
	h, _, _ := countingServer(t)
	for i := 0; i < GetPerMin; i++ {
		get(h, "/card/gno.land/r/nobody/x")
	}
	if w := get(h, "/healthz"); w.Code != http.StatusOK {
		t.Fatalf("healthz after %d GETs: status %d, want 200", GetPerMin, w.Code)
	}
}

// R2 round 2, finding 3: a caller that hangs up doesn't poison the cached
// health answer: the check runs on a detached context.
func TestHealthzCancelledCallerNotCached(t *testing.T) {
	h, _, _ := countingServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil).WithContext(ctx))
	if w2 := get(h, "/healthz"); w2.Code != http.StatusOK {
		t.Fatalf("healthz after a cancelled caller: status %d (first %d), want 200", w2.Code, w.Code)
	}
}
