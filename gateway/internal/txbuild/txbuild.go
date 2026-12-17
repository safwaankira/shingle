// Package txbuild builds unsigned Gno call transactions, ready gnokey
// commands and gnoweb action links. Pure functions: nothing here signs or
// broadcasts, and there is no key material anywhere in this package.
package txbuild

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// Fixed fee for every built call (SPEC: the human may raise it).
const (
	GasFee    = "1000000ugnot"
	GasWanted = "5000000"
)

// KeyPlaceholder stands in for the signer's gnokey key name. It is plain
// text, so a pasted command never hits shell redirection.
const KeyPlaceholder = "KEYNAME"

// ErrControl is returned when any input (arg name or value, pkg path, func,
// chain id, remote, gnoweb base) holds a C0/C1 control character (NUL, ESC,
// backspace, tab, ...) or a bidi/format rune: they can hide or rewrite what
// a human sees in a terminal or a link.
var ErrControl = errors.New("argument contains a control or bidi character")

// ErrNewline is returned when any value holds a line break: gnokey -args
// and gnoweb form fields are single-line. It wraps ErrControl.
var ErrNewline = fmt.Errorf("%w (line break)", ErrControl)

// Arg is one named call argument, already encoded as gnokey text.
type Arg struct {
	Name  string
	Value string
}

// MsgCall is the vm.m_call message, unsigned: caller is empty; send holds
// the coins the human would attach ("" unless the caller asked for some).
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

// ErrSend is returned when a send amount is not "<n>ugnot".
var ErrSend = errors.New(`send must be "<n>ugnot" with n a positive integer`)

var sendRe = regexp.MustCompile(`^[1-9][0-9]{0,18}ugnot$`)

// checkSend accepts "" (no coins) or "<n>ugnot".
func checkSend(send string) error {
	if send == "" || sendRe.MatchString(send) {
		return nil
	}
	return ErrSend
}

// UnsignedCall returns the unsigned tx for pkgPath.fn(args...).
func UnsignedCall(pkgPath, fn string, args []Arg) (Tx, error) {
	return UnsignedCallSend(pkgPath, fn, args, "")
}

// UnsignedCallSend is UnsignedCall with coins in the msg's send field
// ("" or "<n>ugnot").
func UnsignedCallSend(pkgPath, fn string, args []Arg, send string) (Tx, error) {
	if err := check(pkgPath, fn); err != nil {
		return Tx{}, err
	}
	if err := checkSend(send); err != nil {
		return Tx{}, err
	}
	vals, err := values(args)
	if err != nil {
		return Tx{}, err
	}
	return Tx{
		Msg: []MsgCall{{
			Type: "/vm.m_call", Caller: "", Send: send,
			PkgPath: pkgPath, Func: fn, Args: vals,
		}},
		Fee:        Fee{GasWanted: GasWanted, GasFee: GasFee},
		Signatures: []any{},
		Memo:       "",
	}, nil
}

// ShellQuote wraps s in single quotes for POSIX shells; embedded single
// quotes become '\”. Everything inside single quotes is literal, so `;`,
// `$(`, backticks and spaces are inert.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// GnokeyCommand returns a one-line `gnokey maketx call` for a human to run
// with their own key. Values with line breaks are refused.
func GnokeyCommand(pkgPath, fn string, args []Arg, chainID, remote string) (string, error) {
	return GnokeyCommandSend(pkgPath, fn, args, "", chainID, remote)
}

// GnokeyCommandSend is GnokeyCommand with a -send flag when send is set.
func GnokeyCommandSend(pkgPath, fn string, args []Arg, send, chainID, remote string) (string, error) {
	if err := check(pkgPath, fn, chainID, remote); err != nil {
		return "", err
	}
	if err := checkSend(send); err != nil {
		return "", err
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
	if send != "" {
		b.WriteString(" -send " + ShellQuote(send))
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
	return GnowebLinkSend(gnoweb, pkgPath, fn, args, "")
}

// GnowebLinkSend is GnowebLink with gnoweb's ".send" field set when send is
// set (gnoweb prints it into the command it offers).
func GnowebLinkSend(gnoweb, pkgPath, fn string, args []Arg, send string) (string, error) {
	if err := check(gnoweb, pkgPath, fn); err != nil {
		return "", err
	}
	if err := checkSend(send); err != nil {
		return "", err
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
	if send != "" {
		b.WriteString("&.send=" + url.QueryEscape(send))
	}
	return b.String(), nil
}

func values(args []Arg) ([]string, error) {
	vals := make([]string, 0, len(args))
	for _, a := range args {
		if err := check(a.Name, a.Value); err != nil {
			return nil, err
		}
		vals = append(vals, a.Value)
	}
	return vals, nil
}

// check refuses line breaks (ErrNewline), then any other control or bidi
// rune (ErrControl).
func check(ss ...string) error {
	for _, s := range ss {
		if hasNewline(s) {
			return ErrNewline
		}
		if strings.IndexFunc(s, badRune) >= 0 {
			return ErrControl
		}
	}
	return nil
}

func badRune(r rune) bool {
	return unicode.IsControl(r) || r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) || r == 0x061C || r == 0xFEFF
}

func hasNewline(s string) bool {
	return strings.ContainsAny(s, "\n\r\u2028\u2029\x85")
}
