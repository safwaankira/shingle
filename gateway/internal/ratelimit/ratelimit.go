// Package ratelimit is the gateway's one request limiter: a token bucket
// per client key (IPv4 address, or IPv6 /64), refilled continuously, in a
// bounded LRU table. Every operation is O(1).
//
// When the table is full, the least recently used idle key (bucket fully
// refilled) among the TailWindow oldest keys is evicted. If none of them is
// idle the table is saturated and a new key is refused: a flood of fresh
// addresses can't flush the buckets of clients that are being limited.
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

// TailWindow is how many of the oldest keys are checked for an idle one
// before a new key is refused on a full table.
const TailWindow = 16

// Limiter allows PerMin requests per minute per key, or Limit requests per
// Window when Window is set. Safe for concurrent use.
type Limiter struct {
	PerMin  int
	Limit   int              // with Window: Limit requests per Window
	Window  time.Duration    // 0 = one minute, Limit = PerMin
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

// rates returns the bucket size and its refill per second.
func (l *Limiter) rates() (size, perSec float64) {
	if l.Window > 0 {
		return float64(l.Limit), float64(l.Limit) / l.Window.Seconds()
	}
	return float64(l.PerMin), float64(l.PerMin) / 60
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// refill brings b up to now. Caller holds mu.
func refill(b *bucket, now time.Time, size, perSec float64) {
	if d := now.Sub(b.last); d > 0 {
		b.tokens = min(size, b.tokens+d.Seconds()*perSec)
	}
	b.last = now
}

// Allow takes one token from key's bucket.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.items == nil {
		l.items = map[string]*list.Element{}
		l.lru = list.New()
	}
	size, perSec := l.rates()
	if el, ok := l.items[key]; ok {
		b := el.Value.(*bucket)
		refill(b, now, size, perSec)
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
		var idle *list.Element
		el := l.lru.Back()
		for i := 0; i < TailWindow && el != nil; i++ {
			ob := el.Value.(*bucket)
			if ob.tokens+now.Sub(ob.last).Seconds()*perSec >= size {
				idle = el
				break
			}
			el = el.Prev()
		}
		if idle == nil {
			return false // saturated: every key in the tail is still active
		}
		l.lru.Remove(idle)
		delete(l.items, idle.Value.(*bucket).key)
	}
	l.items[key] = l.lru.PushFront(&bucket{key: key, tokens: size - 1, last: now})
	return size >= 1
}

// Refund gives one token back to key (for a request that did no work). A
// bucket that is full again is dropped, so no empty entry is left behind.
func (l *Limiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	el, ok := l.items[key]
	if !ok {
		return
	}
	size, perSec := l.rates()
	b := el.Value.(*bucket)
	refill(b, l.now(), size, perSec)
	b.tokens = min(size, b.tokens+1)
	if b.tokens >= size {
		l.lru.Remove(el)
		delete(l.items, key)
	}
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
