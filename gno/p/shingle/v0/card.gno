// Package shingle lets a Gno realm publish an A2A v1.0 agent card, render
// it as a gnoweb "sign", and track A2A tasks in a TaskBook.
//
// It is a pure package: realms keep their Card and TaskBook as their own
// package-level variables.
package shingle

import (
	"strconv"
	"strings"
)

// Kind says whether a skill only reads state or changes it.
type Kind string

const (
	Read  Kind = "read"
	Write Kind = "write"
)

const (
	MaxCardDescription  = 500
	MaxSkillDescription = 300
	MaxSkills           = 32

	ExtensionURI = "https://github.com/safwaankira/shingle/ext/gno/v0"
)

// Param is one parameter of the realm function behind a skill.
type Param struct {
	Name, Type string
}

// Skill is one thing an agent can ask the realm to do.
type Skill struct {
	ID, Name, Description string
	Tags, Examples        []string
	Kind                  Kind
	Function              string
	Params                []Param
}

// Card is a realm's agent card.
type Card struct {
	Name, Description, Version, RealmPath, ChainID, InterfaceURL string

	skills []Skill
}

// NewCard builds a card with no skills.
func NewCard(name, description, version, realmPath, chainID, interfaceURL string) *Card {
	if name == "" {
		panic("shingle: card name is required")
	}
	if description == "" {
		panic("shingle: card description is required")
	}
	if version == "" {
		panic("shingle: card version is required")
	}
	if realmPath == "" {
		panic("shingle: card realm path is required")
	}
	if len(description) > MaxCardDescription {
		panic("shingle: card description longer than " + strconv.Itoa(MaxCardDescription) + " bytes")
	}
	return &Card{
		Name:         name,
		Description:  description,
		Version:      version,
		RealmPath:    realmPath,
		ChainID:      chainID,
		InterfaceURL: interfaceURL,
	}
}

// AddSkill validates s and appends it to the card. Tags always end up
// containing the skill kind and "gno".
func (c *Card) AddSkill(s Skill) {
	if s.ID == "" {
		panic("shingle: skill id is required")
	}
	for _, existing := range c.skills {
		if existing.ID == s.ID {
			panic("shingle: duplicate skill id " + strconv.Quote(s.ID))
		}
	}
	if s.Name == "" {
		panic("shingle: skill name required")
	}
	if s.Function == "" {
		panic("shingle: skill function is required")
	}
	if s.Kind != Read && s.Kind != Write {
		panic("shingle: skill kind must be read or write")
	}
	if len(s.Description) > MaxSkillDescription {
		panic("shingle: skill description longer than " + strconv.Itoa(MaxSkillDescription) + " bytes")
	}
	if len(c.skills) >= MaxSkills {
		panic("shingle: card already has " + strconv.Itoa(MaxSkills) + " skills")
	}

	s.Tags = copyStrings(s.Tags)
	s.Examples = copyStrings(s.Examples)
	s.Params = copyParams(s.Params)
	if !hasString(s.Tags, string(s.Kind)) {
		s.Tags = append(s.Tags, string(s.Kind))
	}
	if !hasString(s.Tags, "gno") {
		s.Tags = append(s.Tags, "gno")
	}
	c.skills = append(c.skills, s)
}

// Skills returns a copy of the card's skills.
func (c *Card) Skills() []Skill {
	out := make([]Skill, len(c.skills))
	for i, s := range c.skills {
		s.Tags = copyStrings(s.Tags)
		s.Examples = copyStrings(s.Examples)
		s.Params = copyParams(s.Params)
		out[i] = s
	}
	return out
}

// JSON returns the card as an A2A v1.0 AgentCard. Key order is fixed.
func (c *Card) JSON() string {
	var b strings.Builder
	b.WriteString(`{"name":`)
	b.WriteString(Quote(c.Name))
	b.WriteString(`,"description":`)
	b.WriteString(Quote(c.Description))
	b.WriteString(`,"version":`)
	b.WriteString(Quote(c.Version))
	b.WriteString(`,"supportedInterfaces":[{"url":`)
	b.WriteString(Quote(c.InterfaceURL + "/a2a/" + c.RealmPath))
	b.WriteString(`,"protocolBinding":"JSONRPC","protocolVersion":"1.0"}]`)

	b.WriteString(`,"capabilities":{"streaming":false,"pushNotifications":false,"extensions":[{"uri":`)
	b.WriteString(Quote(ExtensionURI))
	b.WriteString(`,"description":"Gno realm binding","required":false,"params":{"chainId":`)
	b.WriteString(Quote(c.ChainID))
	b.WriteString(`,"realmPath":`)
	b.WriteString(Quote(c.RealmPath))
	b.WriteString(`,"functions":[`)
	for i, s := range c.skills {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"skill":`)
		b.WriteString(Quote(s.ID))
		b.WriteString(`,"function":`)
		b.WriteString(Quote(s.Function))
		b.WriteString(`,"kind":`)
		b.WriteString(Quote(string(s.Kind)))
		b.WriteString(`,"params":[`)
		for j, p := range s.Params {
			if j > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"name":`)
			b.WriteString(Quote(p.Name))
			b.WriteString(`,"type":`)
			b.WriteString(Quote(p.Type))
			b.WriteString("}")
		}
		b.WriteString("]}")
	}
	b.WriteString("]}}]}")

	b.WriteString(`,"defaultInputModes":["application/json","text/plain"]`)
	b.WriteString(`,"defaultOutputModes":["application/json","text/markdown"]`)

	b.WriteString(`,"skills":[`)
	for i, s := range c.skills {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":`)
		b.WriteString(Quote(s.ID))
		b.WriteString(`,"name":`)
		b.WriteString(Quote(s.Name))
		b.WriteString(`,"description":`)
		b.WriteString(Quote(s.Description))
		b.WriteString(`,"tags":`)
		writeStringArray(&b, s.Tags)
		b.WriteString(`,"examples":`)
		writeStringArray(&b, s.Examples)
		b.WriteString("}")
	}
	b.WriteString("]}")
	return b.String()
}

// Quote returns s as a JSON string literal. Quotes, backslashes and all
// control characters are escaped; invalid UTF-8 becomes U+FFFD; U+2028 and
// U+2029 are escaped so the output is also safe inside JavaScript.
func Quote(s string) string {
	const hexDigits = "0123456789abcdef"
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[r>>4])
			b.WriteByte(hexDigits[r&0xf])
		case r == 0x2028:
			b.WriteString(` `)
		case r == 0x2029:
			b.WriteString(` `)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func writeStringArray(b *strings.Builder, ss []string) {
	b.WriteString("[")
	for i, s := range ss {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(Quote(s))
	}
	b.WriteString("]")
}

func hasString(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func copyStrings(ss []string) []string {
	out := make([]string, len(ss))
	copy(out, ss)
	return out
}

func copyParams(ps []Param) []Param {
	out := make([]Param, len(ps))
	copy(out, ps)
	return out
}
