// Package vmmsg mirrors gno.land's vm.MsgCall (v1.9.0) so the signer can
// build and amino-encode a call without importing the Gno VM. The amino type
// URL is "/vm.m_call", the same as the chain's, and the field order and tags
// match gno.land/pkg/sdk/vm/msgs.go at v1.9.0 exactly.
package vmmsg

import (
	"errors"

	"github.com/gnolang/gno/tm2/pkg/amino"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/std"
)

// Package registers MsgCall under the p3 package name "vm".
var Package = amino.RegisterPackage(amino.NewPackage(
	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg",
	"vm",
	amino.GetCallersDirname(),
).WithDependencies(
	std.Package,
).WithTypes(
	MsgCall{}, "m_call",
))

// MsgCall calls an exported function of a realm.
type MsgCall struct {
	Caller     crypto.Address `json:"caller" yaml:"caller"`
	Send       std.Coins      `json:"send" yaml:"send"`
	MaxDeposit std.Coins      `json:"max_deposit" yaml:"max_deposit"`
	PkgPath    string         `json:"pkg_path" yaml:"pkg_path"`
	Func       string         `json:"func" yaml:"func"`
	Args       []string       `json:"args,omitempty" yaml:"args"`
}

var _ std.Msg = MsgCall{}

func (msg MsgCall) Route() string { return "vm" }
func (msg MsgCall) Type() string  { return "exec" }

func (msg MsgCall) ValidateBasic() error {
	if msg.Caller.IsZero() {
		return errors.New("missing caller")
	}
	if msg.PkgPath == "" || msg.Func == "" {
		return errors.New("missing pkg path or func")
	}
	return nil
}

func (msg MsgCall) GetSignBytes() []byte {
	return std.MustSortJSON(amino.MustMarshalJSON(msg))
}

func (msg MsgCall) GetSigners() []crypto.Address { return []crypto.Address{msg.Caller} }
