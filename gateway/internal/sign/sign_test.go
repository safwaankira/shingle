package sign

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func card(name string, skills int) []byte {
	var sk, fn []string
	for i := 0; i < skills; i++ {
		id := "s" + string(rune('a'+i))
		kind := "read"
		if i%2 == 1 {
			kind = "write"
		}
		sk = append(sk, `{"id":"`+id+`","name":"Skill `+id+`","tags":["`+kind+`"]}`)
		fn = append(fn, `{"skill":"`+id+`","function":"F","kind":"`+kind+`"}`)
	}
	return []byte(`{"name":` + quote(name) + `,"skills":[` + strings.Join(sk, ",") + `],"capabilities":{"extensions":[{"params":{"functions":[` + strings.Join(fn, ",") + `]}}]}}`)
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func wellFormed(t *testing.T, svg string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := d.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("not well-formed XML: %v", err)
		}
	}
}

func TestEscaping(t *testing.T) {
	evil := `</text><script>alert("x")</script>&amp;'`
	s, err := FromCard(card(evil, 2), "gno.land/r/demo/evil", "DRAFT")
	if err != nil {
		t.Fatal(err)
	}
	s.Menu[0].Name = `<img src=x onerror=alert(1)>`
	svg := Render(s, Options{})
	wellFormed(t, svg)
	if strings.Contains(svg, "<script") || strings.Contains(svg, "<img") || strings.Contains(svg, `"x"`) {
		t.Fatalf("unescaped card text in SVG")
	}
	if !strings.Contains(svg, "&lt;/text&gt;&lt;script&gt;") {
		t.Fatal("title not escaped as text")
	}
}

func TestDeterministicGrain(t *testing.T) {
	grainOf := func(svg string) string {
		i := strings.Index(svg, `<clipPath id="face">`)
		j := strings.Index(svg, `</g></g>`)
		return svg[i:j]
	}
	s1, _ := FromCard(card("Wugnot", 3), "gno.land/r/gnoland/wugnot", "UNVERIFIED")
	s2, _ := FromCard(card("Wugnot", 3), "gno.land/r/gnoland/wugnot", "UNVERIFIED")
	s3, _ := FromCard(card("Wugnot", 3), "gno.land/r/gnoland/blog", "UNVERIFIED")
	a, b, c := Render(s1, Options{}), Render(s2, Options{}), Render(s3, Options{})
	if a != b {
		t.Fatal("same realm, different sign")
	}
	if grainOf(a) == grainOf(c) {
		t.Fatal("different realms share grain")
	}
}

func TestClamp(t *testing.T) {
	long := strings.Repeat("Ale ", 40) + "\u202Ex\x07"
	s, _ := FromCard(card(long, 12), "gno.land/r/demo/"+strings.Repeat("a", 150), "VERIFIED")
	if len(s.Menu) != MaxSkills || s.More != 4 {
		t.Fatalf("menu %d more %d", len(s.Menu), s.More)
	}
	svg := Render(s, Options{})
	wellFormed(t, svg)
	if !strings.Contains(svg, "+4 more") {
		t.Fatal("no +N more")
	}
	title := regexp.MustCompile(`<title>([^<]*)</title>`).FindStringSubmatch(svg)[1]
	if n := len([]rune(title)); n > maxTitle+1 || !strings.HasSuffix(title, "…") {
		t.Fatalf("title %q (%d runes)", title, n)
	}
	if strings.ContainsAny(svg, "\u202E\x07") {
		t.Fatal("control/bidi rune in SVG")
	}
	if got := clamp("a\u200Fb  c", 10); got != "ab c" {
		t.Fatalf("clamp %q", got)
	}
}

func TestSealsAndKinds(t *testing.T) {
	for trust, col := range SealColor {
		s, _ := FromCard(card("X", 2), "gno.land/r/a/b", trust)
		svg := Render(s, Options{})
		if !strings.Contains(svg, `fill="`+col+`"`) || !strings.Contains(svg, ">"+trust+"<") {
			t.Errorf("%s seal missing", trust)
		}
	}
	op := []byte(`{"name":"Reg","skills":[{"id":"draft_card","name":"Draft a card","tags":["write","operator"]}]}`)
	s, _ := FromCard(op, "gno.land/r/a/b", "VERIFIED")
	if svg := Render(s, Options{}); !strings.Contains(svg, "via Shingle") {
		t.Fatal("operator skill not marked")
	}
	s, _ = FromCard(card("X", 2), "gno.land/r/a/b", "DRAFT")
	if svg := Render(s, Options{}); !strings.Contains(svg, ">write<") || !strings.Contains(svg, ">read<") {
		t.Fatal("kinds missing")
	}
}

func TestEmbedFonts(t *testing.T) {
	s, _ := FromCard(card("X", 1), "gno.land/r/a/b", "DRAFT")
	if svg := Render(s, Options{EmbedFonts: true}); !strings.Contains(svg, "data:font/woff2;base64,") {
		t.Fatal("fonts not embedded")
	}
	if svg := Render(s, Options{}); strings.Contains(svg, "base64") {
		t.Fatal("fonts embedded when off")
	}
}

func TestCacheTTL(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := &Cache{Now: func() time.Time { return now }}
	c.Put("k", "v")
	if v, ok := c.Get("k"); !ok || v != "v" {
		t.Fatal("miss")
	}
	now = now.Add(TTL)
	if _, ok := c.Get("k"); ok {
		t.Fatal("expired entry served")
	}
}

// Writes a sample for eyeballing: SIGN_SAMPLE=/tmp/x.svg go test -run Sample
func TestSample(t *testing.T) {
	out := os.Getenv("SIGN_SAMPLE")
	if out == "" {
		t.Skip()
	}
	s, _ := FromCard(card("Wugnot", 9), "gno.land/r/gnoland/wugnot", "UNVERIFIED")
	_ = os.WriteFile(out, []byte(Render(s, Options{EmbedFonts: true})), 0o644)
}

func TestLongPathMiddleEllipsis(t *testing.T) {
	p := "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0"
	got := middle(p, 46)
	if len([]rune(got)) != 46 || !strings.HasSuffix(got, "shingle/barkeep/v0") || !strings.HasPrefix(got, "gno.land/r/") {
		t.Fatalf("%q", got)
	}
}

// R3: the subtitle runs the middle ellipsis before clamping, so a long path
// keeps its realm name ("barkeep/v0") instead of ending in "bark…".
func TestSubtitleKeepsRealmName(t *testing.T) {
	p := "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0"
	got := subtitle(p)
	if !strings.HasSuffix(got, "barkeep/v0") || utf8.RuneCountInString(got) > 46 {
		t.Fatalf("%q", got)
	}
	s, _ := FromCard(card("Barkeep", 3), p, "VERIFIED")
	if svg := Render(s, Options{}); !strings.Contains(svg, "shingle/barkeep/v0</text>") {
		t.Fatal("rendered sign lost the realm name")
	}
}

// R3: the seal is a smooth curve (no straight rim segments) with an id.
func TestSealSmooth(t *testing.T) {
	s, _ := FromCard(card("Wugnot", 3), "gno.land/r/gnoland/wugnot", "DRAFT")
	svg := Render(s, Options{})
	i := strings.Index(svg, `<g id="seal"`)
	if i < 0 {
		t.Fatal("no seal group")
	}
	end := strings.Index(svg[i:], "<text")
	if strings.Contains(svg[i:i+end], " L") {
		t.Fatal("seal rim still has straight segments")
	}
}
