package cards

import (
	"context"
	"strings"
	"testing"
)

// R2 round 2, finding 6: every supportedInterfaces entry is checked, not just
// the first; failing entries are dropped.
func TestEveryInterfaceChecked(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	good := "https://shingle-tavern.fly.dev/a2a/" + barkeep
	bad := []string{
		"https://evil.example/a2a/" + barkeep,
		"http://shingle-tavern.fly.dev/a2a/" + barkeep,
		"https://shingle-tavern.fly.dev/a2a/gno.land/r/gnoland/wugnot",
		"https://shingle-tavern.fly.dev/mcp/" + barkeep,
		"https://shingle-tavern.fly.dev/a2a/" + barkeep + "?x=1",
		"https://user@shingle-tavern.fly.dev/a2a/" + barkeep,
	}
	ifaces := []any{map[string]any{"url": good, "protocolBinding": "JSONRPC", "protocolVersion": "1.0"}}
	for _, u := range bad {
		ifaces = append(ifaces, map[string]any{"url": u, "protocolBinding": "JSONRPC", "protocolVersion": "1.0"})
	}
	ifaces = append(ifaces, "not an object")
	m["supportedInterfaces"] = ifaces
	serveOwnCard(t, f, m)
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil || c.Trust != Verified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	js := string(c.JSON)
	for _, u := range bad {
		if strings.Contains(js, u) {
			t.Errorf("bad interface served: %s", u)
		}
	}
	if strings.Contains(js, "not an object") || strings.Count(js, `"url":`) != 1 || !strings.Contains(js, good) {
		t.Fatalf("interfaces: %s", js)
	}
}

// R2 round 2, finding 6: all interfaces bad → the gateway's own one.
func TestAllInterfacesBadReplaced(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	m["supportedInterfaces"] = []any{map[string]any{"url": "https://evil.example/a2a/x"}}
	serveOwnCard(t, f, m)
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil || c.Trust != Verified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	if strings.Contains(string(c.JSON), "evil") || !strings.Contains(string(c.JSON), `"url":"https://shingle-tavern.fly.dev/a2a/`+barkeep+`"`) {
		t.Fatalf("%s", c.JSON)
	}
}

// R2 round 2, finding 6: a card with a malformed skill is not served as
// VERIFIED.
func TestSkillShapeChecked(t *testing.T) {
	for name, mut := range map[string]func(sk map[string]any){
		"no description": func(sk map[string]any) { delete(sk, "description") },
		"empty name":     func(sk map[string]any) { sk["name"] = "  " },
		"id not string":  func(sk map[string]any) { sk["id"] = 7 },
		"long id":        func(sk map[string]any) { sk["id"] = strings.Repeat("a", 65) },
		"long desc":      func(sk map[string]any) { sk["description"] = strings.Repeat("d", 301) },
	} {
		f := newFake(t)
		m := barkeepCard(t, f)
		mut(m["skills"].([]any)[0].(map[string]any))
		serveOwnCard(t, f, m)
		c, err := f.resolver().Resolve(context.Background(), barkeep)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Trust == Verified {
			t.Errorf("%s: served as VERIFIED", name)
		}
	}
	f := newFake(t)
	m := barkeepCard(t, f)
	m["skills"] = append(m["skills"].([]any), "not an object")
	serveOwnCard(t, f, m)
	if c, _ := f.resolver().Resolve(context.Background(), barkeep); c.Trust == Verified {
		t.Error("non-object skill: served as VERIFIED")
	}
}

// T09 pre-step C: strings are sanitized before the skill check, so a skill
// whose name is only bidi/format runes is refused.
func TestSkillCheckedAfterSanitize(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	m["skills"].([]any)[0].(map[string]any)["name"] = "\u200e\u202e\ufeff"
	serveOwnCard(t, f, m)
	if c, _ := f.resolver().Resolve(context.Background(), barkeep); c.Trust == Verified {
		t.Fatal("format-rune-only skill name: served as VERIFIED")
	}
}

// T09 pre-step C: an empty-url interface gets the JSONRPC binding and version
// 1.0; one with another binding is dropped.
func TestEmptyURLInterfaceDefaults(t *testing.T) {
	f := newFake(t)
	m := barkeepCard(t, f)
	m["supportedInterfaces"] = []any{map[string]any{"url": ""}, map[string]any{"url": "", "protocolBinding": "GRPC"}}
	serveOwnCard(t, f, m)
	c, err := f.resolver().Resolve(context.Background(), barkeep)
	if err != nil || c.Trust != Verified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	js := string(c.JSON)
	want := `{"protocolBinding":"JSONRPC","protocolVersion":"1.0","url":"https://shingle-tavern.fly.dev/a2a/` + barkeep + `"}`
	if !strings.Contains(js, want) || strings.Contains(js, "GRPC") || strings.Count(js, `"url":`) != 1 {
		t.Fatalf("interfaces: %s", js)
	}
}

// T09 pre-step 4: Warm caches every path that resolves and skips the rest.
func TestWarmCaches(t *testing.T) {
	f := newFake(t)
	f.mainnetWugnot()
	f.rpc["vm/qrender|"+barkeep+":agent-card"] = "qrender_barkeep_agentcard_dev.json"
	r := f.resolver()
	n := r.Warm(context.Background(), []string{"gno.land/r/gnoland/wugnot", barkeep, "not a path"})
	if n != 2 || r.CacheLen() != 2 {
		t.Fatalf("warmed %d, cached %d; want 2 and 2", n, r.CacheLen())
	}
	before := f.hits
	if _, err := r.Resolve(context.Background(), barkeep); err != nil || f.hits != before {
		t.Fatalf("warm card not served from cache: err %v, hits %d -> %d", err, before, f.hits)
	}
}
