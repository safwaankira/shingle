package cards

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

const (
	reg     = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	barkeep = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0"
	hello   = "gno.land/r/g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5/hello"
)

// fake serves recorded fixtures for RPC (keyed "path|data") and gnoweb
// (keyed by URL path). Unknown qrender → package-not-found; unknown help → 404.
type fake struct {
	t     *testing.T
	rpc   map[string]string
	web   map[string]string
	hits  int32
	srv   *httptest.Server
	inner map[string][]byte // inline bodies overriding files
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, rpc: map[string]string{}, web: map[string]string{}, inner: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) body(name string) []byte {
	if b, ok := f.inner[name]; ok {
		return b
	}
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt32(&f.hits, 1)
	if r.Method == http.MethodGet {
		if name, ok := f.web[r.URL.Path]; ok {
			w.Write(f.body(name))
			return
		}
		w.WriteHeader(404)
		w.Write(f.body("help_missing.json"))
		return
	}
	b, _ := io.ReadAll(r.Body)
	var req struct {
		Method string                      `json:"method"`
		Params struct{ Path, Data string } `json:"params"`
	}
	_ = json.Unmarshal(b, &req)
	d, _ := base64.StdEncoding.DecodeString(req.Params.Data)
	key := req.Params.Path + "|" + string(d)
	if req.Method == "status" {
		key = "status"
	}
	if name, ok := f.rpc[key]; ok {
		w.Write(f.body(name))
		return
	}
	if req.Params.Path == "vm/qrender" {
		w.Write(f.body("qrender_pkg_not_found_mainnet.json"))
		return
	}
	f.t.Errorf("unexpected rpc %q", key)
	w.WriteHeader(500)
}

func (f *fake) resolver() *Resolver {
	c := &chain.Client{RPC: f.srv.URL, Gnoweb: f.srv.URL, ChainID: "gnoland-1", Registry: reg, HTTP: f.srv.Client()}
	r := New(c)
	r.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return r
}

func (f *fake) mainnetWugnot() {
	f.rpc["vm/qrender|gno.land/r/gnoland/wugnot:agent-card"] = "qrender_wugnot_agentcard_404.json"
	f.web["/r/gnoland/wugnot$help&json"] = "help_wugnot.json"
}

func TestResolveVerified(t *testing.T) {
	f := newFake(t)
	f.rpc["vm/qrender|"+barkeep+":agent-card"] = "qrender_barkeep_agentcard_dev.json"
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil {
		t.Fatal(err)
	}
	if c.Trust != Verified || c.Source != SourceRealm || !strings.Contains(string(c.JSON), `"name":"Barkeep"`) {
		t.Fatalf("got %s %s", c.Trust, c.Source)
	}
	if c.FetchedAt.IsZero() {
		t.Fatal("no FetchedAt")
	}
}

func TestResolveDraft(t *testing.T) {
	f := newFake(t)
	f.mainnetWugnot()
	f.rpc["vm/qrender|"+reg+":card/gnoland/wugnot"] = "qrender_registry_card_wugnot_dev.json"
	f.rpc[`vm/qeval|`+reg+`.CardStatus("gno.land/r/gnoland/wugnot")`] = "qeval_status_draft_dev.json"
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/wugnot")
	if err != nil {
		t.Fatal(err)
	}
	if c.Trust != Draft || c.Source != SourceRegistry || !strings.Contains(string(c.JSON), `"name":"Wrapped GNOT"`) {
		t.Fatalf("got %s %s %.60s", c.Trust, c.Source, c.JSON)
	}
}

func TestResolveApproved(t *testing.T) {
	f := newFake(t)
	f.rpc["vm/qrender|"+reg+":card/g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5/hello"] = "qrender_registry_card_hello_dev.json"
	f.rpc[`vm/qeval|`+reg+`.CardStatus("`+hello+`")`] = "qeval_status_approved_dev.json"
	c, err := f.resolver().Resolve(context.Background(), hello)
	if err != nil {
		t.Fatal(err)
	}
	if c.Trust != Approved || c.Source != SourceRegistry {
		t.Fatalf("got %s %s", c.Trust, c.Source)
	}
}

