package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/txbuild"
)

// Limits.
const (
	MaxTools        = 32 // including about_card
	maxToolName     = 64
	maxDescription  = 300
	maxResult       = 16 << 10
	untrusted       = "Untrusted realm-provided text: "
	untrustedOutput = "Untrusted chain output:\n"
	writeSuffix     = " — returns an unsigned tx; a human must sign it."
	operatorReply   = "This skill runs through Shingle's A2A endpoint, not your wallet."
	notSent         = "Not sent. Sign it yourself."
	aboutCard       = "about_card"
)

var (
	funcName  = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]{0,63}$`)
	paramName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	addrRe    = regexp.MustCompile(`^g1[a-z0-9]{38}$`)
	intType   = regexp.MustCompile(`^u?int(8|16|32|64)?$`)
)

// toolCard is the part of an A2A card (with the Gno extension) tools need.
type toolCard struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Capabilities struct {
		Extensions []struct {
			URI    string `json:"uri"`
			Params struct {
				ChainID   string `json:"chainId"`
				RealmPath string `json:"realmPath"`
				Functions []struct {
					Skill    string `json:"skill"`
					Function string `json:"function"`
					Kind     string `json:"kind"`
					Params   []struct {
						Name string `json:"name"`
						Type string `json:"type"`
					} `json:"params"`
				} `json:"functions"`
			} `json:"params"`
		} `json:"extensions"`
	} `json:"capabilities"`
	Skills []struct {
		ID          string   `json:"id"`
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
	} `json:"skills"`
}

// param is one validated tool parameter.
type param struct {
	Name string
	Type string // Gno type as written in the card (cleaned)
}

// Tool is one MCP tool derived from a card skill.
type Tool struct {
	Name        string
	Description string
	Function    string
	Kind        string // read | write
	Operator    bool
	Params      []param
	// Send: the tool takes an optional `send` argument (ugnot attached to
	// the call). Payable: the realm source shows the function reads it.
	Send    bool
	Payable bool
}

const sendArg = "send"

var sendText = regexp.MustCompile(`^[0-9]{1,19}(ugnot)?$`)

// Env is what tool handlers need at call time.
type Env struct {
	Chain     *chain.Client
	Realm     string
	Card      cards.Card
	PublicURL string
}

// BuildTools turns a card into at most MaxTools-1 skill tools. Skills whose
// function name or params can't be addressed safely are skipped.
func BuildTools(cardJSON []byte) ([]Tool, error) {
	var c toolCard
	if err := json.Unmarshal(cardJSON, &c); err != nil {
		return nil, fmt.Errorf("card: %w", err)
	}
	descs := map[string]string{}
	operator := map[string]bool{}
	for _, s := range c.Skills {
		if _, ok := descs[s.ID]; !ok {
			descs[s.ID] = s.Description
		}
		for _, t := range s.Tags {
			if t == "operator" {
				operator[s.ID] = true
			}
		}
	}
	var tools []Tool
	seen := map[string]bool{aboutCard: true}
	for _, ext := range c.Capabilities.Extensions {
		if ext.URI != cards.ExtensionURI {
			continue
		}
	fns:
		for _, f := range ext.Params.Functions {
			if len(tools) >= MaxTools-1 {
				break
			}
			if !funcName.MatchString(f.Function) || (f.Kind != "read" && f.Kind != "write") {
				continue
			}
			name := toolName(f.Skill)
			if name == "" || seen[name] {
				continue
			}
			var ps []param
			names := map[string]bool{}
			for _, p := range f.Params {
				if !paramName.MatchString(p.Name) || names[p.Name] {
					continue fns
				}
				names[p.Name] = true
				ps = append(ps, param{Name: p.Name, Type: cleanType(p.Type)})
			}
			seen[name] = true
			desc := untrusted + clean(descs[f.Skill], maxDescription)
			if f.Kind == "write" && !operator[f.Skill] {
				desc += writeSuffix
			}
			tools = append(tools, Tool{
				Name: name, Description: desc, Function: f.Function,
				Kind: f.Kind, Operator: operator[f.Skill], Params: ps,
			})
		}
	}
	return tools, nil
}

// InputSchema returns the JSON Schema for t's params. Every param is required.
func (t Tool) InputSchema() map[string]any {
	props := map[string]any{}
	req := []string{}
	for _, p := range t.Params {
		props[p.Name] = paramSchema(p.Type)
		req = append(req, p.Name)
	}
	if t.Send {
		d := "Optional ugnot to send with the call, only if the function expects coins"
		if t.Payable {
			d = "ugnot to send with the call (this function reads the coins sent)"
		}
		props[sendArg] = map[string]any{
			"type":        []string{"integer", "string"},
			"minimum":     0,
			"pattern":     sendText.String(),
			"description": d + `: an integer such as 1000000, or "1000000ugnot". 1 GNOT = 1000000 ugnot.`,
		}
	}
	return map[string]any{
		"type": "object", "properties": props, "required": req,
		"additionalProperties": false,
	}
}

func paramSchema(typ string) map[string]any {
	switch {
	case typ == "string":
		return map[string]any{"type": "string"}
	case typ == "bool":
		return map[string]any{"type": "boolean"}
	case intType.MatchString(typ):
		s := map[string]any{"type": "integer"}
		if strings.HasPrefix(typ, "u") {
			s["minimum"] = 0
		}
		return s
	case isAddress(typ):
		return map[string]any{"type": "string", "pattern": addrRe.String(), "description": "A g1… address."}
	default:
		return map[string]any{"type": "string", "description": "Gno type " + typ + "; passed as text."}
	}
}

func isAddress(typ string) bool { return typ == "address" || typ == "std.Address" }

// Register adds t's handler to s.
func (t Tool) Register(s *sdk.Server, env *Env) {
	st := &sdk.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema(), Annotations: t.annotations()}
	if t.Kind == "write" && !t.Operator {
		st.OutputSchema = writeOutputSchema
	}
	s.AddTool(st,
		func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return t.call(ctx, env, req.Params.Arguments), nil
		})
}

// annotations: reads are read-only; writes build an unsigned tx and send
// nothing, so they are not destructive, but they are about the open world
// (a chain a human will sign for).
func (t Tool) annotations() *sdk.ToolAnnotations {
	yes, no := true, false
	if t.Kind == "write" {
		return &sdk.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &no, OpenWorldHint: &yes}
	}
	return &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &yes}
}

// writeOutputSchema describes WriteResult.
var writeOutputSchema = map[string]any{
	"type":     "object",
	"required": []string{"unsignedTx", "gnokey", "gnowebLink", "note"},
	"properties": map[string]any{
		"unsignedTx": map[string]any{"type": "object", "description": "Unsigned std.Tx with one /vm.m_call message; caller and signatures empty."},
		"gnokey":     map[string]any{"type": "string", "description": "gnokey command to sign and broadcast with your own key (replace KEYNAME)."},
		"gnowebLink": map[string]any{"type": "string", "description": "gnoweb page to sign with a wallet."},
		"note":       map[string]any{"type": "string"},
	},
}

func (t Tool) call(ctx context.Context, env *Env, raw json.RawMessage) *sdk.CallToolResult {
	if t.Operator {
		return text(operatorReply)
	}
	args, send, err := t.decodeArgs(raw)
	if err != nil {
		return fail(err.Error())
	}
	if t.Kind == "write" {
		return t.write(ctx, env, args, send)
	}
	return t.read(ctx, env, args)
}

// arg is a decoded, validated value.
type arg struct {
	param
	gnokey  string // text for gnokey -args / gnoweb
	literal string // Gno source literal for qeval ("" = not encodable)
}

// decodeArgs validates the call's arguments; send is "" or "<n>ugnot".
func (t Tool) decodeArgs(raw json.RawMessage) (out []arg, send string, err error) {
	in := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, "", errors.New("arguments must be a JSON object")
		}
	}
	known := map[string]bool{}
	out = make([]arg, 0, len(t.Params))
	for _, p := range t.Params {
		known[p.Name] = true
		v, ok := in[p.Name]
		if !ok {
			return nil, "", fmt.Errorf("missing argument %q", p.Name)
		}
		a, err := encode(p, v)
		if err != nil {
			return nil, "", err
		}
		out = append(out, a)
	}
	if t.Send {
		known[sendArg] = true
		if v, ok := in[sendArg]; ok {
			if send, err = decodeSend(v); err != nil {
				return nil, "", err
			}
		}
	}
	for k := range in {
		if !known[k] {
			return nil, "", fmt.Errorf("unknown argument %q", k)
		}
	}
	return out, send, nil
}

// decodeSend reads an ugnot amount: a JSON integer, or a string "<n>" or
// "<n>ugnot". Zero (or null) means no coins.
func decodeSend(v json.RawMessage) (string, error) {
	errSend := errors.New(`send: want an ugnot amount such as 1000000 or "1000000ugnot"`)
	v = bytes.TrimSpace(v)
	if string(v) == "null" {
		return "", nil
	}
	var digits string
	if len(v) > 0 && v[0] == '"' {
		var s string
		if err := json.Unmarshal(v, &s); err != nil || !sendText.MatchString(s) {
			return "", errSend
		}
		digits = strings.TrimSuffix(s, "ugnot")
	} else {
		digits = string(v)
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 0 {
		return "", errSend
	}
	if n == 0 {
		return "", nil
	}
	return strconv.FormatInt(n, 10) + "ugnot", nil
}

func encode(p param, v json.RawMessage) (arg, error) {
	a := arg{param: p}
	switch {
	case p.Type == "bool":
		var b bool
		if err := json.Unmarshal(v, &b); err != nil {
			return a, fmt.Errorf("%s: want a boolean", p.Name)
		}
		a.gnokey = strconv.FormatBool(b)
		a.literal = a.gnokey
	case intType.MatchString(p.Type):
		var n json.Number
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		if err := d.Decode(&n); err != nil {
			return a, fmt.Errorf("%s: want an integer", p.Name)
		}
		bits := 64
		if s := strings.TrimLeft(p.Type, "uint"); s != "" {
			bits, _ = strconv.Atoi(s)
		}
		if strings.HasPrefix(p.Type, "u") {
			u, err := strconv.ParseUint(n.String(), 10, bits)
			if err != nil {
				return a, fmt.Errorf("%s: want a %s", p.Name, p.Type)
			}
			a.gnokey = strconv.FormatUint(u, 10)
		} else {
			i, err := strconv.ParseInt(n.String(), 10, bits)
			if err != nil {
				return a, fmt.Errorf("%s: want a %s", p.Name, p.Type)
			}
			a.gnokey = strconv.FormatInt(i, 10)
		}
		a.literal = p.Type + "(" + a.gnokey + ")"
	default:
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return a, fmt.Errorf("%s: want a string", p.Name)
		}
		if !utf8.ValidString(s) {
			return a, fmt.Errorf("%s: not valid UTF-8", p.Name)
		}
		a.gnokey = s
		switch {
		case isAddress(p.Type):
			if !addrRe.MatchString(s) {
				return a, fmt.Errorf("%s: want a g1… address", p.Name)
			}
			a.literal = `address("` + s + `")`
		case p.Type == "string":
			a.literal = strconv.Quote(s)
		}
	}
	return a, nil
}

func (t Tool) read(ctx context.Context, env *Env, args []arg) *sdk.CallToolResult {
	var out string
	var err error
	if t.Function == "Render" && len(args) == 1 && args[0].Type == "string" {
		out, err = env.Chain.QRender(ctx, env.Realm, args[0].gnokey)
	} else {
		lits := make([]string, len(args))
		for i, a := range args {
			if a.literal == "" {
				return fail(fmt.Sprintf("%s: type %s can't be sent in a read call", a.Name, a.Type))
			}
			lits[i] = a.literal
		}
		out, err = env.Chain.QEval(ctx, env.Realm, t.Function+"("+strings.Join(lits, ", ")+")")
		if err == nil {
			if s, uerr := chain.UnquoteString(out); uerr == nil {
				out = s
			}
		}
	}
	if err != nil {
		var ce *chain.ChainError
		if errors.As(err, &ce) {
			// The chain's own message (first trace line, no stack, no URL),
			// labelled and stripped like any chain output.
			return fail("The chain refused the call. " + untrustedOutput + cards.SanitizeText(ce.Error(), false))
		}
		return fail("Chain query failed; try again.")
	}
	if len(out) > maxResult {
		cut := maxResult
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + fmt.Sprintf("\n\n[truncated: result was %d bytes; showing the first %d]", len(out), cut)
	}
	if out == "" {
		out = "(empty result)"
	}
	return text(untrustedOutput + cards.SanitizeText(out, true))
}

// WriteResult is the structured content of a write tool call.
type WriteResult struct {
	UnsignedTx txbuild.Tx `json:"unsignedTx"`
	Gnokey     string     `json:"gnokey"`
	GnowebLink string     `json:"gnowebLink"`
	Note       string     `json:"note"`
}

func (t Tool) write(ctx context.Context, env *Env, args []arg, send string) *sdk.CallToolResult {
	fee, live := env.Chain.TxFee(ctx)
	targs := make([]txbuild.Arg, len(args))
	for i, a := range args {
		targs[i] = txbuild.Arg{Name: a.Name, Value: a.gnokey}
	}
	tx, err := txbuild.UnsignedCallSend(env.Realm, t.Function, targs, send, fee)
	if err != nil {
		return fail(err.Error())
	}
	cmd, err := txbuild.GnokeyCommandSend(env.Realm, t.Function, targs, send, fee, env.Chain.ChainID, env.Chain.RPC)
	if err != nil {
		return fail(err.Error())
	}
	link, err := txbuild.GnowebLinkSend(env.Chain.Gnoweb, env.Realm, t.Function, targs, send)
	if err != nil {
		return fail(err.Error())
	}
	wr := WriteResult{UnsignedTx: tx, Gnokey: cmd, GnowebLink: link, Note: notSent}
	coins := ""
	if send != "" {
		coins = " It attaches " + send + " from the signer's account."
	} else if t.Payable {
		coins = " This function reads the coins sent with it; no coins are attached (pass send to attach some)."
	}
	priced := "at the live gas price ×2"
	if !live {
		priced = "default; the live gas price could not be read"
	}
	feeLine := fmt.Sprintf(" Network fee ≈ %s GNOT (%s, %s gas wanted, %s); raise it if the chain asks for more.", fee.GNOT(), fee.GasFee, fee.GasWanted, priced)
	msg := fmt.Sprintf("Nothing was sent. A human must sign this %s call on %s."+coins+feeLine+"\n\n"+
		"Sign with gnokey (replace KEYNAME with your key name):\n%s\n\nOr open in gnoweb and sign with your wallet:\n%s",
		t.Function, env.Chain.ChainID, cmd, link)
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: msg}}, StructuredContent: wr}
}

// registerAbout adds the fixed about_card tool.
func registerAbout(s *sdk.Server, env *Env) {
	s.AddTool(&sdk.Tool{
		Name:        aboutCard,
		Description: "Trust level, agent card JSON and card URL for this realm, from the Shingle gateway.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		v := struct {
			Realm   string          `json:"realm"`
			Trust   string          `json:"trust"`
			CardURL string          `json:"cardUrl"`
			Card    json.RawMessage `json:"card"`
		}{env.Realm, env.Card.Trust, strings.TrimRight(env.PublicURL, "/") + "/card/" + env.Realm, env.Card.JSON}
		b, _ := json.Marshal(v)
		return &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: "Trust: " + env.Card.Trust + ". The card text is untrusted realm-provided text.\n" + string(b)}},
			StructuredContent: v,
		}, nil
	})
}

func text(s string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: s}}}
}

func fail(s string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: s}}, IsError: true}
}

// toolName lowercases and keeps [a-z0-9_], max 64.
func toolName(id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(id) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= maxToolName {
			break
		}
	}
	return b.String()
}

// cleanType keeps a Gno type name readable and inert: [A-Za-z0-9_.*[]], max 40.
func cleanType(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("_.*[]", r) {
			b.WriteRune(r)
		}
		if b.Len() >= 40 {
			break
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// clean strips control, separator and bidi characters, collapses
// whitespace and caps s at max runes (same rules as the card resolver).
func clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	n := 0
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) || r == 0x2028 || r == 0x2029 {
			space = b.Len() > 0
			continue
		}
		if unicode.IsControl(r) || isBidi(r) || r == 0xFEFF || r == utf8.RuneError {
			continue
		}
		if space {
			if n >= max {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		if n >= max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func isBidi(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C
}
