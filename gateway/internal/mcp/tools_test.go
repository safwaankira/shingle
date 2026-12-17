package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/cards"
)

func cardWith(fns []map[string]any, skills []map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{
		"name": "T", "version": "1",
		"capabilities": map[string]any{"extensions": []any{map[string]any{
			"uri": cards.ExtensionURI, "params": map[string]any{"functions": fns},
		}}},
		"skills": skills,
	})
	return b
}

func TestBuildToolsCap(t *testing.T) {
	var fns, skills []map[string]any
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("s%d", i)
		fns = append(fns, map[string]any{"skill": id, "function": fmt.Sprintf("F%d", i), "kind": "read"})
		skills = append(skills, map[string]any{"id": id, "description": "d"})
	}
	tools, err := BuildTools(cardWith(fns, skills))
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != MaxTools-1 {
		t.Fatalf("got %d tools, want %d (+about_card = %d)", len(tools), MaxTools-1, MaxTools)
	}
}

func TestBuildToolsSkips(t *testing.T) {
	fns := []map[string]any{
		{"skill": "about_card", "function": "About", "kind": "read"},        // reserved name
		{"skill": "ok", "function": "Ok", "kind": "read"},                   // kept
		{"skill": "OK", "function": "Ok2", "kind": "read"},                  // duplicate after lowercasing
		{"skill": "lower", "function": "lower", "kind": "read"},             // unexported
		{"skill": "weird", "function": "Weird", "kind": "admin"},            // bad kind
		{"skill": "!!!", "function": "Bang", "kind": "read"},                // empty name
		{"skill": "dup_param", "function": "Dup", "kind": "write", "params": []any{map[string]any{"name": "a", "type": "string"}, map[string]any{"name": "a", "type": "string"}}},
		{"skill": strings.Repeat("x", 100), "function": "Long", "kind": "read"}, // name capped at 64
	}
	tools, err := BuildTools(cardWith(fns, nil))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tl := range tools {
		got = append(got, tl.Name)
	}
	want := []string{"ok", strings.Repeat("x", 64)}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
	if tools[0].Description != untrusted {
		t.Errorf("missing description should leave just the prefix, got %q", tools[0].Description)
	}
	// non-extension card
	if tools, _ := BuildTools([]byte(`{"skills":[{"id":"x"}]}`)); len(tools) != 0 {
		t.Errorf("tools without extension: %v", tools)
	}
	if _, err := BuildTools([]byte(`not json`)); err == nil {
		t.Error("bad json accepted")
	}
}

func TestEncode(t *testing.T) {
	cases := []struct {
		typ, in         string
		gnokey, literal string
		bad             bool
	}{
		{"string", `"a \"b\""`, `a "b"`, `"a \"b\""`, false},
		{"string", `"x\")\nos.Exit(1)//"`, "x\")\nos.Exit(1)//", `"x\")\nos.Exit(1)//"`, false},
		{"string", `5`, "", "", true},
		{"bool", `true`, "true", "true", false},
		{"bool", `"true"`, "", "", true},
		{"int64", `-5`, "-5", "int64(-5)", false},
		{"int", `7`, "7", "int(7)", false},
		{"int8", `200`, "", "", true},
		{"uint64", `-1`, "", "", true},
		{"uint64", `18446744073709551615`, "18446744073709551615", "uint64(18446744073709551615)", false},
		{"int64", `1.5`, "", "", true},
		{"int64", `1e3`, "", "", true},
		{"address", `"g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"`, "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", `address("g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9")`, false},
		{"std.Address", `"g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"`, "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", `address("g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9")`, false},
		{"address", `"g1\")+x"`, "", "", true},
		{"[]string", `"a,b"`, "a,b", "", false},
	}
	for _, c := range cases {
		a, err := encode(param{Name: "p", Type: c.typ}, json.RawMessage(c.in))
		if c.bad {
			if err == nil {
				t.Errorf("%s %s: accepted", c.typ, c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s %s: %v", c.typ, c.in, err)
			continue
		}
		if a.gnokey != c.gnokey || a.literal != c.literal {
			t.Errorf("%s %s: got (%q, %q), want (%q, %q)", c.typ, c.in, a.gnokey, a.literal, c.gnokey, c.literal)
		}
	}
}

func TestDecodeArgs(t *testing.T) {
	tl := Tool{Params: []param{{Name: "item", Type: "string"}}}
	if _, err := tl.decodeArgs(json.RawMessage(`{}`)); err == nil {
		t.Error("missing arg accepted")
	}
	if _, err := tl.decodeArgs(json.RawMessage(`{"item":"a","extra":1}`)); err == nil {
		t.Error("unknown arg accepted")
	}
	if _, err := tl.decodeArgs(json.RawMessage(`[1]`)); err == nil {
		t.Error("array accepted")
	}
	if a, err := tl.decodeArgs(json.RawMessage(`{"item":"ale"}`)); err != nil || a[0].gnokey != "ale" {
		t.Errorf("ok args: %v %v", a, err)
	}
	if a, err := (Tool{}).decodeArgs(nil); err != nil || len(a) != 0 {
		t.Errorf("no args: %v %v", a, err)
	}
}

func TestParamSchema(t *testing.T) {
	cases := map[string]string{
		"string":  `{"type":"string"}`,
		"bool":    `{"type":"boolean"}`,
		"int64":   `{"type":"integer"}`,
		"uint":    `{"minimum":0,"type":"integer"}`,
		"address": `{"description":"A g1… address.","pattern":"^g1[a-z0-9]{38}$","type":"string"}`,
		"[]byte":  `{"description":"Gno type []byte; passed as text.","type":"string"}`,
	}
	for typ, want := range cases {
		b, _ := json.Marshal(paramSchema(typ))
		if string(b) != want {
			t.Errorf("%s: %s, want %s", typ, b, want)
		}
	}
	if got := cleanType("map[string]int<script>"); got != "map[string]intscript" {
		t.Errorf("cleanType %q", got)
	}
}

func TestNameSegment(t *testing.T) {
	for in, want := range map[string]string{
		"gno.land/r/g1x/shingle/barkeep/v0": "barkeep",
		"gno.land/r/gnoland/wugnot":         "wugnot",
		"gno.land/r/demo/v2x":               "v2x",
	} {
		if got := nameSegment(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
