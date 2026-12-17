// Package httpapi serves the gateway's HTTP routes.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
)

const wellKnown = "/.well-known/agent-card.json"

// Server holds the gateway's dependencies.
type Server struct {
	Chain    *chain.Client
	Resolver *cards.Resolver
	Log      *slog.Logger
	MCP      http.Handler // serves /mcp/{realm...}; nil = not mounted
	A2A      http.Handler // serves /a2a/{realm...}; nil = not mounted
}

// Handler returns the routed, logged handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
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
	return s.logged(mux)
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

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	cors(w)
	network, err := s.Chain.Status(r.Context())
	if err != nil {
		s.Log.Warn("healthz failed", "err", err)
		writeErr(w, http.StatusBadGateway, "chain unreachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chainId": network})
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
