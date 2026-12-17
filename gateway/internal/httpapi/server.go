// Package httpapi serves the gateway's HTTP routes.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/ratelimit"
)

const wellKnown = "/.well-known/agent-card.json"

// GET limits (R2 finding 4).
const (
	GetPerMin      = 120             // GET requests per minute per client key
	healthzTTL     = 5 * time.Second // /healthz answers from cache this long
	healthzTimeout = 5 * time.Second // one health check's chain call
)

// Server holds the gateway's dependencies.
type Server struct {
	Chain    *chain.Client
	Resolver *cards.Resolver
	Log      *slog.Logger
	Web      fs.FS        // install page files (index.html, assets); nil = no page
	MCP      http.Handler // serves /mcp/{realm...}; nil = not mounted
	A2A      http.Handler // serves /a2a/{realm...}; nil = not mounted
	// TrustFlyClientIP keys the GET limiter on Fly-Client-IP (on Fly only).
	TrustFlyClientIP bool
	Now              func() time.Time // nil = time.Now

	once   sync.Once
	getLim *ratelimit.Limiter
	web    *webAssets
	hmu    sync.Mutex
	health healthCache
}

type healthCache struct {
	at      time.Time
	status  int
	body    any
	present bool
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Handler returns the routed, logged handler.
func (s *Server) Handler() http.Handler {
	s.once.Do(func() {
		s.getLim = &ratelimit.Limiter{PerMin: GetPerMin, Now: s.now}
		if s.Web != nil {
			wa, err := newWebAssets(s.Web)
			if err != nil {
				s.Log.Error("install page unavailable", "err", err)
			} else {
				s.web = wa
			}
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sign/{realm...}", s.getSign)
	if s.web != nil {
		mux.HandleFunc("GET /{$}", s.getIndex)
		mux.HandleFunc("GET /assets/{file...}", s.getAsset)
	}
	mux.HandleFunc("GET /card/{realm...}", s.getCard)
	mux.HandleFunc("GET /r/{rest...}", s.getWellKnownUnder)
	mux.HandleFunc("GET "+wellKnown, s.getWellKnownQuery)
	mux.HandleFunc("GET /healthz", s.healthz)
	if s.MCP != nil {
		mux.Handle("/mcp/{realm...}", s.MCP)
	}
	if s.A2A != nil {
		mux.Handle("/a2a/{realm...}", s.A2A)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	return s.logged(s.limitGET(mux))
}

// limitGET rate-limits GET and HEAD requests outside /mcp/ and /a2a/ (those
// have their own limiters) and /healthz (cached; Fly's health check must not
// be starved by a GET flood).
func (s *Server) limitGET(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			!strings.HasPrefix(r.URL.Path, "/mcp/") && !strings.HasPrefix(r.URL.Path, "/a2a/") && r.URL.Path != "/healthz" &&
			!s.getLim.Allow(ratelimit.ClientKey(r, s.TrustFlyClientIP)) {
			w.Header().Set("Retry-After", "30")
			writeErr(w, http.StatusTooManyRequests, "rate limit: 120 requests per minute")
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) getCard(w http.ResponseWriter, r *http.Request) {
	cors(w)
	c, ok := s.resolve(w, r, r.PathValue("realm"))
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, struct {
		Trust  string          `json:"trust"`
		Source string          `json:"source"`
		Card   json.RawMessage `json:"card"`
	}{c.Trust, c.Source, c.JSON})
}

// getWellKnownUnder serves /r/{realm}/.well-known/agent-card.json.
func (s *Server) getWellKnownUnder(w http.ResponseWriter, r *http.Request) {
	cors(w)
	rest := r.PathValue("rest")
	realm, ok := strings.CutSuffix(rest, wellKnown)
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.bareCard(w, r, realm)
}

// getWellKnownQuery serves /.well-known/agent-card.json?realm=...
func (s *Server) getWellKnownQuery(w http.ResponseWriter, r *http.Request) {
	cors(w)
	realm := r.URL.Query().Get("realm")
	if realm == "" {
		writeErr(w, http.StatusBadRequest, "realm query parameter required")
		return
	}
	s.bareCard(w, r, realm)
}

func (s *Server) bareCard(w http.ResponseWriter, r *http.Request, realm string) {
	c, ok := s.resolve(w, r, realm)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(c.JSON)
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request, realm string) (cards.Card, bool) {
	c, err := s.Resolver.Resolve(r.Context(), realm)
	switch {
	case err == nil:
		return c, true
	case errors.Is(err, cards.ErrInvalidPath):
		writeErr(w, http.StatusBadRequest, "invalid realm path: want gno.land/r/<namespace>/<name>[/...]")
	case errors.Is(err, cards.ErrNotFound):
		writeErr(w, http.StatusNotFound, "realm not found")
	default:
		// Never echo chain errors: they can carry traces.
		s.Log.Warn("resolve failed", "realm", realm, "err", err)
		writeErr(w, http.StatusBadGateway, "chain query failed")
	}
	return cards.Card{}, false
}

// healthz checks the chain at most once per healthzTTL, on a detached
// context (a caller hanging up can't fail the check). A cancelled-context
// error is never cached.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	cors(w)
	s.hmu.Lock()
	defer s.hmu.Unlock()
	now := s.now()
	if !s.health.present || now.Sub(s.health.at) >= healthzTTL || now.Before(s.health.at) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), healthzTimeout)
		network, err := s.Chain.Status(ctx)
		cancel()
		switch {
		case errors.Is(err, context.Canceled):
			s.Log.Warn("healthz cancelled", "err", err)
			writeErr(w, http.StatusServiceUnavailable, "health check cancelled")
			return
		case err != nil:
			s.Log.Warn("healthz failed", "err", err)
			s.health = healthCache{at: now, status: http.StatusBadGateway, body: map[string]string{"error": "chain unreachable"}, present: true}
		default:
			s.health = healthCache{at: now, status: http.StatusOK, body: map[string]any{"ok": true, "chainId": network}, present: true}
		}
	}
	writeJSON(w, s.health.status, s.health.body)
}

func cors(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (sw *statusWriter) Unwrap() http.ResponseWriter { return sw.ResponseWriter }

func (sw *statusWriter) WriteHeader(code int) {
	sw.status = code
	sw.ResponseWriter.WriteHeader(code)
}

// logged logs method, path, status and duration. No IPs.
func (s *Server) logged(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(sw, r)
		s.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}
