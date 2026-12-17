// Package txbuild builds unsigned Gno call transactions, ready gnokey
// commands and gnoweb action links. Pure functions: nothing here signs or
// broadcasts, and there is no key material anywhere in this package.
package txbuild

import (
	"errors"
	"net/url"
	"strings"
)

// Fixed fee for every built call (SPEC: the human may raise it).
const (
	GasFee    = "1000000ugnot"
	GasWanted = "5000000"
)

// KeyPlaceholder stands in for the signer's gnokey key name. It is plain
// text, so a pasted command never hits shell redirection.
const KeyPlaceholder = "KEYNAME"

// ErrNewline is returned when any value holds a line break: gnokey -args
// and gnoweb form fields are single-line.
var ErrNewline = errors.New("argument contains a line break")

// Arg is one named call argument, already encoded as gnokey text.
type Arg struct {
	Name  string
	Value string
}

// MsgCall is the vm.m_call message, unsigned: caller and send are empty.
type MsgCall struct {
	Type    string   `json:"@type"`
	Caller  string   `json:"caller"`
	Send    string   `json:"send"`
	PkgPath string   `json:"pkg_path"`
	Func    string   `json:"func"`
	Args    []string `json:"args"`
}

// Fee is the tx fee.
type Fee struct {
	GasWanted string `json:"gas_wanted"`
	GasFee    string `json:"gas_fee"`
}

// Tx is an unsigned std.Tx with one MsgCall.
type Tx struct {
	Msg        []MsgCall `json:"msg"`
	Fee        Fee       `json:"fee"`
	Signatures []any     `json:"signatures"`
	Memo       string    `json:"memo"`
}

// UnsignedCall returns the unsigned tx for pkgPath.fn(args...).
func UnsignedCall(pkgPath, fn string, args []Arg) (Tx, error) {
	vals, err := values(args)
	if err != nil {
		return Tx{}, err
	}
	return Tx{
		Msg: []MsgCall{{
			Type: "/vm.m_call", Caller: "", Send: "",
			PkgPath: pkgPath, Func: fn, Args: vals,
		}},
		Fee:        Fee{GasWanted: GasWanted, GasFee: GasFee},
		Signatures: []any{},
		Memo:       "",
	}, nil
}

// ShellQuote wraps s in single quotes for POSIX shells; embedded single
// quotes become '\''. Everything inside single quotes is literal, so `;`,
// `$(`, backticks and spaces are inert.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// GnokeyCommand returns a one-line `gnokey maketx call` for a human to run
// with their own key. Values with line breaks are refused.
func GnokeyCommand(pkgPath, fn string, args []Arg, chainID, remote string) (string, error) {
	if hasNewline(pkgPath) || hasNewline(fn) || hasNewline(chainID) || hasNewline(remote) {
		return "", ErrNewline
	}
	vals, err := values(args)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("gnokey maketx call -pkgpath ")
	b.WriteString(ShellQuote(pkgPath))
	b.WriteString(" -func ")
	b.WriteString(ShellQuote(fn))
	for _, v := range vals {
		b.WriteString(" -args ")
		b.WriteString(ShellQuote(v))
	}
	b.WriteString(" -gas-fee " + GasFee + " -gas-wanted " + GasWanted + " -broadcast -chainid ")
	b.WriteString(ShellQuote(chainID))
	b.WriteString(" -remote ")
	b.WriteString(ShellQuote(remote))
	b.WriteString(" " + KeyPlaceholder)
	return b.String(), nil
}

// GnowebLink returns <gnoweb><path without gno.land>$help&func=F&<name>=<value>...
// Every name and value is query-escaped.
func GnowebLink(gnoweb, pkgPath, fn string, args []Arg) (string, error) {
	if hasNewline(fn) {
		return "", ErrNewline
	}
	if _, err := values(args); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(gnoweb, "/"))
	b.WriteString(strings.TrimPrefix(pkgPath, "gno.land"))
	b.WriteString("$help&func=")
	b.WriteString(url.QueryEscape(fn))
	for _, a := range args {
		b.WriteByte('&')
		b.WriteString(url.QueryEscape(a.Name))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(a.Value))
	}
	return b.String(), nil
}

func values(args []Arg) ([]string, error) {
	vals := make([]string, 0, len(args))
	for _, a := range args {
		if hasNewline(a.Name) || hasNewline(a.Value) {
			return nil, ErrNewline
		}
		vals = append(vals, a.Value)
	}
	return vals, nil
}

func hasNewline(s string) bool {
	return strings.ContainsAny(s, "\n\r\u2028\u2029\x85")
}
