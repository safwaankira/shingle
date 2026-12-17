package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// wugnotSrc is the shape of mainnet r/gnoland/wugnot: Deposit reads the
// coins sent; Withdraw and Transfer don't.
const wugnotSrc = `package wugnot

import "chain/runtime/unsafe"

func Deposit(cur realm) {
	runtime.AssertOriginCall()
	sent := unsafe.OriginSend()
	amount := sent.AmountOf("ugnot")
	checkErr(adm.Mint(cur.Previous().Address(), int64(amount)))
}

func Withdraw(cur realm, amount int64) { checkErr(nil) }

func Transfer(cur realm, to address, amount int64) { checkErr(nil) }

func checkErr(err error) {}
`

// helperSrc: Buy reads the send through a helper two calls deep.
const helperSrc = `package shop

import "std"

func Buy(cur realm, item string) { charge(item) }

func charge(item string) { amount() }

func amount() int64 { return std.OriginSend().AmountOf("ugnot") }

func Free(cur realm) {}

type T struct{}

func (T) Method() { std.OriginSend() }
`

func TestPayableFuncs(t *testing.T) {
	fns, ok := PayableFuncs(map[string]string{"wugnot.gno": wugnotSrc})
	if !ok || !fns["Deposit"] || fns["Withdraw"] || fns["Transfer"] {
		t.Fatalf("wugnot: ok=%v fns=%v", ok, fns)
	}
	fns, ok = PayableFuncs(map[string]string{"shop.gno": helperSrc})
	if !ok || !fns["Buy"] || !fns["charge"] || fns["Free"] || fns["Method"] {
		t.Fatalf("helper: ok=%v fns=%v", ok, fns)
	}
	// Old API name.
	fns, _ = PayableFuncs(map[string]string{"a.gno": "package a\nfunc Pay() { _ = std.GetOrigSend() }\n"})
	if !fns["Pay"] {
		t.Fatal("GetOrigSend not detected")
	}
	if _, ok := PayableFuncs(map[string]string{"bad.gno": "package a\nfunc {"}); ok {
		t.Fatal("parse error reported as known")
	}
}

func TestApplySend(t *testing.T) {
	mk := func() []Tool {
		return []Tool{
			{Name: "deposit", Function: "Deposit", Kind: "write"},
			{Name: "transfer", Function: "Transfer", Kind: "write"},
			{Name: "total", Function: "TotalSupply", Kind: "read"},
			{Name: "draft", Function: "Deposit", Kind: "write", Operator: true},
			{Name: "clash", Function: "Deposit", Kind: "write", Params: []param{{Name: "send", Type: "string"}}},
		}
	}
	tools := mk()
	ApplySend(tools, map[string]bool{"Deposit": true}, true)
	want := []bool{true, false, false, false, false}
	for i, w := range want {
		if tools[i].Send != w || tools[i].Payable != w {
			t.Errorf("known %s: send=%v payable=%v", tools[i].Name, tools[i].Send, tools[i].Payable)
		}
	}
	tools = mk()
	ApplySend(tools, nil, false)
	want = []bool{true, true, false, false, false}
	for i, w := range want {
		if tools[i].Send != w || tools[i].Payable {
			t.Errorf("unknown %s: send=%v payable=%v", tools[i].Name, tools[i].Send, tools[i].Payable)
		}
	}
}

