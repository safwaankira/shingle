package shingle

import (
	"strings"
	"testing"

	"gno.land/p/nt/uassert/v0"
	"gno.land/p/nt/urequire/v0"
)

// cur is a placeholder realm for uassert/urequire panic helpers; the
// callbacks below never cross, so a zero value is fine.
var cur realm

func newTestCard() *Card {
	return NewCard("Barkeep", "A tiny tavern menu.", "0.1.0", "gno.land/r/x/barkeep", "gnoland-1", "https://gw.example")
}

func readSkill() Skill {
	return Skill{
		ID: "menu", Name: "Menu", Description: "Show the menu.",
		Tags: []string{"tavern"}, Examples: []string{"What is on the menu?"},
		Kind: Read, Function: "Menu",
	}
}

func writeSkill() Skill {
	return Skill{
		ID: "order", Name: "Order", Description: "Order an item.",
		Kind: Write, Function: "Order", Params: []Param{{Name: "item", Type: "string"}},
	}
}

// ---- NewCard ----

func TestNewCardOK(t *testing.T) {
	c := newTestCard()
	uassert.Equal(t, "Barkeep", c.Name)
	uassert.Equal(t, "A tiny tavern menu.", c.Description)
	uassert.Equal(t, "0.1.0", c.Version)
	uassert.Equal(t, "gno.land/r/x/barkeep", c.RealmPath)
	uassert.Equal(t, "gnoland-1", c.ChainID)
	uassert.Equal(t, "https://gw.example", c.InterfaceURL)
	uassert.Equal(t, 0, len(c.Skills()))
}

func TestNewCardEmptyName(t *testing.T) {
	uassert.PanicsWithMessage(t, cur, "shingle: card name is required", func() {
		NewCard("", "d", "1", "gno.land/r/x/y", "", "")
	})
}

func TestNewCardEmptyDescription(t *testing.T) {
	uassert.PanicsWithMessage(t, cur, "shingle: card description is required", func() {
		NewCard("n", "", "1", "gno.land/r/x/y", "", "")
	})
}

func TestNewCardEmptyVersion(t *testing.T) {
	uassert.PanicsWithMessage(t, cur, "shingle: card version is required", func() {
		NewCard("n", "d", "", "gno.land/r/x/y", "", "")
	})
}

func TestNewCardEmptyRealmPath(t *testing.T) {
	uassert.PanicsWithMessage(t, cur, "shingle: card realm path is required", func() {
		NewCard("n", "d", "1", "", "", "")
	})
}

func TestNewCardDescriptionTooLong(t *testing.T) {
	uassert.NotPanics(t, cur, func() {
		NewCard("n", strings.Repeat("a", 500), "1", "gno.land/r/x/y", "", "")
	})
	uassert.PanicsWithMessage(t, cur, "shingle: card description longer than 500 bytes", func() {
		NewCard("n", strings.Repeat("a", 501), "1", "gno.land/r/x/y", "", "")
	})
}

// ---- AddSkill ----

func TestAddSkillEmptyID(t *testing.T) {
	c := newTestCard()
	s := readSkill()
	s.ID = ""
	uassert.PanicsWithMessage(t, cur, "shingle: skill id is required", func() { c.AddSkill(s) })
}

func TestAddSkillDuplicateID(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	s := writeSkill()
	s.ID = "menu"
	uassert.PanicsWithMessage(t, cur, `shingle: duplicate skill id "menu"`, func() { c.AddSkill(s) })
}

func TestAddSkillEmptyName(t *testing.T) {
	c := newTestCard()
	s := readSkill()
	s.Name = ""
	uassert.PanicsWithMessage(t, cur, "shingle: skill name required", func() { c.AddSkill(s) })
}

func TestAddSkillEmptyFunction(t *testing.T) {
	c := newTestCard()
	s := readSkill()
	s.Function = ""
	uassert.PanicsWithMessage(t, cur, "shingle: skill function is required", func() { c.AddSkill(s) })
}

func TestAddSkillBadKind(t *testing.T) {
	c := newTestCard()
	s := readSkill()
	s.Kind = ""
	uassert.PanicsWithMessage(t, cur, "shingle: skill kind must be read or write", func() { c.AddSkill(s) })
	s.Kind = Kind("admin")
	uassert.PanicsWithMessage(t, cur, "shingle: skill kind must be read or write", func() { c.AddSkill(s) })
}

