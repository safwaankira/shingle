package chain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// gasServer answers auth/gasprice with *body (500 when empty).
func gasServer(t *testing.T, body *atomic.Value, hits *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		var req struct {
			Params struct{ Path string } `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		s, _ := body.Load().(string)
		if req.Params.Path != "auth/gasprice" || s == "" {
			w.WriteHeader(500)
			return
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"response": map[string]any{
			"ResponseBase": map[string]any{"Error": nil, "Data": base64.StdEncoding.EncodeToString([]byte(s)), "Log": ""}}}})
		w.Write(b)
	}))
}

func TestTxFeeLiveCachedAndFallback(t *testing.T) {
	var body atomic.Value
	var hits int32
	body.Store(`{"gas":"1000","price":"1ugnot"}`)
	srv := gasServer(t, &body, &hits)
	defer srv.Close()
	now := time.Unix(1_700_000_000, 0)
	c := &Client{RPC: srv.URL, now: func() time.Time { return now }}
	ctx := context.Background()

	f, live := c.TxFee(ctx)
	if !live || f.GasFee != "20000ugnot" || f.GasWanted != "10000000" {
		t.Fatalf("live fee %+v %v", f, live)
	}
	// Price changes on chain: cached for 5 minutes.
	body.Store(`{"gas":"1000","price":"3ugnot"}`)
	now = now.Add(4 * time.Minute)
	if f, _ := c.TxFee(ctx); f.GasFee != "20000ugnot" || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("not cached: %+v, %d rpc hits", f, hits)
	}
	now = now.Add(2 * time.Minute)
	if f, live := c.TxFee(ctx); !live || f.GasFee != "60000ugnot" {
		t.Fatalf("not refreshed: %+v", f)
	}
	// RPC down after expiry: fallback 20000ugnot, retried after 30s.
	body.Store("")
	now = now.Add(6 * time.Minute)
	if f, live := c.TxFee(ctx); live || f.GasFee != "20000ugnot" {
		t.Fatalf("fallback %+v %v", f, live)
	}
	h := atomic.LoadInt32(&hits)
	now = now.Add(10 * time.Second)
	c.TxFee(ctx)
	if atomic.LoadInt32(&hits) != h {
		t.Fatal("failed read retried before 30s")
	}
	body.Store(`{"gas":"1000","price":"1ugnot"}`)
	now = now.Add(30 * time.Second)
	if f, live := c.TxFee(ctx); !live || f.GasFee != "20000ugnot" {
		t.Fatalf("recovery %+v %v", f, live)
	}
}

func TestGasPriceRejectsJunk(t *testing.T) {
	for _, s := range []string{`{"gas":"0","price":"1ugnot"}`, `{"gas":"1000","price":"1foo"}`, `{"gas":"1000","price":"0ugnot"}`, `nope`, `{"gas":"-1","price":"1ugnot"}`} {
		var body atomic.Value
		var hits int32
		body.Store(s)
		srv := gasServer(t, &body, &hits)
		c := &Client{RPC: srv.URL}
		if gp, err := c.GasPrice(context.Background()); err == nil {
			t.Errorf("%s accepted: %+v", s, gp)
		}
		if f, live := c.TxFee(context.Background()); live || f.GasFee != "20000ugnot" {
			t.Errorf("%s: fee %+v live %v", s, f, live)
		}
		srv.Close()
	}
}
