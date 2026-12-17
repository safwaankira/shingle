// Package sign renders a realm's agent card as a hanging painted tavern sign
// (SVG): two chains, a bevelled walnut board with oak grain that differs per
// realm (deterministic from the path), a gilt title, a wax trust seal and a
// chalkboard menu of up to 8 skills. All card text is XML-escaped and
// length-clamped. Renders are cached per realm for 60 s.
package sign

import (
	"container/list"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Palette (SPEC art direction; T08 exact values).
const (
	Walnut     = "#3B2416"
	Oak        = "#6B4426"
	Gilt       = "#D4A72C"
	Chalkboard = "#1F2A24"
	Chalk      = "#EDE6D6"
	Ember      = "#C4532B"
	Ink        = "#14100C"
)

// SealColor is the wax colour per trust level.
var SealColor = map[string]string{
	"VERIFIED":   "#D4A72C",
	"APPROVED":   "#3F7D4E",
	"DRAFT":      "#D98A1E",
	"UNVERIFIED": "#7A7A72",
}

// Limits.
const (
	Width      = 640
	MaxSkills  = 8
	maxTitle   = 34 // runes
	maxSkill   = 30 // runes per skill name on the board
	maxPath    = 64 // runes
	TTL        = 60 * time.Second
	cacheMax   = 500
	rowHeight  = 36
	boardTop   = 64
	boardLeft  = 34
	boardRight = Width - 34
	menuTop    = 186
)

//go:embed fonts/fell-sign.woff2
var fellFont []byte

//go:embed fonts/kalam-sign.woff2
var kalamFont []byte

var fontCSS = "@font-face{font-family:'Shingle Fell';src:url(data:font/woff2;base64," +
	base64.StdEncoding.EncodeToString(fellFont) + ") format('woff2')}" +
	"@font-face{font-family:'Shingle Kalam';src:url(data:font/woff2;base64," +
	base64.StdEncoding.EncodeToString(kalamFont) + ") format('woff2')}"

// Skill is one menu line.
type Skill struct {
	Name     string
	Kind     string // read | write
	Operator bool   // runs via Shingle's operator, not the user's wallet
}

// Sign is what gets painted.
type Sign struct {
	Title string
	Path  string
	Trust string
	Menu  []Skill
	More  int // skills not shown
}

// FromCard reads the parts of an A2A card (with the Gno extension) a sign
// needs. Kinds come from the extension's function list, else the skill tags.
func FromCard(cardJSON []byte, realmPath, trust string) (Sign, error) {
	var c struct {
		Name   string `json:"name"`
		Skills []struct {
			ID   string   `json:"id"`
			Name string   `json:"name"`
			Tags []string `json:"tags"`
		} `json:"skills"`
		Capabilities struct {
			Extensions []struct {
				Params struct {
					Functions []struct {
						Skill string `json:"skill"`
						Kind  string `json:"kind"`
					} `json:"functions"`
				} `json:"params"`
			} `json:"extensions"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(cardJSON, &c); err != nil {
		return Sign{}, fmt.Errorf("sign: card: %w", err)
	}
	kinds := map[string]string{}
	for _, e := range c.Capabilities.Extensions {
		for _, f := range e.Params.Functions {
			kinds[f.Skill] = f.Kind
		}
	}
	s := Sign{Title: c.Name, Path: realmPath, Trust: trust}
	for _, sk := range c.Skills {
		k := kinds[sk.ID]
		op := false
		for _, t := range sk.Tags {
			switch t {
			case "write", "read":
				if k == "" {
					k = t
				}
			case "operator":
				op = true
			}
		}
		if k != "write" {
			k = "read"
		}
		name := sk.Name
		if strings.TrimSpace(name) == "" {
			name = sk.ID
		}
		if len(s.Menu) < MaxSkills {
			s.Menu = append(s.Menu, Skill{Name: name, Kind: k, Operator: op})
		} else {
			s.More++
		}
	}
	return s, nil
}

// Options for Render.
type Options struct {
	// EmbedFonts inlines subsets of IM Fell English SC and Kalam (about
	// 52 KB) so the SVG stands alone. Off: the page's own fonts are used.
	EmbedFonts bool
}

// Height of the rendered sign for n menu rows (+1 when there is a "more" line).
func Height(rows int) int {
	if rows < 1 {
		rows = 1
	}
	return menuTop + rows*rowHeight + 58
}

// Render paints s as an SVG document.
func Render(s Sign, o Options) string {
	rows := len(s.Menu)
	if s.More > 0 {
		rows++
	}
	if len(s.Menu) == 0 {
		rows = 1
	}
	h := Height(rows)
	boardBottom := h - 14
	rng := rand.New(rand.NewPCG(seed(s.Path), 0x5348494e474c45))

	var b strings.Builder
	b.Grow(8 << 10)
	title := clamp(s.Title, maxTitle)
	if title == "" {
		title = "Unnamed realm"
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`,
		Width, h, Width, h, esc("Sign for "+title+", trust "+trustLabel(s.Trust)))
	b.WriteString(`<title>` + esc(title) + `</title><defs><style>`)
	if o.EmbedFonts {
		b.WriteString(fontCSS)
	}
	b.WriteString(`.t{font-family:'Shingle Fell','IM Fell English SC',Georgia,serif}.c{font-family:'Shingle Kalam',Kalam,'Comic Neue',cursive}</style>`)
	// Grain gradient and bevel light.
	b.WriteString(`<linearGradient id="wood" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#7A5230"/><stop offset=".5" stop-color="` + Oak + `"/><stop offset="1" stop-color="#55361E"/></linearGradient>`)
	b.WriteString(`<linearGradient id="gilt" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#F3D77A"/><stop offset=".55" stop-color="` + Gilt + `"/><stop offset="1" stop-color="#9C7414"/></linearGradient>`)
	b.WriteString(`<radialGradient id="wax" cx=".38" cy=".34" r=".75"><stop offset="0" stop-color="#fff" stop-opacity=".35"/><stop offset=".45" stop-color="#fff" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".35"/></radialGradient>`)
	b.WriteString(`<filter id="chalk" x="-2%" y="-10%" width="104%" height="120%"><feTurbulence type="fractalNoise" baseFrequency="1.6" numOctaves="1" seed="3" result="n"/><feDisplacementMap in="SourceGraphic" in2="n" scale="1.4"/></filter>`)
	b.WriteString(`</defs>`)

	// Chains.
	for _, x := range []int{150, Width - 150} {
		chain(&b, x, 0, boardTop+6)
	}
	// Board: shadow, walnut frame, oak face, bevel lines.
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="16" fill="%s" opacity=".55"/>`, boardLeft+5, boardTop+8, boardRight-boardLeft, boardBottom-boardTop, Ink)
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="16" fill="%s"/>`, boardLeft, boardTop, boardRight-boardLeft, boardBottom-boardTop, Walnut)
	fx, fy, fw, fh := boardLeft+12, boardTop+12, boardRight-boardLeft-24, boardBottom-boardTop-24
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="9" fill="url(#wood)"/>`, fx, fy, fw, fh)
	grain(&b, rng, fx, fy, fw, fh)
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="9" fill="none" stroke="#000" stroke-opacity=".45" stroke-width="2"/>`, fx, fy, fw, fh)
	fmt.Fprintf(&b, `<path d="M%d %d H%d" stroke="#C99A62" stroke-opacity=".35" stroke-width="2"/>`, boardLeft+16, boardTop+3, boardRight-16)
	// Chain eyes on the board.
	for _, x := range []int{150, Width - 150} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="7" fill="%s" stroke="#9A9184" stroke-width="3"/>`, x, boardTop+6, Ink)
	}

	// Gilt title, sized to fit beside the seal.
	size := 44.0
	if w := approxWidth(title, size); w > 430 {
		size = math.Max(22, size*430/w)
	}
	ty := boardTop + 66
	fmt.Fprintf(&b, `<text class="t" x="%d" y="%d" font-size="%.1f" fill="%s" opacity=".7">%s</text>`, fx+26, ty+2, size, Ink, esc(title))
	fmt.Fprintf(&b, `<text class="t" x="%d" y="%d" font-size="%.1f" fill="url(#gilt)" stroke="#5A3F0C" stroke-width=".6">%s</text>`, fx+24, ty, size, esc(title))
	fmt.Fprintf(&b, `<text class="t" x="%d" y="%d" font-size="13" fill="%s" fill-opacity=".8" letter-spacing=".4">%s</text>`, fx+26, ty+26, Chalk, esc(middle(clamp(s.Path, maxPath), 46)))

	seal(&b, rng, boardRight-84, boardTop+62, s.Trust)

	// Chalkboard.
	cx, cy := fx+22, menuTop-12
	cw, ch := fw-44, rows*rowHeight+28
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="6" fill="%s" stroke="#2B1A0F" stroke-width="5"/>`, cx, cy, cw, ch, Chalkboard)
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="4" fill="%s" fill-opacity=".05"/>`, cx+8, cy+8, cw-16, ch-16, Chalk)
	b.WriteString(`<g filter="url(#chalk)">`)
	y := menuTop + 18
	if len(s.Menu) == 0 {
		fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="20" fill="%s" fill-opacity=".7">No public functions.</text>`, cx+22, y, Chalk)
	}
	for i, m := range s.Menu {
		name := clamp(m.Name, maxSkill)
		fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="21" fill="%s">%s</text>`, cx+22, y, Chalk, esc(name))
		// Dotted leader to the kind.
		fmt.Fprintf(&b, `<path d="M%d %d H%d" stroke="%s" stroke-opacity=".3" stroke-width="1.6" stroke-dasharray="1 7" stroke-linecap="round"/>`,
			cx+30+int(approxWidth(name, 21)*0.86), y-5, cx+cw-130, Chalk)
		kx := cx + cw - 22
		switch {
		case m.Operator:
			fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="16" fill="%s" text-anchor="end">via Shingle</text>`, kx, y, Gilt)
		case m.Kind == "write":
			fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="16" fill="%s" text-anchor="end">write</text>`, kx-26, y, "#F0B49C")
			quill(&b, kx-18, y-17)
		default:
			fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="16" fill="%s" fill-opacity=".75" text-anchor="end">read</text>`, kx, y, Chalk)
		}
		if i < len(s.Menu)-1 || s.More > 0 {
			jit := rng.Float64()*3 - 1.5
			fmt.Fprintf(&b, `<path d="M%d %.1f Q%d %.1f %d %.1f" stroke="%s" stroke-opacity=".12" fill="none"/>`,
				cx+18, float64(y)+12+jit, cx+cw/2, float64(y)+14-jit, cx+cw-18, float64(y)+12+jit/2, Chalk)
		}
		y += rowHeight
	}
	if s.More > 0 {
		fmt.Fprintf(&b, `<text class="c" x="%d" y="%d" font-size="18" fill="%s" fill-opacity=".7">+%d more</text>`, cx+22, y, Chalk, s.More)
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

// chain draws oval iron links from y0 to y1 at x.
func chain(b *strings.Builder, x, y0, y1 int) {
	b.WriteString(`<g fill="none" stroke-linecap="round">`)
	for y, i := y0-4, 0; y < y1-6; y, i = y+13, i+1 {
		if i%2 == 0 {
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="10" height="18" rx="5" stroke="#1A1714" stroke-width="5"/><rect x="%d" y="%d" width="10" height="18" rx="5" stroke="#9A9184" stroke-width="2.6"/>`, x-5, y, x-5, y)
		} else {
			fmt.Fprintf(b, `<path d="M%d %d V%d" stroke="#1A1714" stroke-width="5"/><path d="M%d %d V%d" stroke="#B5AC9C" stroke-width="2.4"/>`, x, y+2, y+16, x, y+2, y+16)
		}
	}
	b.WriteString(`</g>`)
}

// grain draws faint wavy grain lines and a knot or two, from rng.
func grain(b *strings.Builder, rng *rand.Rand, x, y, w, h int) {
	fmt.Fprintf(b, `<g fill="none" stroke-linecap="round"><clipPath id="face"><rect x="%d" y="%d" width="%d" height="%d" rx="9"/></clipPath><g clip-path="url(#face)">`, x, y, w, h)
	lines := 16 + rng.IntN(8)
	for i := 0; i < lines; i++ {
		yy := float64(y) + float64(h)*(float64(i)+rng.Float64())/float64(lines)
		amp := 2 + rng.Float64()*7
		ph := rng.Float64() * 2 * math.Pi
		var d strings.Builder
		fmt.Fprintf(&d, "M%d %.1f", x-4, yy)
		for sx := 0; sx <= w+8; sx += 40 {
			fmt.Fprintf(&d, " Q%.1f %.1f %d %.1f", float64(x+sx)+20, yy+amp*math.Sin(ph+float64(sx)/53), x+sx+40, yy+amp*math.Sin(ph+float64(sx+40)/61))
		}
		col := "#2A170B"
		if rng.IntN(3) == 0 {
			col = "#A06F42"
		}
		fmt.Fprintf(b, `<path d="%s" stroke="%s" stroke-opacity="%.2f" stroke-width="%.1f"/>`, d.String(), col, 0.12+rng.Float64()*0.18, 0.8+rng.Float64()*1.6)
	}
	knots := 1 + rng.IntN(2)
	for i := 0; i < knots; i++ {
		kx := float64(x) + 40 + rng.Float64()*float64(w-80)
		ky := float64(y) + 20 + rng.Float64()*float64(h-40)
		for r := 3.0; r < 16; r += 4 {
			fmt.Fprintf(b, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" stroke="#2A170B" stroke-opacity=".25"/>`, kx, ky, r*1.9, r*0.8)
		}
	}
	b.WriteString(`</g></g>`)
}

