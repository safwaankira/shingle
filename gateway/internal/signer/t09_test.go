package signer

import (
	"context"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// T09: mainnet CompleteDraft for r/gnoland/wugnot used 10,000,578 gas, past
// the old 10M simulation limit. The simulation pass now has room to spare;
// the broadcast tx still uses simulated gas × 1.3.
func TestSimulationGasRoom(t *testing.T) {
	if simulateGas < 30_000_000 {
		t.Fatalf("simulateGas %d: mainnet drafts need more than 10M", simulateGas)
	}
	s, f, _ := newTest(t)
	var gas []int64
	s.signFn = func(msg vmmsg.MsgCall, g, fee int64, acc, seq uint64) ([]byte, error) {
		gas = append(gas, g)
		return s.sign(msg, g, fee, acc, seq)
	}
	if _, err := s.Call(context.Background(), "ClaimTask", "1"); err != nil {
		t.Fatal(err)
	}
	if got := f.sims[0].Fee.GasWanted; got != simulateGas {
		t.Fatalf("sim gas wanted %d, want %d", got, simulateGas)
	}
	if len(f.broadcasts) != 1 || len(gas) != 2 || gas[1] >= simulateGas {
		t.Fatalf("broadcast gas wanted should come from the simulation: gas %v, broadcasts %d", gas, len(f.broadcasts))
	}
}
