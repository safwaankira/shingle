package cards

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"unicode"
)

// SanitizeText removes control characters (keeping \n and \t when
// keepLines), line/paragraph separators and bidi/format runes, and
// HTML-escapes < and >. Used on every card string and every chain output
// the gateway serves.
func SanitizeText(s string, keepLines bool) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case keepLines && (r == '\n' || r == '\t'):
			b.WriteRune(r)
		case unicode.IsControl(r), r == 0x2028, r == 0x2029, IsBidiOrFormat(r):
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// IsBidiOrFormat reports LRM/RLM, bidi embeddings/overrides, isolates, the
// Arabic letter mark and the BOM.
func IsBidiOrFormat(r rune) bool {
	return r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x061C || r == 0xFEFF
}

// sanitizeCard checks and rewrites a card before it is served:
//   - it must pass ValidCardJSON;
//   - supportedInterfaces[0].url must be https on the gateway's own host; a
//     card with no interface URL gets the gateway's /a2a/<path> URL;
//   - every Shingle Gno extension must bind realmPath to the requested path;
//   - every string value goes through SanitizeText.
func sanitizeCard(s, realmPath, publicURL string) ([]byte, bool) {
	if !ValidCardJSON(s) {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, false
	}
	base, err := url.Parse(publicURL)
	if err != nil || base.Host == "" {
		return nil, false
	}
	own := strings.TrimRight(publicURL, "/") + "/a2a/" + realmPath
	ifaces, _ := m["supportedInterfaces"].([]any)
	if len(ifaces) == 0 {
		m["supportedInterfaces"] = []any{map[string]any{"url": own, "protocolBinding": "JSONRPC", "protocolVersion": "1.0"}}
	} else {
		first, ok := ifaces[0].(map[string]any)
		if !ok {
			return nil, false
		}
		raw, _ := first["url"].(string)
		if raw == "" {
			first["url"] = own
		} else {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, base.Host) || u.User != nil {
				return nil, false
			}
		}
	}
	if caps, ok := m["capabilities"].(map[string]any); ok {
		exts, _ := caps["extensions"].([]any)
		for _, e := range exts {
			em, ok := e.(map[string]any)
			if !ok || em["uri"] != ExtensionURI {
				continue
			}
			params, _ := em["params"].(map[string]any)
			if rp, _ := params["realmPath"].(string); rp != realmPath {
				return nil, false
			}
		}
	}
	clean := walkStrings(m)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(clean); err != nil {
		return nil, false
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), true
}

func walkStrings(v any) any {
	switch t := v.(type) {
	case string:
		return SanitizeText(t, false)
	case map[string]any:
		for k, x := range t {
			t[k] = walkStrings(x)
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = walkStrings(x)
		}
		return t
	default:
		return v
	}
}
