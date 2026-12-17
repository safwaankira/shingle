package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// Providers, in order. Prices are nano-USD per token (= USD per 1M tokens × 1000).
//
// NEAR AI Cloud: base URL from https://docs.near.ai/cloud/guides/openai-compatibility.md;
// model and prices from GET https://cloud-api.near.ai/v1/models (and the
// catalog https://near.ai/models), checked 2026-12-17:
// google/gemini-2.5-flash-lite $0.10 in / $0.40 out per 1M tokens.
//
// DeepSeek: https://api-docs.deepseek.com/quick_start/pricing, checked
// 2026-12-17. The page no longer lists `deepseek-chat`; the closest listed
// model (deepseek-flash) costs, at peak, $0.30 in (cache miss) / $1.20 out per
// 1M tokens. Those peak prices are used here.
const (
	NearAIBaseURL = "https://cloud-api.near.ai/v1"
	NearAIModel   = "google/gemini-2.5-flash-lite"
	nearAIInNano  = 100
	nearAIOutNano = 400

	DeepSeekBaseURL = "https://api.deepseek.com"
	DeepSeekModel   = "deepseek-chat"
	deepSeekInNano  = 300
	deepSeekOutNano = 1200

	MaxOutputTokens  = 4096
	ModelTimeout     = 60 * time.Second
	maxModelBody     = 1 << 20
	ProviderCooldown = time.Hour // a provider answering 401 or 402 is skipped this long
)

// Provider is one OpenAI-compatible chat endpoint.
type Provider struct {
	Name    string
	BaseURL string
	Model   string
	Key     string
	InNano  int64 // nano-USD per input token
	OutNano int64 // nano-USD per output token
}

// NearAI returns the NEAR AI Cloud provider for key.
func NearAI(key string) Provider {
	return Provider{Name: "nearai", BaseURL: NearAIBaseURL, Model: NearAIModel, Key: key, InNano: nearAIInNano, OutNano: nearAIOutNano}
}

// DeepSeek returns the DeepSeek provider for key.
func DeepSeek(key string) Provider {
	return Provider{Name: "deepseek", BaseURL: DeepSeekBaseURL, Model: DeepSeekModel, Key: key, InNano: deepSeekInNano, OutNano: deepSeekOutNano}
}

// Reply is one completed call.
type Reply struct {
	Text      string
	Provider  string
	Model     string
	InTokens  int64
	OutTokens int64
	CostNano  int64
}

// Spend is the model budget (caps.Caps): the worst case is reserved before
// each call and settled with the billed cost after.
type Spend interface {
	ReserveModel(worstNano int64) error
	SettleModel(reservedNano, actualNano int64) error
}

// Model is what the worker needs from a chat model.
type Model interface {
	Complete(ctx context.Context, system, user string) (Reply, error)
}

// ChatClient calls providers in order until one answers. A provider that
// answers HTTP 401 or 402 (bad key, no balance) is marked unavailable for
// ProviderCooldown and logged once; the next provider is tried.
type ChatClient struct {
	Providers []Provider
	Spend     Spend
	HTTP      *http.Client
	Log       *slog.Logger
	Now       func() time.Time // default time.Now

	mu   sync.Mutex
	down map[string]time.Time // provider name -> unavailable until
}

// statusError is a non-200 reply from a provider.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("status %d", e.code) }

func (c *ChatClient) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// available reports whether p is not in its cooldown.
func (c *ChatClient) available(p Provider) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.now().Before(c.down[p.Name])
}

// markDown starts p's cooldown and logs it (once per cooldown).
func (c *ChatClient) markDown(p Provider, code int) {
	c.mu.Lock()
	if c.down == nil {
		c.down = map[string]time.Time{}
	}
	until := c.now().Add(ProviderCooldown)
	c.down[p.Name] = until
	c.mu.Unlock()
	log := c.Log
	if log == nil {
		log = slog.Default()
	}
	log.Warn("model provider unavailable; skipping it for 1 hour", "provider", p.Name, "status", code, "until", until.UTC().Format(time.RFC3339))
}

