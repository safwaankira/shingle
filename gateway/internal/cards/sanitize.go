package cards

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Skill shape limits (the same as the Gno package p/shingle/v0).
const (
	maxSkills           = 32
	maxSkillID          = 64
	maxSkillName        = 100
	maxSkillDescription = 300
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
//   - every string value goes through SanitizeText first, so the checks
//     below see the text that is served;
//   - every supportedInterfaces entry must be an object whose url is https,
//     on the gateway's own host, with path /a2a/<realmPath> (no user, query
//     or fragment); an empty url is set to that URL and gets the JSONRPC
//     binding and version 1.0 when they are missing (an entry with another
//     binding is dropped); other entries are dropped, and a card left with
//     none gets the gateway's interface;
//   - every skill must be an object with non-empty string id, name and
//     description within the package's length caps (at most 32 skills);
//   - every Shingle Gno extension must bind realmPath to the requested path.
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
	m = walkStrings(m).(map[string]any)
	base, err := url.Parse(publicURL)
	if err != nil || base.Host == "" {
		return nil, false
	}
	own := strings.TrimRight(publicURL, "/") + "/a2a/" + realmPath
	ownPath := strings.TrimRight(base.Path, "/") + "/a2a/" + realmPath
	ifaces, _ := m["supportedInterfaces"].([]any)
	kept := make([]any, 0, len(ifaces))
	for _, it := range ifaces {
		im, ok := it.(map[string]any)
		if !ok {
			continue
		}
		raw, isStr := im["url"].(string)
		if im["url"] != nil && !isStr {
			continue
		}
		if raw == "" {
			if b, _ := im["protocolBinding"].(string); b == "" {
				im["protocolBinding"] = "JSONRPC"
			} else if b != "JSONRPC" {
				continue
			}
			if v, _ := im["protocolVersion"].(string); v == "" {
				im["protocolVersion"] = "1.0"
			}
			im["url"] = own
			kept = append(kept, im)
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, base.Host) || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.Path != ownPath {
			continue
		}
		kept = append(kept, im)
	}
	if len(kept) == 0 {
		kept = []any{map[string]any{"url": own, "protocolBinding": "JSONRPC", "protocolVersion": "1.0"}}
	}
	m["supportedInterfaces"] = kept
	if !validSkills(m["skills"]) {
		return nil, false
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
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, false
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), true
}

// unescapeLen undoes SanitizeText's &lt;/&gt; so length caps count the
// realm's own characters, the same as the Gno package's caps.
var unescapeLen = strings.NewReplacer("&lt;", "<", "&gt;", ">")

// validSkills checks the skills array's shape. It runs on sanitized text.
func validSkills(v any) bool {
	skills, ok := v.([]any)
	if !ok || len(skills) > maxSkills {
		return false
	}
	for _, sk := range skills {
		sm, ok := sk.(map[string]any)
		if !ok {
			return false
		}
		for k, max := range map[string]int{"id": maxSkillID, "name": maxSkillName, "description": maxSkillDescription} {
			str, ok := sm[k].(string)
			if !ok || strings.TrimSpace(str) == "" || utf8.RuneCountInString(unescapeLen.Replace(str)) > max {
				return false
			}
		}
	}
	return true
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
