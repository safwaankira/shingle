package signer

import (
	"context"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// T09: mainnet CompleteDraft gas grows with the spec (blog 801 B: 27.4M;
// wugnot 974 B: 30.0M; gov/dao 3203 B: 74.4M), so a 4096-byte spec needs
// about 98M (quadratic fit). The simulation pass keeps ~1.5× that room; the
// broadcast tx still uses simulated gas × 1.3.
func TestSimulationGasRoom(t *testing.T) {
	const worst = 98_000_000
	if simulateGas < worst*3/2 {
		t.Fatalf("simulateGas %d: a 4096-byte spec needs about %d", simulateGas, worst)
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