func TestResolveUnverifiedWhenRegistryMissing(t *testing.T) {
	// Mainnet today: the registry package does not exist (InvalidPkgPathError).
	f := newFake(t)
	f.mainnetWugnot()
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/wugnot")
	if err != nil {
		t.Fatal(err)
	}
	if c.Trust != Unverified || c.Source != SourceAuto {
		t.Fatalf("got %s %s", c.Trust, c.Source)
	}
	var card struct{ Skills []json.RawMessage }
	json.Unmarshal(c.JSON, &card)
	if len(card.Skills) < 3 {
		t.Fatalf("skills %d", len(card.Skills))
	}
}

func TestResolveUnverifiedWhenRegistryEmpty(t *testing.T) {
	f := newFake(t)
	f.rpc["vm/qrender|gno.land/r/gnoland/blog:agent-card"] = "qrender_wugnot_agentcard_404.json"
	f.rpc["vm/qrender|"+reg+":card/gnoland/blog"] = "qrender_registry_card_none_dev.json"
	f.web["/r/gnoland/blog$help&json"] = "help_blog.json"
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/blog")
	if err != nil || c.Trust != Unverified {
		t.Fatalf("got %v %v", c.Trust, err)
	}
}

func TestResolveUsers(t *testing.T) {
	f := newFake(t)
	f.web["/r/sys/users$help&json"] = "help_users.json"
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/sys/users")
	if err != nil || c.Trust != Unverified {
		t.Fatalf("got %v %v", c.Trust, err)
	}
}

func TestResolveNoRenderFallsThrough(t *testing.T) {
	f := newFake(t)
	f.rpc["vm/qrender|gno.land/r/gnoland/wugnot:agent-card"] = "qrender_norender_dev.json"
	f.web["/r/gnoland/wugnot$help&json"] = "help_wugnot.json"
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/wugnot")
	if err != nil || c.Trust != Unverified {
		t.Fatalf("got %v %v", c.Trust, err)
	}
}

func TestResolveRejectsNonCardJSON(t *testing.T) {
	f := newFake(t)
	f.inner["fake_card.json"] = qrenderBody(`{"name":"X","description":"no skills"}`)
	f.rpc["vm/qrender|gno.land/r/gnoland/wugnot:agent-card"] = "fake_card.json"
	f.web["/r/gnoland/wugnot$help&json"] = "help_wugnot.json"
	c, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/wugnot")
	if err != nil || c.Trust != Unverified {
		t.Fatalf("incomplete card accepted: %v %v", c.Trust, err)
	}
}

