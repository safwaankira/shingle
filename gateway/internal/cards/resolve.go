// Package cards resolves the best A2A agent card for a realm path, with its
// trust level: the realm's own `:agent-card` (VERIFIED), the registry's
// stored card (APPROVED or DRAFT), or an auto card from $help&json
// (UNVERIFIED).
package cards

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// Trust levels (SPEC decision 13).
const (
	Verified   = "VERIFIED"
	Approved   = "APPROVED"
	Draft      = "DRAFT"
	Unverified = "UNVERIFIED"
)

// Sources.
const (
	SourceRealm    = "realm"
	SourceRegistry = "registry"
	SourceAuto     = "auto"
)

const (
	realmPrefix   = "gno.land/r/"
	maxPathLen    = 200
	maxCardBytes  = 64 << 10
	ttlShort      = 60 * time.Second
	ttlUnverified = 10 * time.Minute
	ttlNotFound   = 30 * time.Second
	cacheMax      = 500
)

// DefaultPublicURL is the gateway's public base, used in auto cards'
// supportedInterfaces (same as the package's default).
const DefaultPublicURL = "https://shingle-tavern.fly.dev"

// Errors. Anything else Resolve returns is an upstream failure (502).
var (
	ErrInvalidPath = errors.New("invalid realm path")
	ErrNotFound    = errors.New("realm not found")
)

// Card is a resolved card.
type Card struct {
	Trust     string
	JSON      json.RawMessage
	Source    string
	FetchedAt time.Time
}

// Resolver resolves and caches cards.
type Resolver struct {
	Chain     *chain.Client
	PublicURL string
	Now       func() time.Time
	Log       *slog.Logger

	mu       sync.Mutex
	lru      *list.List // front = most recent; values are *entry
	items    map[string]*list.Element
	inflight map[string]*call
}

// call is one in-flight resolution shared by concurrent callers.
type call struct {
	done chan struct{}
	card Card
	err  error
}

type entry struct {
	path     string
	card     Card
	notFound bool
	expires  time.Time
}

// New returns a Resolver for c.
func New(c *chain.Client) *Resolver {
	return &Resolver{Chain: c, PublicURL: DefaultPublicURL, Now: time.Now, Log: slog.Default()}
}

func (r *Resolver) publicURL() string {
	if r.PublicURL == "" {
		return DefaultPublicURL
	}
	return r.PublicURL
}

// ValidPath reports whether p is gno.land/r/ followed by at least 2
// segments, each [a-z][a-z0-9]*([_-][a-z0-9]+)*, at most 200 bytes.
// Same grammar as the registry's pathError.
func ValidPath(p string) bool {
	if !strings.HasPrefix(p, realmPrefix) || len(p) > maxPathLen {
		return false
	}
	segs := strings.Split(p[len(realmPrefix):], "/")
	if len(segs) < 2 {
		return false
	}
	for _, s := range segs {
		if !validSegment(s) {
			return false
		}
	}
	return true
}

func validSegment(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	afterSep := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			afterSep = false
		case c == '_' || c == '-':
			if afterSep {
				return false
			}
			afterSep = true
		default:
			return false
		}
	}
	return !afterSep
}

// Resolve returns the best card for realmPath.
func (r *Resolver) Resolve(ctx context.Context, realmPath string) (Card, error) {
	if !ValidPath(realmPath) {
		return Card{}, ErrInvalidPath
	}
	if c, nf, ok := r.cached(realmPath); ok {
		if nf {
			return Card{}, ErrNotFound
		}
		return c, nil
	}
	// Singleflight: concurrent misses for one path share one lookup.
	r.mu.Lock()
	if r.inflight == nil {
		r.inflight = map[string]*call{}
	}
	if cl, ok := r.inflight[realmPath]; ok {
		r.mu.Unlock()
		select {
		case <-cl.done:
			return cl.card, cl.err
		case <-ctx.Done():
			return Card{}, ctx.Err()
		}
	}
	cl := &call{done: make(chan struct{})}
	r.inflight[realmPath] = cl
	r.mu.Unlock()

	// The shared lookup is not tied to the first caller's cancellation.
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	cl.card, cl.err = r.resolve(lctx, realmPath)
	cancel()
	switch {
	case cl.err == nil:
		r.store(realmPath, cl.card, false)
	case errors.Is(cl.err, ErrNotFound):
		r.store(realmPath, Card{}, true)
	}
	r.mu.Lock()
	delete(r.inflight, realmPath)
	r.mu.Unlock()
	close(cl.done)
	return cl.card, cl.err
}

// Warm resolves each path once, in order, so their cards are cached before
// the first visitor asks. Failures are logged and skipped. It returns how
// many paths resolved.
func (r *Resolver) Warm(ctx context.Context, paths []string) int {
	n := 0
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		c, err := r.Resolve(ctx, p)
		if err != nil {
			if r.Log != nil {
				r.Log.Warn("warm: resolve failed", "realm", p, "err", err)
			}
			continue
		}
		n++
		if r.Log != nil {
			r.Log.Info("warm: card cached", "realm", p, "trust", c.Trust)
		}
	}
	return n
}

// Forget drops path from the cache (e.g. after its card changed).
func (r *Resolver) Forget(p string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if el, ok := r.items[p]; ok {
		r.lru.Remove(el)
		delete(r.items, p)
	}
}