// ErrNoProvider means no provider is configured.
var ErrNoProvider = errors.New("model: no provider configured")

// WorstCaseNano is the most a call can cost: the prompt at one token per
// byte (no tokenizer gives more) plus message overhead, and a full
// MaxOutputTokens reply.
func (p Provider) WorstCaseNano(system, user string) int64 {
	in := int64(len(system)+len(user)) + 16
	return in*p.InNano + MaxOutputTokens*p.OutNano
}

// Complete asks each provider in turn. The budget is checked before every
// call against its worst case; the real cost (from returned usage) is
// recorded after.
func (c *ChatClient) Complete(ctx context.Context, system, user string) (Reply, error) {
	if len(c.Providers) == 0 {
		return Reply{}, ErrNoProvider
	}
	var errs []string
	for _, p := range c.Providers {
		if p.Key == "" {
			continue
		}
		if !c.available(p) {
			errs = append(errs, p.Name+": unavailable (cooling down after 401/402)")
			continue
		}
		worst := p.WorstCaseNano(system, user)
		if err := c.Spend.ReserveModel(worst); err != nil {
			return Reply{}, err
		}
		r, billed, err := c.call(ctx, p, system, user)
		if serr := c.Spend.SettleModel(worst, billed); serr != nil && err == nil {
			err = serr
		}
		if err == nil {
			return r, nil
		}
		var se statusError
		if errors.As(err, &se) && (se.code == http.StatusUnauthorized || se.code == http.StatusPaymentRequired) {
			c.markDown(p, se.code)
		}
		errs = append(errs, p.Name+": "+err.Error())
	}
	if len(errs) == 0 {
		return Reply{}, ErrNoProvider
	}
	return Reply{}, errors.New("model: all providers failed: " + strings.Join(errs, "; "))
}

// call makes one request. billed is what to charge: the real cost from
// usage, the worst case when the call timed out, the reply was unreadable or
// usage was missing or zero, and 0 when the provider refused the request.
func (c *ChatClient) call(ctx context.Context, p Provider, system, user string) (r Reply, billed int64, err error) {
	worst := p.WorstCaseNano(system, user)
	body, _ := json.Marshal(map[string]any{
		"model": p.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature":     0,
		"max_tokens":      MaxOutputTokens,
		"response_format": map[string]string{"type": "json_object"},
	})
	ctx, cancel := context.WithTimeout(ctx, ModelTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Reply{}, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Key)
	hc := c.HTTP
	if hc == nil {
		hc = chain.NewHTTPClient()
	}
	resp, err := hc.Do(req)
	if err != nil {
		// Transport errors from net/http never include headers, so the key
		// can't leak here; keep only the class of error anyway.
		if ctx.Err() != nil {
			// It may have run (and been billed) upstream.
			return Reply{}, worst, errors.New("timeout")
		}
		return Reply{}, 0, errors.New("request failed")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxModelBody))
	if err != nil {
		return Reply{}, worst, errors.New("read failed")
	}
	if resp.StatusCode != http.StatusOK {
		return Reply{}, 0, statusError{resp.StatusCode}
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Choices) == 0 {
		// The call may have been billed: count the worst case.
		return Reply{}, worst, errors.New("bad response")
	}
	r = Reply{Text: out.Choices[0].Message.Content, Provider: p.Name, Model: p.Model}
	if out.Usage == nil || out.Usage.Prompt <= 0 && out.Usage.Completion <= 0 {
		r.CostNano = worst
	} else {
		r.InTokens, r.OutTokens = out.Usage.Prompt, out.Usage.Completion
		r.CostNano = r.InTokens*p.InNano + r.OutTokens*p.OutNano
	}
	if out.Model != "" {
		r.Model = out.Model
	}
	return r, r.CostNano, nil
}
