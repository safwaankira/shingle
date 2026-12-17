// Package mcp serves one MCP server per realm over Streamable HTTP
// (stateless) at /mcp/{realm path}. Tools come from the realm's resolved
// card. Read tools query the chain; write tools only build an unsigned tx.
// Nothing in this package signs or broadcasts.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// Request limits.
const (
	MaxBody     = 64 << 10
	RatePerMin  = 60
	maxLimiters = 10000
)

// Handler serves /mcp/{realm...}.
type Handler struct {
	Chain     *chain.Client
	Resolver  *cards.Resolver
	PublicURL string
	Log       *slog.Logger
	// TrustFlyClientIP uses the Fly-Client-IP header (set by Fly's proxy)
	// as the client address for rate limiting. Off: RemoteAddr.
	TrustFlyClientIP bool
	Now              func() time.Time

	once    sync.Once
	sdkH    *sdk.StreamableHTTPHandler
	limiter *limiter
}

type ctxKey struct{}

type resolved struct {
	realm string
	card  cards.Card
	tools []Tool
}

func (h *Handler) init() {
	h.once.Do(func() {
		if h.Now == nil {
			h.Now = time.Now
		}
		if h.Log == nil {
			h.Log = slog.Default()
		}
		h.limiter = &limiter{buckets: map[string]*bucket{}, now: h.Now}
		h.sdkH = sdk.NewStreamableHTTPHandler(h.server, &sdk.StreamableHTTPOptions{
			Stateless:           true,
			JSONResponse:        true,
			MaxRequestBodyBytes: MaxBody,
		})
	})
}

// ServeHTTP rate-limits, resolves the realm's card and hands the request to
// the SDK's stateless Streamable HTTP handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.init()
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if !h.limiter.allow(h.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "rate limit: 60 MCP requests per minute")
		return
	}
	if r.ContentLength > MaxBody {
		writeErr(w, http.StatusRequestEntityTooLarge, "request body over 64 KB")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)

	realm := strings.TrimPrefix(r.URL.Path, "/mcp/")
	card, err := h.Resolver.Resolve(r.Context(), realm)
	switch {
	case err == nil:
	case errors.Is(err, cards.ErrInvalidPath):
		writeErr(w, http.StatusBadRequest, "invalid realm path: want gno.land/r/<namespace>/<name>[/...]")
		return
	case errors.Is(err, cards.ErrNotFound):
		writeErr(w, http.StatusNotFound, "realm not found")
		return
	default:
		h.Log.Warn("mcp resolve failed", "realm", realm, "err", err)
		writeErr(w, http.StatusBadGateway, "chain query failed")
		return
	}
	tools, err := BuildTools(card.JSON)
	if err != nil {
		h.Log.Warn("mcp card unusable", "realm", realm, "err", err)
		writeErr(w, http.StatusBadGateway, "card unusable")
		return
	}
	ctx := context.WithValue(r.Context(), ctxKey{}, &resolved{realm: realm, card: card, tools: tools})
	h.sdkH.ServeHTTP(w, r.WithContext(ctx))
}

// server builds the per-request MCP server from the resolved card.
func (h *Handler) server(r *http.Request) *sdk.Server {
	res, ok := r.Context().Value(ctxKey{}).(*resolved)
	if !ok {
		return nil
	}
	version := cardVersion(res.card.JSON)
	s := sdk.NewServer(&sdk.Implementation{Name: "shingle-" + nameSegment(res.realm), Version: version}, &sdk.ServerOptions{
		Instructions: "Tools for the Gno realm " + res.realm + " (trust: " + res.card.Trust + "). " +
			"Read tools query the chain. Write tools never send anything: they return an unsigned transaction for a human to sign.",
	})
	env := &Env{Chain: h.Chain, Realm: res.realm, Card: res.card, PublicURL: h.publicURL()}
	registerAbout(s, env)
	for _, t := range res.tools {
		t.Register(s, env)
	}
	return s
}

func (h *Handler) publicURL() string {
	if h.PublicURL != "" {
		return h.PublicURL
	}
	return cards.DefaultPublicURL
}

func (h *Handler) clientIP(r *http.Request) string {
	if h.TrustFlyClientIP {
		if ip := strings.TrimSpace(r.Header.Get("Fly-Client-IP")); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func cardVersion(js []byte) string {
	var v struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(js, &v)
	v.Version = clean(v.Version, 32)
	if v.Version == "" {
		return "0.0.0"
	}
	return v.Version
}

// nameSegment is the last path segment, or the one before it when the last
// is a version suffix such as v0 (so .../barkeep/v0 names "barkeep").
func nameSegment(p string) string {
	segs := strings.Split(p, "/")
	last := segs[len(segs)-1]
	if len(segs) > 1 && versionSeg.MatchString(last) {
		return segs[len(segs)-2]
	}
	return last
}

var versionSeg = regexp.MustCompile(`^v[0-9]+$`)

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// limiter is an in-memory token bucket per client IP: RatePerMin tokens,
// refilled continuously.
type limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= maxLimiters {
			l.sweep(now)
		}
		b = &bucket{tokens: RatePerMin, last: now}
		l.buckets[ip] = b
	}
	b.tokens += now.Sub(b.last).Minutes() * RatePerMin
	if b.tokens > RatePerMin {
		b.tokens = RatePerMin
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// sweep drops buckets that have refilled completely (idle ≥ 1 minute).
func (l *limiter) sweep(now time.Time) {
	for ip, b := range l.buckets {
		if now.Sub(b.last) >= time.Minute {
			delete(l.buckets, ip)
		}
	}
}
