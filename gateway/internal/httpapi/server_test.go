package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
)

const (
	reg     = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	barkeep = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0"
)

func fixture(t *testing.T, name string) []byte {
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// upstream fakes RPC + gnoweb from fixtures. broken makes the registry
// return a chain error with a stack trace.
func upstream(t *testing.T, broken bool) *httptest.Server {
	rpc := map[string]string{
		"status":                                "status_mainnet.json",
		"vm/qrender|" + barkeep + ":agent-card": "qrender_barkeep_agentcard_dev.json",
		"vm/qrender|gno.land/r/gnoland/wugnot:agent-card": "qrender_wugnot_agentcard_404.json",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.URL.Path == "/r/gnoland/wugnot$help&json" {
				w.Write(fixture(t, "help_wugnot.json"))
				return
			}
			w.WriteHeader(404)
			w.Write(fixture(t, "help_missing.json"))
			return
		}
		var req struct {
			Method string
			Params struct{ Path, Data string }
		}
		json.NewDecoder(r.Body).Decode(&req)
		d, _ := base64.StdEncoding.DecodeString(req.Params.Data)
		key := req.Params.Path + "|" + string(d)
		if req.Method == "status" {
			key = "status"
		}
		if broken && strings.HasPrefix(string(d), reg+":") {
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"response":{"ResponseBase":{"Error":{"@type":"/std.InternalError"},"Data":null,"Log":"--= Error =--\nMsg Traces:\n    0  gno/x.go:1 - boom\nStack Trace:\n    0  gno/tm2/pkg/errors/errors.go:93\n"}}}}`))
			return
		}
		if f, ok := rpc[key]; ok {
			w.Write(fixture(t, f))
			return
		}
		w.Write(fixture(t, "qrender_pkg_not_found_mainnet.json"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newServer(t *testing.T, broken bool) (http.Handler, *bytes.Buffer) {
	up := upstream(t, broken)
	c := &chain.Client{RPC: up.URL, Gnoweb: up.URL, ChainID: "gnoland-1", Registry: reg, HTTP: up.Client()}
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	res := cards.New(c)
	res.Log = log
	return (&Server{Chain: c, Resolver: res, Log: log}).Handler(), &logs
}

func get(h http.Handler, url string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r.RemoteAddr = "203.0.113.9:4444"
	h.ServeHTTP(w, r)
	return w
}

func TestCardRoute(t *testing.T) {
	h, _ := newServer(t, false)
	w := get(h, "/card/gno.land/r/gnoland/wugnot")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "public, max-age=30" || w.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("headers %v", w.Header())
	}
	var out struct {
		Trust, Source string
		Card          struct {
			Name   string
			Skills []json.RawMessage
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Trust != "UNVERIFIED" || out.Source != "auto" || out.Card.Name != "Wugnot" || len(out.Card.Skills) < 3 {
		t.Fatalf("got %+v", out)
	}

	w = get(h, "/card/"+barkeep)
	if !strings.Contains(w.Body.String(), `"trust":"VERIFIED"`) {
		t.Fatalf("barkeep: %s", w.Body)
	}
}

func TestWellKnownRoutes(t *testing.T) {
	h, _ := newServer(t, false)
	for _, u := range []string{
		"/r/" + barkeep + "/.well-known/agent-card.json",
		"/.well-known/agent-card.json?realm=" + barkeep,
	} {
		w := get(h, u)
		if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("%s: %d", u, w.Code)
		}
		var bare map[string]any
		if json.Unmarshal(w.Body.Bytes(), &bare) != nil || bare["name"] != "Barkeep" || bare["trust"] != nil {
			t.Fatalf("%s: not a bare card: %.60s", u, w.Body)
		}
	}
	if w := get(h, "/r/"+barkeep+"/other.json"); w.Code != 404 {
		t.Fatalf("other file under /r/: %d", w.Code)
	}
	if w := get(h, "/.well-known/agent-card.json"); w.Code != 400 {
		t.Fatalf("missing realm: %d", w.Code)
	}
}

func TestErrors(t *testing.T) {
	h, _ := newServer(t, false)
	cases := map[string]int{
		"/card/gno.land/r/Bad/Path":       400,
		"/card/gno.land/r/onlyone":        400,
		"/card/gno.land/r/nobody/nothere": 404,
		"/nope":                           404,
	}
	for u, want := range cases {
		w := get(h, u)
		if w.Code != want {
			t.Errorf("%s: %d want %d", u, w.Code, want)
		}
		var e struct{ Error string }
		if json.Unmarshal(w.Body.Bytes(), &e) != nil || e.Error == "" {
			t.Errorf("%s: body not {\"error\":...}: %s", u, w.Body)
		}
	}
}

func TestChainErrorIs502WithoutTrace(t *testing.T) {
	h, logs := newServer(t, true)
	w := get(h, "/card/gno.land/r/gnoland/wugnot")
	if w.Code != 502 {
		t.Fatalf("status %d", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "Stack") || strings.Contains(body, ".go") || strings.Contains(body, "boom") {
		t.Fatalf("chain error echoed: %s", body)
	}
	if strings.Contains(logs.String(), "203.0.113.9") {
		t.Fatal("IP logged")
	}
	if !strings.Contains(logs.String(), `"status":502`) || !strings.Contains(logs.String(), `"ms":`) {
		t.Fatalf("request log missing fields: %s", logs)
	}
}

func TestHealthz(t *testing.T) {
	h, _ := newServer(t, false)
	w := get(h, "/healthz")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"chainId":"gnoland-1","ok":true}` {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestHealthzDown(t *testing.T) {
	c := &chain.Client{RPC: "http://127.0.0.1:1", HTTP: http.DefaultClient}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := (&Server{Chain: c, Resolver: cards.New(c), Log: log}).Handler()
	if w := get(h, "/healthz"); w.Code != 502 {
		t.Fatalf("%d", w.Code)
	}
}

func TestNoCORSOnNonGet(t *testing.T) {
	h, _ := newServer(t, false)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/card/gno.land/r/gnoland/wugnot", nil))
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS on POST")
	}
	if w.Code == 200 {
		t.Fatal("POST served")
	}
}