func (r *Resolver) resolve(ctx context.Context, realmPath string) (Card, error) {
	now := r.Now()

	// (1) The realm's own card. Chain errors here (no Render, Render panics
	// on unknown paths, no such package) just mean "no own card".
	out, err := r.Chain.QRender(ctx, realmPath, "agent-card")
	switch {
	case err == nil:
		if js, ok := sanitizeCard(out, realmPath, r.publicURL()); ok {
			return Card{Trust: Verified, JSON: js, Source: SourceRealm, FetchedAt: now}, nil
		}
	case chain.IsChainError(err):
		r.Log.Debug("no own card", "realm", realmPath, "err", err)
	default:
		return Card{}, err
	}

	// (2) The registry's stored card. A missing registry package (not yet
	// deployed on this chain) is "no stored card"; other chain errors fail.
	if r.Chain.Registry != "" {
		c, found, err := r.fromRegistry(ctx, realmPath, now)
		if err != nil {
			return Card{}, err
		}
		if found {
			return c, nil
		}
	}

	// (3) Auto card from $help&json.
	doc, err := r.Chain.HelpJSON(ctx, realmPath)
	if errors.Is(err, chain.ErrNotFound) {
		return Card{}, ErrNotFound
	}
	if err != nil {
		return Card{}, err
	}
	chainID := r.Chain.ChainID
	if chainID == "" {
		chainID = doc.ChainID
	}
	raw, err := AutoCard(realmPath, chainID, r.publicURL(), doc)
	if err != nil {
		return Card{}, err
	}
	js, ok := sanitizeCard(string(raw), realmPath, r.publicURL())
	if !ok {
		return Card{}, errors.New("auto card failed its own checks")
	}
	return Card{Trust: Unverified, JSON: js, Source: SourceAuto, FetchedAt: now}, nil
}

func (r *Resolver) fromRegistry(ctx context.Context, realmPath string, now time.Time) (Card, bool, error) {
	reg := r.Chain.Registry
	out, err := r.Chain.QRender(ctx, reg, "card/"+strings.TrimPrefix(realmPath, realmPrefix))
	if chain.IsPkgNotFound(err) {
		return Card{}, false, nil
	}
	if err != nil {
		return Card{}, false, err
	}
	if out == "" {
		return Card{}, false, nil
	}
	st, err := r.Chain.QEval(ctx, reg, `CardStatus("`+realmPath+`")`)
	if err != nil {
		return Card{}, false, err
	}
	status, err := chain.UnquoteString(st)
	if err != nil {
		return Card{}, false, err
	}
	var trust string
	switch status {
	case "approved":
		trust = Approved
	case "draft":
		trust = Draft
	default:
		return Card{}, false, nil
	}
	js, ok := sanitizeCard(out, realmPath, r.publicURL())
	if !ok {
		return Card{}, false, nil
	}
	return Card{Trust: trust, JSON: js, Source: SourceRegistry, FetchedAt: now}, true, nil
}

// requiredKeys are the A2A v1.0 AgentCard required fields.
var requiredKeys = []string{"name", "description", "supportedInterfaces", "version", "capabilities", "defaultInputModes", "defaultOutputModes", "skills"}

// ValidCardJSON reports whether s is a JSON object (≤64 KB) with every
// required A2A v1.0 AgentCard key, of the right JSON kind.
func ValidCardJSON(s string) bool {
	if len(s) == 0 || len(s) > maxCardBytes || !json.Valid([]byte(s)) {
		return false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return false
	}
	for _, k := range requiredKeys {
		v, ok := m[k]
		if !ok {
			return false
		}
		var want byte
		switch k {
		case "name", "description", "version":
			want = '"'
		case "capabilities":
			want = '{'
		default:
			want = '['
		}
		if len(v) == 0 || v[0] != want {
			return false
		}
	}
	var name string
	_ = json.Unmarshal(m["name"], &name)
	return strings.TrimSpace(name) != ""
}

func (r *Resolver) cached(p string) (Card, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		return Card{}, false, false
	}
	el, ok := r.items[p]
	if !ok {
		return Card{}, false, false
	}
	e := el.Value.(*entry)
	if !r.Now().Before(e.expires) {
		r.lru.Remove(el)
		delete(r.items, p)
		return Card{}, false, false
	}
	r.lru.MoveToFront(el)
	return e.card, e.notFound, true
}

func (r *Resolver) store(p string, c Card, notFound bool) {
	ttl := ttlShort
	switch {
	case notFound:
		ttl = ttlNotFound
	case c.Trust == Unverified:
		ttl = ttlUnverified
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[string]*list.Element{}
		r.lru = list.New()
	}
	if el, ok := r.items[p]; ok {
		el.Value = &entry{path: p, card: c, notFound: notFound, expires: r.Now().Add(ttl)}
		r.lru.MoveToFront(el)
		return
	}
	r.items[p] = r.lru.PushFront(&entry{path: p, card: c, notFound: notFound, expires: r.Now().Add(ttl)})
	for r.lru.Len() > cacheMax {
		old := r.lru.Back()
		r.lru.Remove(old)
		delete(r.items, old.Value.(*entry).path)
	}
}

// CacheLen returns the number of cached entries.
func (r *Resolver) CacheLen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lru == nil {
		return 0
	}
	return r.lru.Len()
}
