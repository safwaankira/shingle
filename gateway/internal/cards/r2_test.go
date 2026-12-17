package cards

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

// barkeepCard returns the barkeep agent-card fixture as a map.
func barkeepCard(t *testing.T, f *fake) map[string]any {
	t.Helper()
	var env struct {
		Result struct {
			Response struct {
				ResponseBase struct{ Data string }
			}
		}
	}
	if err := json.Unmarshal(f.body("qrender_barkeep_agentcard_dev.json"), &env); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(env.Result.Response.ResponseBase.Data)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func serveOwnCard(t *testing.T, f *fake, m map[string]any) {
	b, _ := json.Marshal(m)
	f.inner["own.json"] = qrenderBody(string(b))
	f.rpc["vm/qrender|"+barkeep+":agent-card"] = "own.json"
	f.web[strings.TrimPrefix(barkeep, "gno.land")+"$help&json"] = "help_barkeep_dev.json"
}

// R2 finding 6: a realm card must point at this gateway over https and bind
// the requested path; otherwise it is not served as VERIFIED.
func TestOwnCardURLAndPathChecked(t *testing.T) {
	for name, mut := range map[string]func(m map[string]any){
		"http url": func(m map[string]any) {
			m["supportedInterfaces"].([]any)[0].(map[string]any)["url"] = "http://shingle-tavern.fly.dev/a2a/x"
		},
		"foreign host": func(m map[string]any) {
			m["supportedInterfaces"].([]any)[0].(map[string]any)["url"] = "https://evil.example/a2a/x"
		},
		"other path": func(m map[string]any) {
			m["capabilities"].(map[string]any)["extensions"].([]any)[0].(map[string]any)["params"].(map[string]any)["realmPath"] = "gno.land/r/gnoland/wugnot"
		},
	} {
		f := newFake(t)
		m := barkeepCard(t, f)
		mut(m)
		serveOwnCard(t, f, m)
		c, err := f.resolver().Resolve(context.Background(), barkeep)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Trust == Verified {
			t.Errorf("%s: served as VERIFIED", name)
		}
	}
}

// R2 finding 6: a card without an interface URL gets the gateway's own.
func TestOwnCardMissingURLOverridden(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	m["supportedInterfaces"] = []any{}
	serveOwnCard(t, f, m)
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil || c.Trust != Verified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	if !strings.Contains(string(c.JSON), `"url":"https://shingle-tavern.fly.dev/a2a/`+barkeep+`"`) {
		t.Fatalf("url not set: %s", c.JSON)
	}
}

// R2 finding 6: every string served is stripped of control/bidi runes and
// has < and > HTML-escaped.
func TestServedCardStringsSanitised(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	m["description"] = "Menu <script>alert(1)</script>\u202Eevil\u0007"
	m["skills"].([]any)[0].(map[string]any)["name"] = "<img src=x onerror=alert(1)>"
	serveOwnCard(t, f, m)
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil || c.Trust != Verified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	var out map[string]any
	if err := json.Unmarshal(c.JSON, &out); err != nil {
		t.Fatal(err)
	}
	d := out["description"].(string)
	if d != "Menu &lt;script&gt;alert(1)&lt;/script&gt;evil" {
		t.Fatalf("description %q", d)
	}
	if n := out["skills"].([]any)[0].(map[string]any)["name"].(string); strings.ContainsAny(n, "<>") {
		t.Fatalf("skill name %q", n)
	}
}

// R2 finding 9: version segments are skipped when naming an auto card.
func TestAutoCardNameSkipsVersion(t *testing.T) {
	for path, want := range map[string]string{
		"gno.land/r/gnoland/boards2/v0":   "Boards2",
		"gno.land/r/demo/dice_roller/v12": "Dice Roller",
		"gno.land/r/gnoland/wugnot":       "Wugnot",
		"gno.land/r/demo/v1":              "Demo",
	} {
		js, err := AutoCard(path, "gnoland-1", DefaultPublicURL, chain.HelpDoc{})
		if err != nil {
			t.Fatal(err)
		}
		var c struct{ Name string }
		_ = json.Unmarshal(js, &c)
		if c.Name != want {
			t.Errorf("%s: name %q, want %q", path, c.Name, want)
		}
	}
}