func TestAddSkillDescriptionTooLong(t *testing.T) {
	c := newTestCard()
	s := readSkill()
	s.Description = strings.Repeat("a", 300)
	uassert.NotPanics(t, cur, func() { c.AddSkill(s) })
	s = writeSkill()
	s.Description = strings.Repeat("a", 301)
	uassert.PanicsWithMessage(t, cur, "shingle: skill description longer than 300 bytes", func() { c.AddSkill(s) })
}

func TestAddSkillMaxSkills(t *testing.T) {
	c := newTestCard()
	for i := 0; i < 32; i++ {
		s := readSkill()
		s.ID = "s" + strings.Repeat("x", i)
		c.AddSkill(s)
	}
	urequire.Equal(t, 32, len(c.Skills()))
	s := readSkill()
	s.ID = "one-too-many"
	uassert.PanicsWithMessage(t, cur, "shingle: card already has 32 skills", func() { c.AddSkill(s) })
}

func TestAddSkillTagsAppended(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	c.AddSkill(writeSkill())
	skills := c.Skills()
	uassert.Equal(t, "tavern,read,gno", strings.Join(skills[0].Tags, ","))
	uassert.Equal(t, "write,gno", strings.Join(skills[1].Tags, ","))
}

func TestAddSkillTagsNotDuplicated(t *testing.T) {
	c := newTestCard()
	s := writeSkill()
	s.Tags = []string{"gno", "write", "orders"}
	c.AddSkill(s)
	uassert.Equal(t, "gno,write,orders", strings.Join(c.Skills()[0].Tags, ","))
}

func TestAddSkillDoesNotAliasCallerSlices(t *testing.T) {
	c := newTestCard()
	tags := make([]string, 1, 8) // spare capacity would let append write into the caller's array
	tags[0] = "tavern"
	s := readSkill()
	s.Tags = tags
	c.AddSkill(s)
	tags[0] = "changed"
	uassert.Equal(t, "tavern", c.Skills()[0].Tags[0])
}

func TestSkillsReturnsCopy(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	got := c.Skills()
	got[0].Name = "Hacked"
	got[0].Tags[0] = "hacked"
	uassert.Equal(t, "Menu", c.Skills()[0].Name)
	uassert.Equal(t, "tavern", c.Skills()[0].Tags[0])
}

// ---- JSON ----

const goldenJSON = `{"name":"Barkeep","description":"A tiny tavern menu.","version":"0.1.0",` +
	`"supportedInterfaces":[{"url":"https://gw.example/a2a/gno.land/r/x/barkeep","protocolBinding":"JSONRPC","protocolVersion":"1.0"}],` +
	`"capabilities":{"streaming":false,"pushNotifications":false,"extensions":[{"uri":"https://github.com/safwaankira/shingle/ext/gno/v0",` +
	`"description":"Gno realm binding","required":false,"params":{"chainId":"gnoland-1","realmPath":"gno.land/r/x/barkeep",` +
	`"functions":[{"skill":"menu","function":"Menu","kind":"read","params":[]},` +
	`{"skill":"order","function":"Order","kind":"write","params":[{"name":"item","type":"string"}]}]}}]},` +
	`"defaultInputModes":["application/json","text/plain"],"defaultOutputModes":["application/json","text/markdown"],` +
	`"skills":[{"id":"menu","name":"Menu","description":"Show the menu.","tags":["tavern","read","gno"],"examples":["What is on the menu?"]},` +
	`{"id":"order","name":"Order","description":"Order an item.","tags":["write","gno"],"examples":[]}]}`

func TestJSONGolden(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	c.AddSkill(writeSkill())
	uassert.Equal(t, goldenJSON, c.JSON())
	// stable: same output twice
	uassert.Equal(t, c.JSON(), c.JSON())
}

// Required fields from a2a.proto (v1.0): AgentCard, AgentInterface,
// AgentCapabilities, AgentSkill.
func TestJSONHasRequiredA2AKeys(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	c.AddSkill(writeSkill())
	out := c.JSON()
	required := []string{
		// AgentCard
		`"name":`, `"description":`, `"supportedInterfaces":[`, `"version":`,
		`"capabilities":{`, `"defaultInputModes":[`, `"defaultOutputModes":[`, `"skills":[`,
		// AgentInterface
		`"url":`, `"protocolBinding":"JSONRPC"`, `"protocolVersion":"1.0"`,
		// AgentCapabilities + extension
		`"streaming":false`, `"pushNotifications":false`, `"extensions":[`, `"uri":`, `"required":false`, `"params":{`,
		// AgentSkill
		`"id":`, `"tags":[`,
	}
	for _, k := range required {
		uassert.True(t, strings.Contains(out, k), "missing "+k)
	}
	// removed in v1.0: top-level url / protocolVersion / preferredTransport
	uassert.False(t, strings.HasPrefix(out, `{"url"`))
	uassert.False(t, strings.Contains(out, `"preferredTransport"`))
}

