// Package ratelimit is the gateway's one request limiter: a token bucket
// per client key (IPv4 address, or IPv6 /64), refilled continuously, in a
// bounded LRU table. Every operation is O(1).
//
// When the table is full, the least recently used key is evicted only if its
// bucket has fully refilled (it is idle). Otherwise the table is saturated
// and a new key is refused: a flood of fresh addresses can't flush the
// buckets of clients that are being limited.
package ratelimit

import (
	"container/list"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// MaxKeys bounds the table.
const MaxKeys = 10_000

// Limiter allows PerMin requests per minute per key. Safe for concurrent use.
type Limiter struct {
	PerMin  int
	MaxKeys int              // 0 = MaxKeys
	Now     func() time.Time // nil = time.Now

	mu    sync.Mutex
	lru   *list.List // front = most recent; values are *bucket
	items map[string]*list.Element
}

type bucket struct {
	key    string
	tokens float64
	last   time.Time
}

// New returns a limiter for perMin requests per minute.
func New(perMin int) *Limiter { return &Limiter{PerMin: perMin} }

// Allow takes one token from key's bucket.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	if l.items == nil {
		l.items = map[string]*list.Element{}
		l.lru = list.New()
	}
	rate := float64(l.PerMin)
	if el, ok := l.items[key]; ok {
		b := el.Value.(*bucket)
		if d := now.Sub(b.last); d > 0 {
			b.tokens = min(rate, b.tokens+d.Minutes()*rate)
		}
		b.last = now
		l.lru.MoveToFront(el)
		if b.tokens < 1 {
			return false
		}
		b.tokens--
		return true
	}
	limit := l.MaxKeys
	if limit <= 0 {
		limit = MaxKeys
	}
	if l.lru.Len() >= limit {
		old := l.lru.Back()
		ob := old.Value.(*bucket)
		if ob.tokens+now.Sub(ob.last).Minutes()*rate < rate {
			return false // saturated: every key is still active
		}
		l.lru.Remove(old)
		delete(l.items, ob.key)
	}
	l.items[key] = l.lru.PushFront(&bucket{key: key, tokens: rate - 1, last: now})
	return rate >= 1
}

// Len is the number of keys held.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lru == nil {
		return 0
	}
	return l.lru.Len()
}

// ClientKey is the limiter key for r: the client IP (Fly-Client-IP only when
// trustFly, i.e. running behind Fly's proxy; else RemoteAddr), with IPv6
// addresses cut to their /64.
func ClientKey(r *http.Request, trustFly bool) string {
	raw := ""
	if trustFly {
		raw = strings.TrimSpace(r.Header.Get("Fly-Client-IP"))
	}
	if raw == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		raw = host
	}
	return Key(raw)
}

// Key normalises an IP: IPv4 (and IPv4-mapped IPv6) as is, IPv6 as its /64.
// Anything unparsable is kept, capped at 64 bytes.
func Key(ip string) string {
	p := net.ParseIP(strings.Trim(ip, "[]"))
	if p == nil {
		if len(ip) > 64 {
			ip = ip[:64]
		}
		return ip
	}
	if v4 := p.To4(); v4 != nil {
		return v4.String()
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}
