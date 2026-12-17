package signer

import (
	"context"
	"errors"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// R2 round 2, finding 7: the simulation tx's fee plus its max deposit stay
// within the remaining daily budget.
func TestSimFeeInsideBudget(t *testing.T) {
	s, f, b := newTest(t)
	b.remaining = 1_200_000
	if _, err := s.Call(context.Background(), "ClaimTask", "1"); err != nil {
		t.Fatal(err)
	}
	sim := f.sims[0]
	total := sim.Msg.MaxDeposit.AmountOf("ugnot") + sim.Fee.GasFee.Amount
	if total > 1_200_000 {
		t.Fatalf("sim deposit %d + sim fee %d = %d > remaining 1200000", sim.Msg.MaxDeposit.AmountOf("ugnot"), sim.Fee.GasFee.Amount, total)
	}
}

// R2 round 2, finding 7: a budget smaller than the sim fee is refused before
// anything is sent.
func TestBudgetBelowSimFeeRefused(t *testing.T) {
	s, f, b := newTest(t)
	b.remaining = 1
	if _, err := s.Call(context.Background(), "ClaimTask", "1"); err == nil {
		t.Fatal("want refusal")
	}
	if len(f.sims) != 0 || len(f.broadcasts) != 0 {
		t.Fatalf("sims %d, broadcasts %d", len(f.sims), len(f.broadcasts))
	}
}

// R2 round 2, finding 7: a pass-2 signing error releases the reservation.
func TestPass2SignErrorReleasesCaps(t *testing.T) {
	s, _, b := newTest(t)
	n := 0
	s.signFn = func(msg vmmsg.MsgCall, gas, fee int64, acc, seq uint64) ([]byte, error) {
		n++
		if n == 2 {
			return nil, errors.New("signer: signing failed")
		}
		return s.sign(msg, gas, fee, acc, seq)
	}
	if _, err := s.Call(context.Background(), "RequestDraft", "gno.land/r/gnoland/blog"); err == nil {
		t.Fatal("want error")
	}
	if b.txs != 0 || b.drafts != 0 || b.spent != 0 {
		t.Fatalf("budget after a pass-2 sign error = %+v", b)
	}
}