func TestJSONNoSkills(t *testing.T) {
	c := newTestCard()
	out := c.JSON()
	uassert.True(t, strings.Contains(out, `"functions":[]`))
	uassert.True(t, strings.HasSuffix(out, `"skills":[]}`))
}

func TestJSONEscaping(t *testing.T) {
	desc := "Say \"hi\" \\ to | the\nbarkeep"
	c := NewCard("Bar \"Keep\"", desc, "1", "gno.land/r/x/y", "dev", "")
	s := writeSkill()
	s.Description = desc
	c.AddSkill(s)
	out := c.JSON()
	want := `"Say \"hi\" \\ to | the\nbarkeep"`
	uassert.True(t, strings.Contains(out, `"description":`+want+`,"version"`))
	uassert.True(t, strings.Contains(out, `"description":`+want+`,"tags"`))
	uassert.True(t, strings.Contains(out, `"name":"Bar \"Keep\""`))
	uassert.False(t, strings.Contains(out, "\n"))
}

func TestQuote(t *testing.T) {
	uassert.Equal(t, `""`, Quote(""))
	uassert.Equal(t, `"plain"`, Quote("plain"))
	uassert.Equal(t, `"a\"b"`, Quote(`a"b`))
	uassert.Equal(t, `"a\\b"`, Quote(`a\b`))
	uassert.Equal(t, `"\n\r\t"`, Quote("\n\r\t"))
	uassert.Equal(t, `"\u0000\u0001\u001f\u007f"`, Quote("\x00\x01\x1f\x7f"))
	uassert.Equal(t, `"  "`, Quote("  "))
	uassert.Equal(t, `"héllo ✓"`, Quote("héllo ✓"))
	uassert.Equal(t, "\"�\"", Quote("\xff"))
	uassert.Equal(t, `"</script>"`, Quote("</script>"))
}

// ---- Sign ----

func TestSignLayout(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	c.AddSkill(writeSkill())
	out := c.Sign("VERIFIED")
	uassert.True(t, strings.HasPrefix(out, "# Barkeep\n\n**VERIFIED**\n\n> A tiny tavern menu.\n"), out)
	uassert.True(t, strings.Contains(out, "## Menu\n\n| Skill | Kind | Function |\n| --- | --- | --- |\n"), out)
	uassert.True(t, strings.Contains(out, "| Menu | read | Menu\\(\\) |\n"), out)
	uassert.True(t, strings.Contains(out, "| Order | write, you sign | Order\\(item string\\) |\n"), out)
}

func TestSignWriteSkillsSayYouSign(t *testing.T) {
	c := newTestCard()
	c.AddSkill(readSkill())
	uassert.False(t, strings.Contains(c.Sign("X"), "you sign"))
	c.AddSkill(writeSkill())
	uassert.Equal(t, 1, strings.Count(c.Sign("X"), "you sign"))
}

func TestSignEscaping(t *testing.T) {
	desc := "Say \"hi\" \\ to | the\nbarkeep"
	c := NewCard("Evil [x](javascript:alert(1)) <b>", desc, "1", "gno.land/r/x/y", "dev", "")
	c.AddSkill(Skill{
		ID: "e", Name: "a|b\n| --- |", Description: desc, Kind: Write,
		Function: "F`x`", Params: []Param{{Name: "p|q", Type: "<s>"}},
	})
	out := c.Sign("BAD\n# badge")
	lines := strings.Split(out, "\n")

	// heading stays one line, link and html are neutralised
	uassert.True(t, strings.HasPrefix(lines[0], "# "))
	uassert.False(t, strings.Contains(out, "[x]("))
	uassert.False(t, strings.Contains(out, "<b>"))
	uassert.False(t, strings.Contains(out, "<s>"))
	// badge newline cannot start a new heading
	uassert.False(t, strings.Contains(out, "\n# badge"))
	// description newline stays inside the blockquote
	for _, l := range lines {
		uassert.False(t, l == "barkeep", "description escaped the blockquote")
	}
	// the only table rows are header, separator and one skill row
	rows := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "|") {
			rows++
		}
	}
	uassert.Equal(t, 3, rows, out)
	// raw pipes inside the skill row are escaped: row has exactly 4 unescaped pipes
	row := lines[len(lines)-2]
	uassert.Equal(t, 4, strings.Count(row, "|")-strings.Count(row, `\|`), row)
	uassert.False(t, strings.Contains(row, "F`x`"), row)
}
