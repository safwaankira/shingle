package caps

import (
	"fmt"
	"testing"
)

// R2 round 2, finding 5: the per-IP draft table is bounded, and IPv6
// addresses in one /64 share a key.
func TestDraftIPBounded(t *testing.T) {
	c := open(t, t.TempDir(), start())
	for i := 0; i <= maxIPs; i++ {
		_ = c.AllowDraftIP(fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255))
	}
	if n := c.draftIPKeys(); n > maxIPs {
		t.Fatalf("%d keys held, cap %d", n, maxIPs)
	}
	c = open(t, t.TempDir(), start())
	for i := 0; i < DraftsPerIPHour; i++ {
		if err := c.AllowDraftIP(fmt.Sprintf("2001:db8:1:2::%x", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.AllowDraftIP("2001:db8:1:2:ffff::1"); err == nil {
		t.Fatal("same /64 got an 11th draft slot")
	}
}

// R2 round 2, finding 5: releasing a slot leaves no empty entry behind.
func TestReleaseDraftIPLeavesNoEntry(t *testing.T) {
	c := open(t, t.TempDir(), start())
	if err := c.AllowDraftIP("1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	c.ReleaseDraftIP("1.2.3.4")
	if n := c.draftIPKeys(); n != 0 {
		t.Fatalf("%d entries left after release", n)
	}
}
