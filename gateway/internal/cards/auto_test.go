package cards

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

func loadHelp(t *testing.T, name string) chain.HelpDoc {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var d chain.HelpDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

type parsedCard struct {
	Name                string `json:"name"`
	Description         string `json:"description"`
	Version             string `json:"version"`
	SupportedInterfaces []struct {
		URL             string `json:"url"`
		ProtocolBinding string `json:"protocolBinding"`
		ProtocolVersion string `json:"protocolVersion"`
	} `json:"supportedInterfaces"`
	Capabilities struct {
		Extensions []struct {
			URI    string `json:"uri"`
			Params struct {
				ChainID   string `json:"chainId"`
				RealmPath string `json:"realmPath"`
				Functions []struct {
					Skill, Function, Kind string
					Params                []struct{ Name, Type string }
				} `json:"functions"`
			} `json:"params"`
		} `json:"extensions"`
	} `json:"capabilities"`
	Skills []struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
	} `json:"skills"`
}

func parse(t *testing.T, b []byte) parsedCard {
	t.Helper()
	var c parsedCard
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAutoCardWugnot(t *testing.T) {
	b, err := AutoCard("gno.land/r/gnoland/wugnot", "gnoland-1", DefaultPublicURL, loadHelp(t, "help_wugnot.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !ValidCardJSON(string(b)) {
		t.Fatalf("auto card misses A2A required keys: %s", b)
	}
	c := parse(t, b)
	if c.Name != "Wugnot" || c.Version != "0.0.0" {
		t.Fatalf("name/version %q %q", c.Name, c.Version)
	}
	if len(c.Skills) != 9 {
		t.Fatalf("skills %d", len(c.Skills))
	}
	if c.SupportedInterfaces[0].URL != "https://shingle-tavern.fly.dev/a2a/gno.land/r/gnoland/wugnot" || c.SupportedInterfaces[0].ProtocolVersion != "1.0" {
		t.Fatalf("iface %+v", c.SupportedInterfaces)
	}
	ext := c.Capabilities.Extensions[0]
	if ext.URI != ExtensionURI || ext.Params.ChainID != "gnoland-1" || ext.Params.RealmPath != "gno.land/r/gnoland/wugnot" {
		t.Fatalf("ext %+v", ext)
	}
	kinds := map[string]string{}
	for i, s := range c.Skills {
		kinds[s.Name] = s.Tags[0]
		if s.Description != "No description from the author." {
			t.Fatalf("desc %q", s.Description)
		}
		f := ext.Params.Functions[i]
		if f.Skill != s.ID || f.Function != s.Name || f.Kind != s.Tags[0] {
			t.Fatalf("ext/skills mismatch %+v %+v", f, s)
		}
		if s.Name == "Transfer" && (len(f.Params) != 2 || f.Params[0].Name != "to" || f.Params[0].Type != "address") {
			t.Fatalf("transfer params %+v", f.Params)
		}
	}
	if kinds["Deposit"] != "write" || kinds["BalanceOf"] != "read" || kinds["TransferFrom"] != "write" {
		t.Fatalf("kinds %v", kinds)
	}
	if c.Skills[2].ID != "balance_of" {
		t.Fatalf("id %q", c.Skills[2].ID)
	}
}

func TestAutoCardHidesAdmin(t *testing.T) {
	b, _ := AutoCard("gno.land/r/gnoland/blog", "gnoland-1", DefaultPublicURL, loadHelp(t, "help_blog.json"))
	c := parse(t, b)
	for _, s := range c.Skills {
		if strings.HasPrefix(s.Name, "Admin") || strings.HasPrefix(s.Name, "Mod") {
			t.Fatalf("admin skill shown: %s", s.Name)
		}
	}
	if len(c.Skills) != 5 { // AddComment, NewPostProposalRequest, PostExists, Render, RenderLastPostsWidget
		t.Fatalf("skills %d", len(c.Skills))
	}
}

func TestAutoCardAdminOnlyKept(t *testing.T) {
	doc := chain.HelpDoc{Functions: []chain.HelpFunc{
		{Name: "AdminReset", Crossing: true},
		{Name: "SetFee", Crossing: true, Params: []chain.HelpParam{{Name: "fee", Type: "int64"}}},
	}}
	c := parse(t, mustAuto(t, "gno.land/r/demo/only_admin", doc))
	if len(c.Skills) != 2 || c.Name != "Only Admin" {
		t.Fatalf("got %d skills, name %q", len(c.Skills), c.Name)
	}
}

func mustAuto(t *testing.T, p string, doc chain.HelpDoc) []byte {
	t.Helper()
	b, err := AutoCard(p, "dev", DefaultPublicURL, doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAutoCardMaliciousDocs(t *testing.T) {
	huge := strings.Repeat("A", 10*1024)
	doc := chain.HelpDoc{Functions: []chain.HelpFunc{
		{Name: "Html", Doc: `<script>alert(1)</script><img src=x onerror=alert(2)>`},
		{Name: "Ctrl", Doc: "line1\nline2\x00\x07\x1b[31mred\u2028sep\u2029par\u202Eevil\u0085end"},
		{Name: "Huge", Doc: huge},
		{Name: "Long" + strings.Repeat("x", 300), Doc: "ok", Params: []chain.HelpParam{{Name: strings.Repeat("p", 500), Type: "string\x00"}}},
		{Name: "Bad\xffUtf8", Doc: "a\xffb"},
	}}
	b := mustAuto(t, "gno.land/r/evil/realm", doc)
	raw := string(b)
	if strings.Contains(raw, "<script") || strings.Contains(raw, "<img") {
		t.Fatalf("raw HTML in JSON bytes: %s", raw[:200])
	}
	if !utf8.ValidString(raw) {
		t.Fatal("invalid utf8 in card")
	}
	c := parse(t, b)
	for _, s := range c.Skills {
		if utf8.RuneCountInString(s.Description) > maxDescription {
			t.Fatalf("description not capped: %d", len(s.Description))
		}
		if utf8.RuneCountInString(s.Name) > maxName {
			t.Fatalf("name not capped: %d", len(s.Name))
		}
		for _, r := range s.Description + s.Name {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u2028' || r == '\u2029' || r == '\u202E' {
				t.Fatalf("control char %U kept in %q", r, s.Description)
			}
		}
	}
	if c.Skills[0].Description != `<script>alert(1)</script><img src=x onerror=alert(2)>` {
		t.Fatalf("html text changed unexpectedly: %q", c.Skills[0].Description)
	}
	if c.Skills[1].Description != "line1 line2[31mred sep parevil end" {
		t.Fatalf("ctrl: %q", c.Skills[1].Description)
	}
	if len(c.Skills[2].Description) != maxDescription {
		t.Fatalf("huge: %d", len(c.Skills[2].Description))
	}
	p := c.Capabilities.Extensions[0].Params.Functions[3].Params[0]
	if len(p.Name) != maxName || p.Type != "string" {
		t.Fatalf("param not cleaned: %d %q", len(p.Name), p.Type)
	}
	if c.Skills[4].Name != "BadUtf8" || c.Skills[4].Description != "ab" {
		t.Fatalf("utf8: %q %q", c.Skills[4].Name, c.Skills[4].Description)
	}
}

func TestCleanTrimsAndCollapses(t *testing.T) {
	cases := map[string]string{
		"  hello   world  \n":                       "hello world",
		"Menu returns the menu, comma-separated.\n": "Menu returns the menu, comma-separated.",
		"\n\n":     "",
		"a\u200Fb": "ab",
		"x\uFEFFy": "xy",
	}
	for in, want := range cases {
		if got := clean(in, 300); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := clean("ab cd", 3); got != "ab" {
		t.Errorf("cap with trailing space: %q", got)
	}
}

func TestSkillIDAndTitle(t *testing.T) {
	ids := map[string]string{"BalanceOf": "balance_of", "Render": "render", "TransferFrom": "transfer_from", "GetV2": "get_v2", "ABC": "abc"}
	for in, want := range ids {
		if got := skillID(in); got != want {
			t.Errorf("skillID(%q) = %q, want %q", in, got, want)
		}
	}
	if got := titleCase("dice_roller-x"); got != "Dice Roller X" {
		t.Errorf("titleCase: %q", got)
	}
}