// seal draws a wax seal with an uneven rim at (cx, cy).
func seal(b *strings.Builder, rng *rand.Rand, cx, cy int, trust string) {
	col, ok := SealColor[trust]
	if !ok {
		col = SealColor["UNVERIFIED"]
	}
	var d strings.Builder
	n := 22
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		r := 48 + rng.Float64()*5
		px, py := float64(cx)+r*math.Cos(a), float64(cy)+r*math.Sin(a)
		if i == 0 {
			fmt.Fprintf(&d, "M%.1f %.1f", px, py)
		} else {
			fmt.Fprintf(&d, " L%.1f %.1f", px, py)
		}
	}
	d.WriteString("Z")
	fmt.Fprintf(b, `<g transform="rotate(%.1f %d %d)">`, rng.Float64()*16-8, cx, cy)
	fmt.Fprintf(b, `<path d="%s" fill="%s" opacity=".5" transform="translate(3 4)"/>`, d.String(), Ink)
	fmt.Fprintf(b, `<path d="%s" fill="%s"/><path d="%s" fill="url(#wax)"/>`, d.String(), col, d.String())
	fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="41" fill="none" stroke="#000" stroke-opacity=".28" stroke-width="2"/>`, cx, cy)
	fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="38" fill="none" stroke="#fff" stroke-opacity=".22"/>`, cx, cy)
	fmt.Fprintf(b, `<text class="t" x="%d" y="%d" font-size="11" text-anchor="middle" fill="%s" letter-spacing=".2">%s</text>`, cx, cy+4, Ink, esc(trustLabel(trust)))
	b.WriteString(`</g>`)
}

