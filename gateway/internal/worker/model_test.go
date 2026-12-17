package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/caps"
)

func chatServer(t *testing.T, status int, reply string, hits *int, gotAuth *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		if gotAuth != nil {
			*gotAuth = r.Header.Get("Authorization")
		}
		var req map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		if r.URL.Path != "/chat/completions" || req["temperature"].(float64) != 0 || req["max_tokens"].(float64) != MaxOutputTokens {
			t.Errorf("bad request %s %v", r.URL.Path, req)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

const okReply = `{"model":"m1","choices":[{"message":{"content":"{\"a\":1}"}}],"usage":{"prompt_tokens":1000,"completion_tokens":200}}`

func TestCostFromUsage(t *testing.T) {
	hits := 0
	var auth string
	srv := chatServer(t, 200, okReply, &hits, &auth)
	cp, _ := caps.Open(t.TempDir(), nil)
	c := &ChatClient{Spend: cp, Providers: []Provider{{Name: "near", BaseURL: srv.URL, Model: "m1", Key: "k1", InNano: 100, OutNano: 400}}}
	r, err := c.Complete(context.Background(), "sys", "user")
	if err != nil {
		t.Fatal(err)
	}
	if r.CostNano != 1000*100+200*400 || r.InTokens != 1000 || r.OutTokens != 200 || r.Text != `{"a":1}` {
		t.Fatalf("reply %+v", r)
	}
	if auth != "Bearer k1" {
		t.Fatalf("auth %q", auth)
	}
	if got := cp.Snapshot().ModelNano; got != 180_000 {
		t.Fatalf("recorded %d", got)
	}
}

func TestFallbackToSecondProvider(t *testing.T) {
	h1, h2 := 0, 0
	bad := chatServer(t, 500, `{}`, &h1, nil)
	good := chatServer(t, 200, okReply, &h2, nil)
	cp, _ := caps.Open(t.TempDir(), nil)
	c := &ChatClient{Spend: cp, Providers: []Provider{
		{Name: "near", BaseURL: bad.URL, Key: "k1", InNano: 100, OutNano: 400},
		{Name: "deepseek", BaseURL: good.URL, Key: "k2", InNano: 300, OutNano: 1200},
	}}
	r, err := c.Complete(context.Background(), "s", "u")
	if err != nil || r.Provider != "deepseek" || h1 != 1 || h2 != 1 {
		t.Fatalf("r=%+v err=%v hits %d %d", r, err, h1, h2)
	}
}

func TestRefusesBeforeCallingWhenWorstCaseExceedsCap(t *testing.T) {
	hits := 0
	srv := chatServer(t, 200, okReply, &hits, nil)
	cp, _ := caps.Open(t.TempDir(), nil)
	p := Provider{Name: "near", BaseURL: srv.URL, Key: "k", InNano: 100, OutNano: 400}
	worst := p.WorstCaseNano("s", "u")
	_ = cp.AddModel(caps.ModelNanoUSD - worst + 1)
	c := &ChatClient{Spend: cp, Providers: []Provider{p}}
	if _, err := c.Complete(context.Background(), "s", "u"); !errors.Is(err, caps.ErrCap) {
		t.Fatalf("err = %v", err)
	}
	if hits != 0 {
		t.Fatal("provider called past the cap")
	}
}

func TestErrorsNeverContainKey(t *testing.T) {
	hits := 0
	srv := chatServer(t, 401, `{"error":"bad key sk-secret"}`, &hits, nil)
	cp, _ := caps.Open(t.TempDir(), nil)
	c := &ChatClient{Spend: cp, Providers: []Provider{{Name: "near", BaseURL: srv.URL, Key: "sk-secret", InNano: 1, OutNano: 1}}}
	_, err := c.Complete(context.Background(), "s", "u")
	if err == nil || strings.Contains(err.Error(), "sk-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestWorstCaseIncludes4kOutput(t *testing.T) {
	p := NearAI("k")
	if w := p.WorstCaseNano("", ""); w < MaxOutputTokens*nearAIOutNano {
		t.Fatalf("worst %d", w)
	}
}

func TestPaymentRequiredCoolsDownForAnHour(t *testing.T) {
	for _, code := range []int{401, 402} {
		h1, h2 := 0, 0
		ds := chatServer(t, code, `{"error":{"message":"Insufficient Balance"}}`, &h1, nil)
		near := chatServer(t, 200, okReply, &h2, nil)
		var logs strings.Builder
		now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
		cp, _ := caps.Open(t.TempDir(), nil)
		c := &ChatClient{Spend: cp, Log: slog.New(slog.NewTextHandler(&logs, nil)), Now: func() time.Time { return now },
			Providers: []Provider{{Name: "deepseek", BaseURL: ds.URL, Key: "k"}, {Name: "nearai", BaseURL: near.URL, Key: "k2"}}}
		for i := 0; i < 3; i++ {
			if _, err := c.Complete(context.Background(), "s", "u"); err != nil {
				t.Fatalf("%d call %d: %v", code, i, err)
			}
			now = now.Add(20 * time.Minute) // calls at +0, +20, +40 min
		}
		if h1 != 1 || h2 != 3 {
			t.Fatalf("%d: provider hits %d / %d", code, h1, h2)
		}
		if n := strings.Count(logs.String(), "provider unavailable"); n != 1 {
			t.Fatalf("%d: logged %d times", code, n)
		}
		_, _ = c.Complete(context.Background(), "s", "u") // +60 min: cooldown over
		if h1 != 2 {
			t.Fatalf("%d: not retried after the hour (hits %d)", code, h1)
		}
	}
}

func TestServerErrorDoesNotCoolDown(t *testing.T) {
	h1 := 0
	ds := chatServer(t, 500, `{}`, &h1, nil)
	cp, _ := caps.Open(t.TempDir(), nil)
	c := &ChatClient{Spend: cp, Providers: []Provider{{Name: "deepseek", BaseURL: ds.URL, Key: "k"}}}
	for i := 0; i < 2; i++ {
		if _, err := c.Complete(context.Background(), "s", "u"); err == nil {
			t.Fatal("want error")
		}
	}
	if h1 != 2 {
		t.Fatalf("hits %d", h1)
	}
}
