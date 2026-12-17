// Package tmevent mirrors the chain events of gnovm/stdlibs/chain (v1.9.0)
// so a simulated or delivered tx response can be decoded without importing
// the Gno VM. Type URLs are "/tm.<Name>", field order matches the chain's.
package tmevent

import (
	"github.com/gnolang/gno/tm2/pkg/amino"
	abci "github.com/gnolang/gno/tm2/pkg/bft/abci/types"
	"github.com/gnolang/gno/tm2/pkg/std"
)

// Package registers the event types under the p3 package name "tm".
var Package = amino.RegisterPackage(amino.NewPackage(
	"github.com/safwaankira/shingle/gateway/internal/signer/tmevent",
	"tm",
	amino.GetCallersDirname(),
).WithDependencies(
	abci.Package,
).WithTypes(
	EventAttribute{},
	Event{},
	StorageDepositEvent{},
	StorageUnlockEvent{},
))

type EventAttribute struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Event is a realm-emitted event.
type Event struct {
	Type       string           `json:"type"`
	Attributes []EventAttribute `json:"attrs"`
	PkgPath    string           `json:"pkg_path"`
}

func (e Event) AssertABCIEvent() {}

// StorageDepositEvent is emitted when a call locks storage deposit.
type StorageDepositEvent struct {
	BytesDelta int64    `json:"bytes_delta"`
	FeeDelta   std.Coin `json:"fee_delta"`
	PkgPath    string   `json:"pkg_path"`
}

func (e StorageDepositEvent) AssertABCIEvent() {}

// StorageUnlockEvent is emitted when storage deposit is released.
type StorageUnlockEvent struct {
	BytesDelta     int64    `json:"bytes_delta"`
	FeeRefund      std.Coin `json:"fee_refund"`
	PkgPath        string   `json:"pkg_path"`
	RefundWithheld bool     `json:"refund_withheld"`
}

func (e StorageUnlockEvent) AssertABCIEvent() {}

// Deposit sums the ugnot locked by StorageDepositEvents in events.
func Deposit(events []abci.Event) int64 {
	var n int64
	for _, e := range events {
		if d, ok := e.(StorageDepositEvent); ok && d.FeeDelta.Denom == "ugnot" {
			n += d.FeeDelta.Amount
		}
	}
	return n
}