// quill is a small feather: "you sign this".
func quill(b *strings.Builder, x, y int) {
	fmt.Fprintf(b, `<g transform="translate(%d %d)" aria-hidden="true"><path d="M2 20 C6 12 10 5 18 1 C16 8 12 14 5 18 Z" fill="%s" fill-opacity=".9"/><path d="M1 21 L12 9" stroke="%s" stroke-width="1.2"/></g>`, x, y, "#F0B49C", Chalkboard)
}

func trustLabel(t string) string {
	if _, ok := SealColor[t]; ok {
		return t
	}
	return "UNVERIFIED"
}

func seed(path string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(path))
	return h.Sum64()
}

// approxWidth estimates rendered width (serif/hand fonts, ~0.56 em per rune).
func approxWidth(s string, size float64) float64 {
	return float64(utf8.RuneCountInString(s)) * size * 0.56
}

// clamp removes control and format runes, collapses spaces and caps s at n
// runes (with an ellipsis).
func clamp(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	count, space := 0, false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029 {
			continue
		}
		if count >= n {
			return strings.TrimSpace(b.String()) + "…"
		}
		if space {
			b.WriteByte(' ')
			count++
			space = false
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// middle shortens s to n runes with an ellipsis in the middle, keeping the
// realm's own name at the end visible.
func middle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	tail := n * 3 / 5
	return string(r[:n-tail-1]) + "…" + string(r[len(r)-tail:])
}

// esc escapes text for XML content and attributes.
func esc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Cache holds rendered signs per key for TTL (LRU, bounded).
type Cache struct {
	Now func() time.Time

	mu    sync.Mutex
	lru   *list.List
	items map[string]*list.Element
}

type entry struct {
	key     string
	svg     string
	expires time.Time
}

func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Get returns a cached SVG.
func (c *Cache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return "", false
	}
	e := el.Value.(*entry)
	if !c.now().Before(e.expires) {
		c.lru.Remove(el)
		delete(c.items, key)
		return "", false
	}
	c.lru.MoveToFront(el)
	return e.svg, true
}

// Put stores svg under key for TTL.
func (c *Cache) Put(key, svg string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]*list.Element{}
		c.lru = list.New()
	}
	if el, ok := c.items[key]; ok {
		el.Value = &entry{key, svg, c.now().Add(TTL)}
		c.lru.MoveToFront(el)
		return
	}
	c.items[key] = c.lru.PushFront(&entry{key, svg, c.now().Add(TTL)})
	for c.lru.Len() > cacheMax {
		old := c.lru.Back()
		c.lru.Remove(old)
		delete(c.items, old.Value.(*entry).key)
	}
}