func qrenderBody(data string) []byte {
	return []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"response":{"ResponseBase":{"Error":null,"Data":%q,"Events":null,"Log":"","Info":""}}}}`,
		base64.StdEncoding.EncodeToString([]byte(data))))
}

func TestResolveNotFound(t *testing.T) {
	f := newFake(t)
	_, err := f.resolver().Resolve(context.Background(), "gno.land/r/nobody/nothere")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestResolveChainErrorIsUpstream(t *testing.T) {
	f := newFake(t)
	f.mainnetWugnot()
	f.inner["internal.json"] = []byte(`{"jsonrpc":"2.0","id":1,"result":{"response":{"ResponseBase":{"Error":{"@type":"/std.InternalError"},"Data":null,"Log":"--= Error =--\nMsg Traces:\n    0  gno/x.go:1 - boom\nStack Trace:\n    0  gno/tm2/pkg/errors/errors.go:93\n"}}}}`)
	f.rpc["vm/qrender|"+reg+":card/gnoland/wugnot"] = "internal.json"
	_, err := f.resolver().Resolve(context.Background(), "gno.land/r/gnoland/wugnot")
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidPath) || !chain.IsChainError(err) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "Stack") {
		t.Fatalf("stack in error: %v", err)
	}
}

func TestResolveInvalidPaths(t *testing.T) {
	f := newFake(t)
	r := f.resolver()
	bad := []string{
		"", "gno.land/r/", "gno.land/r/wugnot", "gno.land/p/nt/avl/v0", "gno.land/r/Gnoland/wugnot",
		"gno.land/r/gnoland//wugnot", "gno.land/r/gnoland/wugnot/", "gno.land/r/gnoland/1x",
		"gno.land/r/gnoland/a__b", "gno.land/r/gnoland/a_", "gno.land/r/gnoland/../x",
		"gno.land/r/gnoland/wug not", "gno.land/r/a/" + strings.Repeat("b", 190), "https://gno.land/r/a/b",
		"gno.land/r/gnoland/wugnot:agent-card", "gno.land/r/gnoland/wugnot$help",
	}
	for _, p := range bad {
		if _, err := r.Resolve(context.Background(), p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("%q: got %v", p, err)
		}
	}
	if f.hits != 0 {
		t.Fatalf("invalid paths hit upstream %d times", f.hits)
	}
	good := []string{"gno.land/r/gnoland/wugnot", "gno.land/r/a-b/c_d/e1", "gno.land/r/a/" + strings.Repeat("b", 187)}
	for _, p := range good {
		if !ValidPath(p) {
			t.Errorf("%q rejected", p)
		}
	}
}

func TestCacheHitAndExpiry(t *testing.T) {
	f := newFake(t)
	f.mainnetWugnot()
	f.rpc["vm/qrender|"+barkeep+":agent-card"] = "qrender_barkeep_agentcard_dev.json"
	r := f.resolver()
	now := time.Unix(1_800_000_000, 0)
	r.Now = func() time.Time { return now }
	ctx := context.Background()

	// UNVERIFIED: 10 min.
	r.Resolve(ctx, "gno.land/r/gnoland/wugnot")
	h := f.hits
	now = now.Add(9 * time.Minute)
	if c, _ := r.Resolve(ctx, "gno.land/r/gnoland/wugnot"); c.Trust != Unverified || f.hits != h {
		t.Fatalf("unverified not cached: hits %d→%d", h, f.hits)
	}
	now = now.Add(61 * time.Second)
	r.Resolve(ctx, "gno.land/r/gnoland/wugnot")
	if f.hits == h {
		t.Fatal("unverified not expired after 10 min")
	}

	// VERIFIED: 60 s.
	r.Resolve(ctx, barkeep)
	h = f.hits
	now = now.Add(59 * time.Second)
	r.Resolve(ctx, barkeep)
	if f.hits != h {
		t.Fatal("verified not cached at 59 s")
	}
	now = now.Add(time.Second)
	r.Resolve(ctx, barkeep)
	if f.hits != h+1 {
		t.Fatalf("verified not refetched at 60 s: %d", f.hits-h)
	}
}

func TestCacheLRUCap(t *testing.T) {
	f := newFake(t)
	r := f.resolver()
	for i := 0; i < cacheMax+20; i++ {
		r.store(fmt.Sprintf("gno.land/r/a/p%d", i), Card{Trust: Unverified}, false)
	}
	if r.CacheLen() != cacheMax {
		t.Fatalf("len %d", r.CacheLen())
	}
	if _, _, ok := r.cached("gno.land/r/a/p0"); ok {
		t.Fatal("oldest not evicted")
	}
	// touch p20, add one more: p21 is evicted, p20 kept.
	if _, _, ok := r.cached("gno.land/r/a/p20"); !ok {
		t.Fatal("p20 missing")
	}
	r.store("gno.land/r/a/new", Card{Trust: Unverified}, false)
	if _, _, ok := r.cached("gno.land/r/a/p20"); !ok {
		t.Fatal("recently used entry evicted")
	}
	if _, _, ok := r.cached("gno.land/r/a/p21"); ok {
		t.Fatal("least recently used entry kept")
	}
}

// Upstream failures are never cached (not-found is, for 30 s: R2 finding 4).
func TestErrorsNotCached(t *testing.T) {
	c := &chain.Client{RPC: "http://127.0.0.1:1", Gnoweb: "http://127.0.0.1:1", Registry: reg, HTTP: http.DefaultClient}
	r := New(c)
	r.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := r.Resolve(context.Background(), "gno.land/r/nobody/nothere"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
	if r.CacheLen() != 0 {
		t.Fatal("upstream error cached")
	}
}

func TestValidCardJSON(t *testing.T) {
	ok := `{"name":"n","description":"d","supportedInterfaces":[],"version":"1","capabilities":{},"defaultInputModes":[],"defaultOutputModes":[],"skills":[]}`
	if !ValidCardJSON(ok) {
		t.Fatal("minimal card rejected")
	}
	for _, bad := range []string{"404", "", "[]", `{"name":"n"}`, strings.Replace(ok, `"skills":[]`, `"skills":{}`, 1), strings.Replace(ok, `"name":"n"`, `"name":" "`, 1), ok[:len(ok)-1]} {
		if ValidCardJSON(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}
