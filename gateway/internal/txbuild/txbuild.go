// Package txbuild builds unsigned Gno call transactions, ready gnokey
// commands and gnoweb action links. Pure functions: nothing here signs or
// broadcasts, and there is no key material anywhere in this package.
package txbuild

import (
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Fee policy for every built call (no simulation: the human may raise it).
const (
	DefaultGasWanted int64 = 10_000_000 // gas wanted per call
	FeeMultiplier    int64 = 2          // fee = gas wanted × live gas price × 2, rounded up
	MinFeeUgnot      int64 = 10_000     // floor: 0.01 GNOT
	FallbackFeeUgnot int64 = 20_000     // used when the live gas price can't be read
)

// GasPrice is the chain's minimum gas price: Amount ugnot per Gas units
// (auth/gasprice; mainnet reports 1ugnot per 1000 gas).
type GasPrice struct {
	Gas    int64
	Amount int64
}

// NewFee returns a Fee of gasWanted gas and ugnot.
func NewFee(gasWanted, ugnot int64) Fee {
	return Fee{GasWanted: strconv.FormatInt(gasWanted, 10), GasFee: strconv.FormatInt(ugnot, 10) + "ugnot"}
}

// FallbackFee is the fee used when the live gas price is unknown.
func FallbackFee() Fee { return NewFee(DefaultGasWanted, FallbackFeeUgnot) }

// FeeFromPrice returns DefaultGasWanted gas with a fee of
// ceil(DefaultGasWanted × gp.Amount / gp.Gas × FeeMultiplier) ugnot, at
// least MinFeeUgnot. An unusable price gives FallbackFee.
func FeeFromPrice(gp GasPrice) Fee {
	if gp.Gas <= 0 || gp.Amount <= 0 {
		return FallbackFee()
	}
	num := new(big.Int).Mul(big.NewInt(DefaultGasWanted), big.NewInt(gp.Amount))
	num.Mul(num, big.NewInt(FeeMultiplier))
	den := big.NewInt(gp.Gas)
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	if r.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > 1_000_000_000_000 { // absurd price: refuse to quote it
		return FallbackFee()
	}
	ugnot := q.Int64()
	if ugnot < MinFeeUgnot {
		ugnot = MinFeeUgnot
	}
	return NewFee(DefaultGasWanted, ugnot)
}

var (
	feeRe = regexp.MustCompile(`^[1-9][0-9]{0,18}ugnot$`)
	gasRe = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

// ErrFee is returned for a malformed Fee.
var ErrFee = errors.New(`fee must be gas "<n>" and fee "<n>ugnot"`)

func checkFee(f Fee) error {
	if !gasRe.MatchString(f.GasWanted) || !feeRe.MatchString(f.GasFee) {
		return ErrFee
	}
	return nil
}

// GNOT renders the fee in GNOT for humans: "0.02".
func (f Fee) GNOT() string {
	n, err := strconv.ParseInt(strings.TrimSuffix(f.GasFee, "ugnot"), 10, 64)
	if err != nil {
		return f.GasFee
	}
	s := strconv.FormatInt(n/1_000_000, 10)
	if frac := n % 1_000_000; frac != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%06d", frac), "0")
	}
	return s
}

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

// UnsignedCall returns the unsigned tx for pkgPath.fn(args...) with
// FallbackFee.
func UnsignedCall(pkgPath, fn string, args []Arg) (Tx, error) {
	return UnsignedCallSend(pkgPath, fn, args, "", FallbackFee())
}

// UnsignedCallSend is UnsignedCall with coins in the msg's send field
// ("" or "<n>ugnot") and the given fee.
func UnsignedCallSend(pkgPath, fn string, args []Arg, send string, fee Fee) (Tx, error) {
	if err := check(pkgPath, fn); err != nil {
		return Tx{}, err
	}
	if err := checkSend(send); err != nil {
		return Tx{}, err
	}
	if err := checkFee(fee); err != nil {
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
		Fee:        fee,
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
// with their own key, with FallbackFee. Values with line breaks are refused.
func GnokeyCommand(pkgPath, fn string, args []Arg, chainID, remote string) (string, error) {
	return GnokeyCommandSend(pkgPath, fn, args, "", FallbackFee(), chainID, remote)
}

// GnokeyCommandSend is GnokeyCommand with a -send flag when send is set and
// the given fee.
func GnokeyCommandSend(pkgPath, fn string, args []Arg, send string, fee Fee, chainID, remote string) (string, error) {
	if err := check(pkgPath, fn, chainID, remote); err != nil {
		return "", err
	}
	if err := checkSend(send); err != nil {
		return "", err
	}
	if err := checkFee(fee); err != nil {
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
	b.WriteString(" -gas-fee " + fee.GasFee + " -gas-wanted " + fee.GasWanted + " -broadcast -chainid ")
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
// set. gnoweb (pkg/gnoweb/handler_http.go, WebQuery ".send") shows the
// amount in a warning with an "Add to the command" switch that starts off:
// the human must confirm the coins; there is no parameter that adds them
// silently. Verified on mainnet gno.land 2026-12-17.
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
