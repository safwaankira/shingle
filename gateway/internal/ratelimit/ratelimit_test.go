package ratelimit

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.9":          "203.0.113.9",
		"::ffff:203.0.113.9":   "203.0.113.9",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"[2001:db8:1:2::99]":   "2001:db8:1:2::/64",
		"2001:db8:1:3::1":      "2001:db8:1:3::/64",
		"not-an-ip":            "not-an-ip",
	} {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientKeyFlyOnlyWhenTrusted(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "198.51.100.1:5"
	r.Header.Set("Fly-Client-IP", "2001:db8::7")
	if k := ClientKey(r, false); k != "198.51.100.1" {
		t.Fatalf("untrusted: %q", k)
	}
	if k := ClientKey(r, true); k != "2001:db8::/64" {
		t.Fatalf("trusted: %q", k)
	}
}

func TestRefill(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := &Limiter{PerMin: 60, Now: func() time.Time { return now }}
	for i := 0; i < 60; i++ {
		if !l.Allow("a") {
			t.Fatalf("request %d limited", i+1)
		}
	}
	if l.Allow("a") {
		t.Fatal("61st allowed")
	}
	now = now.Add(time.Second)
	if !l.Allow("a") || l.Allow("a") {
		t.Fatal("refill not 1/s")
	}
}

func TestSaturationAndIdleEviction(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := &Limiter{PerMin: 60, MaxKeys: 100, Now: func() time.Time { return now }}
	for i := 0; i < 100; i++ {
		l.Allow(fmt.Sprint(i))
	}
	if l.Allow("new") {
		t.Fatal("new key admitted while every key is active")
	}
	if !l.Allow("5") {
		t.Fatal("existing key refused")
	}
	now = now.Add(time.Minute)
	if !l.Allow("new") {
		t.Fatal("idle LRU key not evicted")
	}
	if l.Len() != 100 {
		t.Fatalf("len %d", l.Len())
	}
}

func BenchmarkAllowFull(b *testing.B) {
	l := New(60)
	for i := 0; i < MaxKeys; i++ {
		l.Allow(fmt.Sprint(i))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Allow(fmt.Sprint(i % (2 * MaxKeys)))
	}
}
