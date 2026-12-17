package a2a

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// R2 finding 2: draft slots can't be drained with fake, admin-only, already
// carded or already queued realms. None of these reaches the signer.
func TestDraftGating(t *testing.T) {
	sg := &fakeSigner{}
	gw, _ := newGateway(t, sg)
	for _, tc := range []struct{ realm, why string }{
		{ghost, "not on chain"},
		{adminOnly, "only admin functions"},
		{reg, "VERIFIED card"},
	} {
		r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": tc.realm}))
		if r.Error == nil || r.Error.Code != CodeInvalidParams {
			t.Errorf("%s (%s): want invalid params, got %+v %s", tc.realm, tc.why, r.Error, r.Result)
		}
	}
	if len(sg.calls) != 0 {
		t.Fatalf("refused drafts reached the signer: %v", sg.calls)
	}
}

// R2 finding 2: an open task for the path is returned instead; no tx, no
// per-IP slot used.
func TestDraftOpenTaskReturned(t *testing.T) {
	sg := &fakeSigner{}
	gw, _ := newGateway(t, sg)
	for i := 0; i < 15; i++ {
		task := sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": wugnot})))
		if task.ID != "9" || task.Status.State != "TASK_STATE_WORKING" {
			t.Fatalf("task %+v", task)
		}
	}
	if len(sg.calls) != 0 {
		t.Fatalf("signer called: %v", sg.calls)
	}
	// The per-IP slots are untouched: a real draft still goes through.
	sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog})))
	if len(sg.calls) != 1 {
		t.Fatalf("calls %v", sg.calls)
	}
}

func a2aDirect(t *testing.T, trustFly bool) *Handler {
	t.Helper()
	return &Handler{PublicURL: "https://shingle-tavern.fly.dev", Registry: reg, TrustFlyClientIP: trustFly}
}

func hit(h http.Handler, remote, fly string) int {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/a2a/not-a-path", strings.NewReader(`{}`))
	r.RemoteAddr = remote
	if fly != "" {
		r.Header.Set("Fly-Client-IP", fly)
	}
	h.ServeHTTP(w, r)
	return w.Code
}

// R2 finding 3: every address in one IPv6 /64 shares one bucket.
func TestA2ALimiterIPv6Slash64(t *testing.T) {
	h := a2aDirect(t, true)
	for i := 0; i < RatePerMin; i++ {
		if c := hit(h, "10.0.0.1:1", fmt.Sprintf("2001:db8:1:2::%x", i+1)); c == http.StatusTooManyRequests {
			t.Fatalf("request %d limited", i+1)
		}
	}
	if c := hit(h, "10.0.0.1:1", "2001:db8:1:2:ffff::9"); c != http.StatusTooManyRequests {
		t.Fatalf("61st request from the same /64: status %d, want 429", c)
	}
	if c := hit(h, "10.0.0.1:1", "2001:db8:1:3::1"); c == http.StatusTooManyRequests {
		t.Fatal("other /64 limited")
	}
}

// R2 finding 3: a full key table is not flushed by new keys; new keys get 429.
func TestA2ALimiterSaturated(t *testing.T) {
	h := a2aDirect(t, true)
	for i := 0; i < 10_000; i++ {
		hit(h, "10.0.0.1:1", fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255))
	}
	if c := hit(h, "10.0.0.1:1", "192.0.2.77"); c != http.StatusTooManyRequests {
		t.Fatalf("new key on a saturated table: status %d, want 429", c)
	}
}

// R2 finding 10: Fly-Client-IP is ignored unless running on Fly.
func TestA2AFlyClientIPOnlyOnFly(t *testing.T) {
	h := a2aDirect(t, false)
	for i := 0; i < RatePerMin; i++ {
		hit(h, "198.51.100.1:5", fmt.Sprintf("192.0.2.%d", i))
	}
	if c := hit(h, "198.51.100.1:5", "192.0.2.250"); c != http.StatusTooManyRequests {
		t.Fatalf("spoofed Fly-Client-IP bypassed the limit off Fly: %d", c)
	}
}
