package a2a

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// R2 finding 9: CORS preflight on the A2A endpoint.
func TestA2APreflight(t *testing.T) {
	gw, _ := newGateway(t, nil)
	req, _ := http.NewRequest(http.MethodOptions, gw.URL+"/a2a/"+wugnot, nil)
	req.Header.Set("Origin", "https://example.org")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	h := resp.Header
	if resp.StatusCode != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(h.Get("Access-Control-Allow-Methods"), "POST") {
		t.Fatalf("%d %v", resp.StatusCode, h)
	}
	for _, x := range []string{"Content-Type", "Mcp-Session-Id", "Mcp-Protocol-Version", "A2A-Version"} {
		if !strings.Contains(h.Get("Access-Control-Allow-Headers"), x) {
			t.Errorf("Allow-Headers lacks %s: %q", x, h.Get("Access-Control-Allow-Headers"))
		}
	}
}

// R2 finding 9/10: a chunked body over 64 KB is a 413, not a parse error.
func TestA2AChunkedOversizeIs413(t *testing.T) {
	gw, _ := newGateway(t, nil)
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"SendMessage","params":{"x":"`))
		pw.Write(bytes.Repeat([]byte("a"), MaxBody+10))
		pw.Write([]byte(`"}}`))
		pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPost, gw.URL+"/a2a/"+wugnot, pr)
	req.ContentLength = -1
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

// R2 finding 9: upstream errors (with RPC URLs) never reach the response.
func TestNoUpstreamDetailInErrors(t *testing.T) {
	sg := &fakeSigner{err: errors.New(`signer: rpc broadcast_tx_commit: Post "https://rpc.secret-node.example:26657": dial tcp: refused`)}
	gw, _ := newGateway(t, sg)
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog}))
	if r.Error == nil || strings.Contains(r.Error.Message, "rpc") || strings.Contains(r.Error.Message, "http") {
		t.Fatalf("%+v", r.Error)
	}
}

// R2 finding 9: the caller's contextId is kept, on SendMessage and GetTask.
func TestDraftKeepsContextID(t *testing.T) {
	gw, _ := newGateway(t, &fakeSigner{})
	msg := dataMsg("draft_card", map[string]any{"realmPath": blog})
	msg["message"].(map[string]any)["contextId"] = "ctx-caller-1"
	task := sendTask(t, rpcCall(t, gw, reg, "SendMessage", msg))
	if task.ContextID != "ctx-caller-1" {
		t.Fatalf("send: contextId %q", task.ContextID)
	}
	r := rpcCall(t, gw, reg, "GetTask", map[string]any{"id": task.ID})
	var got Task
	_ = json.Unmarshal(r.Result, &got)
	if got.ContextID != "ctx-caller-1" {
		t.Fatalf("get: contextId %q", got.ContextID)
	}
}

// R2 finding 9: ListTasks totalSize follows the filter; no token on the
// last page.
func TestListTasksPaging(t *testing.T) {
	gw, _ := newGateway(t, nil)
	var out struct {
		Tasks         []Task `json:"tasks"`
		NextPageToken string `json:"nextPageToken"`
		TotalSize     int    `json:"totalSize"`
	}
	r := rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageSize": 2, "pageToken": "6"})
	if err := json.Unmarshal(r.Result, &out); err != nil || r.Error != nil {
		t.Fatal(r.Error, err)
	}
	if len(out.Tasks) != 2 || out.NextPageToken != "" {
		t.Fatalf("last page: %d tasks, token %q", len(out.Tasks), out.NextPageToken)
	}
	r = rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageSize": 2, "status": "TASK_STATE_FAILED"})
	_ = json.Unmarshal(r.Result, &out)
	if out.TotalSize != 3 {
		t.Fatalf("filtered totalSize %d, want 3", out.TotalSize)
	}
}

// R2 finding 9: a completed draft's artifact reports the card's current trust.
func TestCompletedDraftReportsCurrentTrust(t *testing.T) {
	gw, _ := newGateway(t, nil)
	r := rpcCall(t, gw, reg, "GetTask", map[string]any{"id": "200"})
	var got Task
	if err := json.Unmarshal(r.Result, &got); err != nil || r.Error != nil {
		t.Fatal(r.Error, err)
	}
	if len(got.Artifacts) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got.Artifacts[0].Parts[0].Data.(map[string]any)
	if d["trust"] != "UNVERIFIED" {
		t.Fatalf("trust %v, want the resolved UNVERIFIED", d["trust"])
	}
}
