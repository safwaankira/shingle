package caps

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func open(t *testing.T, dir string, c *clock) *Caps {
	t.Helper()
	cp, err := Open(dir, c.now)
	if err != nil {
		t.Fatal(err)
	}
	return cp
}

func start() *clock { return &clock{time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)} }

func TestDraftsPerDayBoundary(t *testing.T) {
	c := open(t, t.TempDir(), start())
	for i := 0; i < DraftsPerDay; i++ {
		if err := c.SpendOperatorTx(true, 1); err != nil {
			t.Fatalf("draft %d: %v", i+1, err)
		}
	}
	if err := c.SpendOperatorTx(true, 1); !errors.Is(err, ErrCap) {
		t.Fatalf("6th draft: %v", err)
	}
	if err := c.SpendOperatorTx(false, 1); err != nil {
		t.Fatalf("non-draft tx after draft cap: %v", err)
	}
}

func TestOperatorTxBoundary(t *testing.T) {
	c := open(t, t.TempDir(), start())
	for i := 0; i < OperatorTxPerDay; i++ {
		if err := c.SpendOperatorTx(false, 0); err != nil {
			t.Fatalf("tx %d: %v", i+1, err)
		}
	}
	if err := c.SpendOperatorTx(false, 0); !errors.Is(err, ErrCap) {
		t.Fatalf("61st tx: %v", err)
	}
}

// The coordinator's numbers: 60 operator txs, 10 GNOT, 5 draft requests per
// UTC day; six drafts at ~1.44 GNOT each (3 txs each) fit in the GNOT and tx caps.
func TestCapValues(t *testing.T) {
	if OperatorTxPerDay != 60 || UgnotPerDay != 10_000_000 || DraftsPerDay != 5 || ModelNanoUSD != 1_000_000_000 {
		t.Fatalf("caps %d tx, %d ugnot, %d drafts, %d nano-USD", OperatorTxPerDay, UgnotPerDay, DraftsPerDay, ModelNanoUSD)
	}
	c := open(t, t.TempDir(), start())
	for i := 0; i < 6*3; i++ {
		if err := c.SpendOperatorTx(false, 1_440_000/3); err != nil {
			t.Fatalf("tx %d of six drafts: %v", i+1, err)
		}
	}
	if st := c.Snapshot(); st.Ugnot != 6*1_440_000 || st.OperatorTxs != 18 {
		t.Fatalf("state %+v", st)
	}
}

func TestUgnotBoundaryAndRefund(t *testing.T) {
	c := open(t, t.TempDir(), start())
	if err := c.SpendOperatorTx(false, UgnotPerDay-10); err != nil {
		t.Fatal(err)
	}
	if err := c.SpendOperatorTx(false, 11); !errors.Is(err, ErrCap) {
		t.Fatalf("over by 1: %v", err)
	}
	if err := c.SpendOperatorTx(false, 10); err != nil {
		t.Fatalf("exactly at cap: %v", err)
	}
	c.RefundUgnot(500)
	if got := c.Snapshot().Ugnot; got != UgnotPerDay-500 {
		t.Fatalf("after refund %d", got)
	}
	if err := c.SpendOperatorTx(false, -1); err == nil {
		t.Fatal("negative spend accepted")
	}
}

func TestDailyReset(t *testing.T) {
	clk := start()
	c := open(t, t.TempDir(), clk)
	for i := 0; i < DraftsPerDay; i++ {
		_ = c.SpendOperatorTx(true, UgnotPerDay/DraftsPerDay)
	}
	if err := c.SpendOperatorTx(true, 0); err == nil {
		t.Fatal("want cap")
	}
	clk.t = time.Date(2026, 12, 18, 0, 0, 1, 0, time.UTC)
	if err := c.SpendOperatorTx(true, 1); err != nil {
		t.Fatalf("new UTC day: %v", err)
	}
}

func TestModelCapBoundary(t *testing.T) {
	c := open(t, t.TempDir(), start())
	if err := c.AddModel(ModelNanoUSD - 100); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckModel(100); err != nil {
		t.Fatalf("exactly at cap: %v", err)
	}
	if err := c.CheckModel(101); !errors.Is(err, ErrCap) {
		t.Fatalf("over cap: %v", err)
	}
}

func TestModelCapIsLifetimeNotDaily(t *testing.T) {
	clk := start()
	c := open(t, t.TempDir(), clk)
	_ = c.AddModel(ModelNanoUSD)
	clk.t = clk.t.Add(72 * time.Hour)
	if err := c.CheckModel(1); !errors.Is(err, ErrCap) {
		t.Fatalf("model cap reset by a new day: %v", err)
	}
}

func TestPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	clk := start()
	c := open(t, dir, clk)
	for i := 0; i < DraftsPerDay; i++ {
		_ = c.SpendOperatorTx(true, 1000)
	}
	_ = c.AddModel(ModelNanoUSD)

	c2 := open(t, dir, clk) // "restart"
	if err := c2.SpendOperatorTx(true, 1); !errors.Is(err, ErrCap) {
		t.Fatalf("draft cap lost on restart: %v", err)
	}
	if err := c2.CheckModel(1); !errors.Is(err, ErrCap) {
		t.Fatalf("model cap lost on restart: %v", err)
	}
	st := c2.Snapshot()
	if st.Drafts != DraftsPerDay || st.OperatorTxs != DraftsPerDay || st.Ugnot != 5000 {
		t.Fatalf("state %+v", st)
	}
}

func TestCorruptStateRefusesToOpen(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "caps.json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, nil); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestDraftsPerIPHour(t *testing.T) {
	clk := start()
	c := open(t, t.TempDir(), clk)
	for i := 0; i < DraftsPerIPHour; i++ {
		if err := c.AllowDraftIP("1.2.3.4"); err != nil {
			t.Fatalf("req %d: %v", i+1, err)
		}
	}
	if err := c.AllowDraftIP("1.2.3.4"); !errors.Is(err, ErrCap) {
		t.Fatalf("11th: %v", err)
	}
	if err := c.AllowDraftIP("5.6.7.8"); err != nil {
		t.Fatalf("other ip: %v", err)
	}
	clk.t = clk.t.Add(time.Hour + time.Second)
	if err := c.AllowDraftIP("1.2.3.4"); err != nil {
		t.Fatalf("after an hour: %v", err)
	}
}
