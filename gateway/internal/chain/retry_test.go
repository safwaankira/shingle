package chain

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// T09 pre-step 3: cold-start calls retry with backoff, at most 5 attempts.
func TestRetryColdStart(t *testing.T) {
	old := ColdStartDelays
	t.Cleanup(func() { ColdStartDelays = old })
	if len(old) != 4 || old[0] != time.Second || old[1] != 2*time.Second || old[2] != 4*time.Second || old[3] != 8*time.Second {
		t.Fatalf("delays %v, want 1s 2s 4s 8s", old)
	}
	ColdStartDelays = []time.Duration{time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond, 8 * time.Millisecond}
	boom := errors.New("cold")

	n := 0
	err := RetryColdStart(context.Background(), func(context.Context) error {
		n++
		if n < 5 {
			return boom
		}
		return nil
	})
	if err != nil || n != 5 {
		t.Fatalf("succeeds on 5th: err %v, attempts %d", err, n)
	}

	n = 0
	err = RetryColdStart(context.Background(), func(context.Context) error { n++; return boom })
	if !errors.Is(err, boom) || n != 5 {
		t.Fatalf("always failing: err %v, attempts %d; want boom after 5", err, n)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n = 0
	err = RetryColdStart(ctx, func(context.Context) error { n++; return boom })
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatalf("cancelled: err %v, attempts %d", err, n)
	}
}

// T09 pre-step 3: a real first RPC call that times out is retried.
func TestRetryColdStartRPC(t *testing.T) {
	old := ColdStartDelays
	t.Cleanup(func() { ColdStartDelays = old })
	ColdStartDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
	calls := 0
	c := newTestClient(t, func() (int, []byte) {
		calls++
		if calls < 3 {
			return 504, nil
		}
		return 200, []byte(`{"jsonrpc":"2.0","id":1,"result":{"node_info":{"network":"gnoland-1"}}}`)
	})
	var net string
	err := RetryColdStart(context.Background(), func(ctx context.Context) error {
		var err error
		net, err = c.Status(ctx)
		return err
	})
	if err != nil || net != "gnoland-1" {
		t.Fatalf("status %q, err %v after %d calls", net, err, calls)
	}
}

func newTestClient(t *testing.T, h func() (int, []byte)) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, body := h()
		w.WriteHeader(code)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return &Client{RPC: srv.URL, Gnoweb: srv.URL, ChainID: "gnoland-1", HTTP: srv.Client()}
}
