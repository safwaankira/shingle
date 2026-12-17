package signer

import (
	"context"
	"testing"
)

// R2 finding 1: a refused cap must stop the call before anything is built,
// signed or sent (no RPC at all).
func TestPreSimCapBlock(t *testing.T) {
	s, f, b := newTest(t)
	b.refuse = true
	if _, err := s.Call(context.Background(), "RequestDraft", "gno.land/r/gnoland/blog"); err == nil {
		t.Fatal("want error")
	}
	if f.calls != 0 {
		t.Fatalf("rpc touched %d times before the cap check", f.calls)
	}
}

// R2 finding 1: the simulation tx is bounded: gas 150M (T09: was 10M), max deposit = the
// remaining daily GNOT budget less the sim fee (R3), never more than 3 GNOT.
func TestSimulationTxBounded(t *testing.T) {
	for _, tc := range []struct{ remaining, want int64 }{{10_000_000, 3_000_000}, {1_200_000, 1_200_000 - 150_000}} {
		s, f, b := newTest(t)
		b.remaining = tc.remaining
		if _, err := s.Call(context.Background(), "ClaimTask", "1"); err != nil {
			t.Fatal(err)
		}
		if len(f.sims) != 1 {
			t.Fatalf("sims = %d", len(f.sims))
		}
		sim := f.sims[0]
		if sim.Fee.GasWanted != 150_000_000 {
			t.Fatalf("sim gas %d", sim.Fee.GasWanted)
		}
		if got := sim.Msg.MaxDeposit.AmountOf("ugnot"); got != tc.want {
			t.Fatalf("remaining %d: sim max deposit %d, want %d", tc.remaining, got, tc.want)
		}
	}
}

// R2 finding 2: a tx rejected at CheckTx was never sent; its reservation
// (tx count, draft, GNOT) is released.
func TestCheckTxFailureReleasesCaps(t *testing.T) {
	s, f, b := newTest(t)
	f.checkFail = true
	if _, err := s.Call(context.Background(), "RequestDraft", "gno.land/r/gnoland/blog"); err == nil {
		t.Fatal("want error")
	}
	if b.txs != 0 || b.drafts != 0 || b.spent != 0 {
		t.Fatalf("budget after CheckTx failure = %+v", b)
	}
}

// R2 finding 10: a DeliverTx failure was included: fee counted, deposit
// refunded, error returned.
func TestDeliverTxFailureKeepsFee(t *testing.T) {
	s, f, b := newTest(t)
	f.deliverFail = true
	if _, err := s.Call(context.Background(), "ClaimTask", "1"); err == nil {
		t.Fatal("want error")
	}
	if b.txs != 1 || b.spent != 2600 {
		t.Fatalf("budget after DeliverTx failure = %+v (want 1 tx, fee 2600 only)", b)
	}
}
