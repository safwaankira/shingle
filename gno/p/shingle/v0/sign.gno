package shingle

import (
	"strings"

	"gno.land/p/nt/markdown/sanitize/v0"
)

// Sign renders the card as gnoweb markdown: the name as a heading, the badge
// (e.g. "VERIFIED"), the description as a blockquote and a "Menu" table of
// skills. Every field is escaped; write skills are marked "you sign".
func (c *Card) Sign(badge string) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(sanitize.InlineText(c.Name))
	b.WriteString("\n\n**")
	b.WriteString(sanitize.InlineText(badge))
	b.WriteString("**\n\n")
	b.WriteString(strings.TrimSpace(sanitize.Blockquote(c.Description)))
	b.WriteString("\n\n## Menu\n\n")
	b.WriteString("| Skill | Kind | Function |\n")
	b.WriteString("| --- | --- | --- |\n")
	for _, s := range c.skills {
		kind := string(s.Kind)
		if s.Kind == Write {
			kind = "write, you sign"
		}
		b.WriteString("| ")
		b.WriteString(sanitize.TableCell(s.Name))
		b.WriteString(" | ")
		b.WriteString(sanitize.TableCell(kind))
		b.WriteString(" | ")
		b.WriteString(sanitize.TableCell(signature(s)))
		b.WriteString(" |\n")
	}
	return b.String()
}

// signature returns "Function(name type, ...)".
func signature(s Skill) string {
	parts := make([]string, len(s.Params))
	for i, p := range s.Params {
		parts[i] = strings.TrimSpace(p.Name + " " + p.Type)
	}
	return s.Function + "(" + strings.Join(parts, ", ") + ")"
}
