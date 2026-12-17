package cards

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

// Caps on realm-provided strings in an auto card.
const (
	maxDescription = 300
	maxName        = 100
)

// ExtensionURI identifies the Gno binding extension, same as the package.
const ExtensionURI = "https://github.com/safwaankira/shingle/ext/gno/v0"

const noDescription = "No description from the author."

var hiddenPrefix = regexp.MustCompile(`^(Admin|Mod|Set|Init|Upgrade)`)

// The card shape below mirrors p/shingle/v0 Card.JSON() field for field.
type agentCard struct {
	Name                string       `json:"name"`
	Description         string       `json:"description"`
	Version             string       `json:"version"`
	SupportedInterfaces []agentIface `json:"supportedInterfaces"`
	Capabilities        capabilities `json:"capabilities"`
	DefaultInputModes   []string     `json:"defaultInputModes"`
	DefaultOutputModes  []string     `json:"defaultOutputModes"`
	Skills              []agentSkill `json:"skills"`
}

type agentIface struct {
	URL             string `json:"url"`
	ProtocolBinding string `json:"protocolBinding"`
	ProtocolVersion string `json:"protocolVersion"`
}

type capabilities struct {
	Streaming         bool        `json:"streaming"`
	PushNotifications bool        `json:"pushNotifications"`
	Extensions        []extension `json:"extensions"`
}

type extension struct {
	URI         string    `json:"uri"`
	Description string    `json:"description"`
	Required    bool      `json:"required"`
	Params      extParams `json:"params"`
}

type extParams struct {
	ChainID   string    `json:"chainId"`
	RealmPath string    `json:"realmPath"`
	Functions []extFunc `json:"functions"`
}

type extFunc struct {
	Skill    string     `json:"skill"`
	Function string     `json:"function"`
	Kind     string     `json:"kind"`
	Params   []extParam `json:"params"`
}

type extParam struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type agentSkill struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Examples    []string `json:"examples"`
}

// AutoCard builds an UNVERIFIED A2A v1.0 card from a $help&json doc: one
// skill per exported function, write if crossing else read. Admin-style
// functions are hidden unless nothing else is left. All realm-provided
// text is cleaned and capped.
func AutoCard(realmPath, chainID, publicURL string, doc chain.HelpDoc) ([]byte, error) {
	var shown, hidden []chain.HelpFunc
	for _, f := range doc.Functions {
		if hiddenPrefix.MatchString(f.Name) {
			hidden = append(hidden, f)
		} else {
			shown = append(shown, f)
		}
	}
	if len(shown) == 0 {
		shown = hidden
	}

	card := agentCard{
		Name:        clean(titleCase(nameSegment(realmPath)), maxName),
		Description: "Auto card for " + realmPath + ", built from its exported functions. Not written by the realm's author.",
		Version:     "0.0.0",
		SupportedInterfaces: []agentIface{{
			URL:             strings.TrimRight(publicURL, "/") + "/a2a/" + realmPath,
			ProtocolBinding: "JSONRPC",
			ProtocolVersion: "1.0",
		}},
		Capabilities: capabilities{Extensions: []extension{{
			URI:         ExtensionURI,
			Description: "Gno realm binding",
			Params: extParams{
				ChainID:   chainID,
				RealmPath: realmPath,
				Functions: []extFunc{},
			},
		}}},
		DefaultInputModes:  []string{"application/json", "text/plain"},
		DefaultOutputModes: []string{"application/json", "text/markdown"},
		Skills:             []agentSkill{},
	}

	seen := map[string]bool{}
	for _, f := range shown {
		// A card holds at most maxSkills skills (the package's cap, checked
		// again in sanitizeCard): larger realms list their first 32.
		if len(card.Skills) == maxSkills {
			break
		}
		fname := clean(f.Name, maxName)
		if fname == "" {
			continue
		}
		id := skillID(fname)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		kind := "read"
		if f.Crossing {
			kind = "write"
		}
		desc := clean(f.Doc, maxDescription)
		if desc == "" {
			desc = noDescription
		}
		params := []extParam{}
		for _, p := range f.Params {
			params = append(params, extParam{Name: clean(p.Name, maxName), Type: clean(p.Type, maxName)})
		}
		card.Skills = append(card.Skills, agentSkill{
			ID: id, Name: fname, Description: desc,
			Tags: []string{kind, "gno"}, Examples: []string{},
		})
		ext := &card.Capabilities.Extensions[0].Params
		ext.Functions = append(ext.Functions, extFunc{Skill: id, Function: fname, Kind: kind, Params: params})
	}
	return json.Marshal(card)
}

// clean strips control, line/paragraph-separator and bidi-override
// characters (whitespace controls become spaces), collapses runs of spaces,
// trims, and caps the result at max runes.
func clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == '\r' || r == '\u2028' || r == '\u2029' || unicode.IsSpace(r):
			if b.Len() > 0 {
				space = true
			}
			continue
		case unicode.IsControl(r), isBidi(r), r == '\uFEFF', r == utf8.RuneError:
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
	return (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') || r == '\u200E' || r == '\u200F' || r == '\u061C'
}

func lastSegment(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

var versionSeg = regexp.MustCompile(`^v[0-9]+$`)

// nameSegment is the last path segment that is not a version (v0, v12...):
// .../boards2/v0 names "boards2".
func nameSegment(p string) string {
	segs := strings.Split(p, "/")
	for i := len(segs) - 1; i > 0; i-- {
		if !versionSeg.MatchString(segs[i]) {
			return segs[i]
		}
	}
	return lastSegment(p)
}

// titleCase turns "dice_roller" into "Dice Roller".
func titleCase(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// skillID turns "BalanceOf" into "balance_of"; only [a-z0-9_] survive.
func skillID(name string) string {
	var b strings.Builder
	prevLower := false
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			if prevLower {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			prevLower = false
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevLower = true
		case r == '_':
			b.WriteByte('_')
			prevLower = false
		}
	}
	return strings.Trim(b.String(), "_")
}
