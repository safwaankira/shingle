package signer

import (
	"context"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// T09: mainnet CompleteDraft costs ≈ 15M gas + 15k per spec byte (wugnot,
// 974 B: 30.0M; blog, 801 B: 27.4M; gov/dao, ~2.9 KB: over 50M), so a
// 4096-byte spec needs ≈ 77M. The simulation pass has ~2× that room; the
// broadcast tx still uses simulated gas × 1.3.
func TestSimulationGasRoom(t *testing.T) {
	const worst = 15_000_000 + 15_000*4096
	if simulateGas < 2*worst-10_000_000 {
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
