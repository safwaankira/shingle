package chain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rpcServer answers abci_query by (path, decoded data) from fixtures.
func rpcServer(t *testing.T, routes map[string]string, hits *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			atomic.AddInt32(hits, 1)
		}
		var req struct {
			Method string `json:"method"`
			Params struct {
				Path string `json:"path"`
				Data string `json:"data"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		key := req.Method
		if req.Method == "abci_query" {
			d, _ := base64.StdEncoding.DecodeString(req.Params.Data)
			key = req.Params.Path + "|" + string(d)
		}
		f, ok := routes[key]
		if !ok {
			t.Errorf("unexpected rpc %q", key)
			w.WriteHeader(500)
			return
		}
		w.Write(fixture(t, f))
	}))
}

func TestQRenderDecodes(t *testing.T) {
	srv := rpcServer(t, map[string]string{
		"vm/qrender|gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0:agent-card": "qrender_barkeep_agentcard_dev.json",
	}, nil)
	defer srv.Close()
	c := &Client{RPC: srv.URL}
	out, err := c.QRender(context.Background(), "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0", "agent-card")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, `{"name":"Barkeep"`) {
		t.Fatalf("got %.80s", out)
	}
}

func TestChainErrorHasNoStack(t *testing.T) {
	srv := rpcServer(t, map[string]string{"vm/qrender|gno.land/r/x/y:agent-card": "qrender_pkg_not_found_mainnet.json"}, nil)
	defer srv.Close()
	c := &Client{RPC: srv.URL}
	_, err := c.QRender(context.Background(), "gno.land/r/x/y", "agent-card")
	if !IsPkgNotFound(err) || !IsChainError(err) {
		t.Fatalf("want pkg not found, got %v", err)
	}
	msg := err.Error()
	if strings.Contains(msg, "Stack") || strings.Contains(msg, ".go:") {
		t.Fatalf("stack leaked: %q", msg)
	}
	if !strings.Contains(msg, "package not found") {
		t.Fatalf("message lost: %q", msg)
	}
}

func TestNoRenderIsChainError(t *testing.T) {
	srv := rpcServer(t, map[string]string{"vm/qrender|gno.land/r/x/y:agent-card": "qrender_norender_dev.json"}, nil)
	defer srv.Close()
	_, err := (&Client{RPC: srv.URL}).QRender(context.Background(), "gno.land/r/x/y", "agent-card")
	var ce *ChainError
	if !errors.As(err, &ce) || ce.Type != "/vm.NoRenderDeclError" {
		t.Fatalf("got %v", err)
	}
}

func TestQEvalAndUnquote(t *testing.T) {
	srv := rpcServer(t, map[string]string{
		`vm/qeval|gno.land/r/reg/v0.CardStatus("gno.land/r/gnoland/wugnot")`: "qeval_status_draft_dev.json",
	}, nil)
	defer srv.Close()
	out, err := (&Client{RPC: srv.URL}).QEval(context.Background(), "gno.land/r/reg/v0", `CardStatus("gno.land/r/gnoland/wugnot")`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := UnquoteString(out)
	if err != nil || s != "draft" {
		t.Fatalf("got %q %v", s, err)
	}
	if _, err := UnquoteString("(6501257101401 int64)"); err == nil {
		t.Fatal("int unquoted as string")
	}
}

func TestChainErrorNotRetried(t *testing.T) {
	var hits int32
	srv := rpcServer(t, map[string]string{"vm/qrender|gno.land/r/x/y:agent-card": "qrender_pkg_not_found_mainnet.json"}, &hits)
	defer srv.Close()
	(&Client{RPC: srv.URL}).QRender(context.Background(), "gno.land/r/x/y", "agent-card")
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}
}

func TestNetworkErrorRetriedOnce(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) == 1 {
			hj := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close() // drop the connection: a network error
			return
		}
		w.Write(fixture(t, "qeval_wugnot_totalsupply.json"))
	}))
	defer srv.Close()
	out, err := (&Client{RPC: srv.URL}).QEval(context.Background(), "gno.land/r/gnoland/wugnot", "TotalSupply()")
	if err != nil || out != "(6501257101401 int64)" {
		t.Fatalf("got %q %v", out, err)
	}
	if hits != 2 {
		t.Fatalf("hits = %d, want 2", hits)
	}
}

func TestNetworkErrorGivesUpAfterTwo(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	_, err := (&Client{RPC: srv.URL}).QEval(context.Background(), "gno.land/r/a/b", "X()")
	if err == nil || IsChainError(err) {
		t.Fatalf("want network error, got %v", err)
	}
	if hits != 2 {
		t.Fatalf("hits = %d, want 2", hits)
	}
}

func TestHelpJSON(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.URL.Path == "/r/gnoland/wugnot$help&json" {
			w.Write(fixture(t, "help_wugnot.json"))
			return
		}
		w.WriteHeader(404)
		w.Write(fixture(t, "help_missing.json"))
	}))
	defer srv.Close()
	c := &Client{Gnoweb: srv.URL}
	doc, err := c.HelpJSON(context.Background(), "gno.land/r/gnoland/wugnot")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/r/gnoland/wugnot$help&json" {
		t.Fatalf("path %q", gotPath)
	}
	if doc.PkgPath != "gno.land/r/gnoland/wugnot" || doc.ChainID != "gnoland-1" || len(doc.Functions) != 9 {
		t.Fatalf("doc %+v", doc)
	}
	var dep, bal *HelpFunc
	for i := range doc.Functions {
		switch doc.Functions[i].Name {
		case "Deposit":
			dep = &doc.Functions[i]
		case "BalanceOf":
			bal = &doc.Functions[i]
		}
	}
	if dep == nil || !dep.Crossing || bal == nil || bal.Crossing {
		t.Fatal("crossing flags wrong")
	}
	if len(bal.Params) != 1 || bal.Params[0].Name != "owner" || bal.Params[0].Type != "address" || bal.Results[0].Type != "int64" {
		t.Fatalf("params %+v", bal)
	}
	if _, err := c.HelpJSON(context.Background(), "gno.land/r/nobody/nothere"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestStatus(t *testing.T) {
	srv := rpcServer(t, map[string]string{"status": "status_mainnet.json"}, nil)
	defer srv.Close()
	n, err := (&Client{RPC: srv.URL}).Status(context.Background())
	if err != nil || n != "gnoland-1" {
		t.Fatalf("got %q %v", n, err)
	}
}

func TestLatestHeight(t *testing.T) {
	srv := rpcServer(t, map[string]string{"status": "status_mainnet.json"}, nil)
	defer srv.Close()
	h, err := (&Client{RPC: srv.URL}).LatestHeight(context.Background())
	if err != nil || h != 2330889 {
		t.Fatalf("got %d %v", h, err)
	}
}

// R2 finding 8: the gateway's HTTP clients never follow redirects.
func TestNoRedirects(t *testing.T) {
	var hit int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hit, 1) }))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	for _, c := range []*Client{{RPC: redir.URL, Gnoweb: redir.URL}, {RPC: redir.URL, Gnoweb: redir.URL, HTTP: NewHTTPClient()}} {
		if _, err := c.HelpJSON(context.Background(), "gno.land/r/a/b"); err == nil {
			t.Error("redirect followed without error")
		}
	}
	if atomic.LoadInt32(&hit) != 0 {
		t.Fatal("redirect target reached")
	}
}