func TestDecodeSend(t *testing.T) {
	good := map[string]string{
		`1000000`: "1000000ugnot", `"1000000ugnot"`: "1000000ugnot", `"42"`: "42ugnot",
		`0`: "", `"0ugnot"`: "", `null`: "",
	}
	for in, want := range good {
		got, err := decodeSend(json.RawMessage(in))
		if err != nil || got != want {
			t.Errorf("decodeSend(%s) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{`-1`, `1.5`, `1e6`, `"1 gnot"`, `"1000000ugnot,5foo"`, `"ugnot"`, `"1000000 ugnot"`, `"-5ugnot"`, `true`, `{}`, `99999999999999999999`} {
		if got, err := decodeSend(json.RawMessage(in)); err == nil {
			t.Errorf("decodeSend(%s) accepted: %q", in, got)
		}
	}
	tl := Tool{Kind: "write", Send: true, Params: []param{{Name: "item", Type: "string"}}}
	if _, s, err := tl.decodeArgs(json.RawMessage(`{"item":"a","send":"5ugnot"}`)); err != nil || s != "5ugnot" {
		t.Errorf("with send: %q %v", s, err)
	}
	tl.Send = false
	if _, _, err := tl.decodeArgs(json.RawMessage(`{"item":"a","send":5}`)); err == nil {
		t.Error("send accepted on a tool without it")
	}
}

// fakeSource serves vm/qfile for wugnot.
type fakeSource struct{ calls atomic.Int32 }

func (f *fakeSource) QFile(_ context.Context, path string) (string, error) {
	f.calls.Add(1)
	switch path {
	case wugnot:
		return "wugnot.gno\nwugnot_test.gno\ngnomod.toml", nil
	case wugnot + "/wugnot.gno":
		return wugnotSrc, nil
	}
	return "", errors.New("not found")
}

type writeOut struct {
	UnsignedTx struct {
		Msg []struct {
			Send string `json:"send"`
			Func string `json:"func"`
		} `json:"msg"`
	} `json:"unsignedTx"`
	Gnokey     string `json:"gnokey"`
	GnowebLink string `json:"gnowebLink"`
}

func TestPayableWriteToolsOverMCP(t *testing.T) {
	up := newUpstream(t)
	gw, h := newGateway(t, up)
	src := &fakeSource{}
	h.Payable = &PayableIndex{Source: src}
	cs := connect(t, gw, wugnot)
	tools := listTools(t, cs)
	dep, _ := json.Marshal(tools["deposit"].InputSchema)
	tr, _ := json.Marshal(tools["transfer"].InputSchema)
	if !strings.Contains(string(dep), `"send":`) || !strings.Contains(string(dep), "reads the coins sent") || strings.Contains(string(dep), `"required":["send"]`) {
		t.Errorf("deposit schema %s", dep)
	}
	if strings.Contains(string(tr), `"send"`) {
		t.Errorf("transfer offers send: %s", tr)
	}

	for _, send := range []any{1000000, "1000000ugnot"} {
		res, txt := callTool(t, cs, "deposit", map[string]any{"send": send})
		if res.IsError {
			t.Fatalf("deposit: %s", txt)
		}
		b, _ := json.Marshal(res.StructuredContent)
		var wr writeOut
		json.Unmarshal(b, &wr)
		if len(wr.UnsignedTx.Msg) != 1 || wr.UnsignedTx.Msg[0].Send != "1000000ugnot" || wr.UnsignedTx.Msg[0].Func != "Deposit" {
			t.Errorf("tx %s", b)
		}
		if !strings.Contains(wr.Gnokey, " -func 'Deposit' -send '1000000ugnot' -gas-fee ") {
			t.Errorf("gnokey %s", wr.Gnokey)
		}
		if !strings.HasSuffix(wr.GnowebLink, "/r/gnoland/wugnot$help&func=Deposit&.send=1000000ugnot") {
			t.Errorf("link %s", wr.GnowebLink)
		}
		if !strings.Contains(txt, "attaches 1000000ugnot") || !strings.Contains(txt, "Nothing was sent") {
			t.Errorf("text %q", txt)
		}
	}
	// No send: still a valid unsigned tx, with a hint.
	res, txt := callTool(t, cs, "deposit", map[string]any{})
	if res.IsError || !strings.Contains(txt, "reads the coins sent") || strings.Contains(txt, "-send") {
		t.Errorf("deposit without send: %s", txt)
	}
	// Bad amounts and send on a non-payable tool are refused.
	for _, args := range []struct {
		tool string
		a    map[string]any
	}{
		{"deposit", map[string]any{"send": "1 GNOT"}},
		{"deposit", map[string]any{"send": -5}},
		{"transfer", map[string]any{"to": "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", "amount": 1, "send": 5}},
	} {
		r, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: args.tool, Arguments: args.a})
		if err == nil && !r.IsError {
			t.Errorf("%s %v accepted", args.tool, args.a)
		}
	}
	// Source fetched once (list + one file) and cached.
	if n := src.calls.Load(); n != 2 {
		t.Errorf("qfile calls %d, want 2", n)
	}
	// Nothing was ever broadcast.
	methods, _ := up.calls()
	for _, m := range methods {
		if m != "abci_query" {
			t.Errorf("upstream method %s", m)
		}
	}
}

func TestSendOfferedEverywhereWhenSourceUnknown(t *testing.T) {
	up := newUpstream(t)
	gw, _ := newGateway(t, up) // no PayableIndex
	cs := connect(t, gw, wugnot)
	tools := listTools(t, cs)
	for _, n := range []string{"deposit", "transfer", "withdraw"} {
		sch, _ := json.Marshal(tools[n].InputSchema)
		if !strings.Contains(string(sch), `"send":`) || !strings.Contains(string(sch), "Optional ugnot") {
			t.Errorf("%s schema %s", n, sch)
		}
	}
	sch, _ := json.Marshal(tools["total_supply"].InputSchema)
	if strings.Contains(string(sch), `"send"`) {
		t.Errorf("read tool offers send: %s", sch)
	}
	// Failing source → same fallback.
	idx := &PayableIndex{Source: &fakeSource{}}
	if _, known := idx.Lookup(context.Background(), "gno.land/r/demo/none"); known {
		t.Error("unknown realm reported known")
	}
}
