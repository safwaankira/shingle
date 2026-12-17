package main

import "testing"

// T09 pre-step 4: the 7 demo realms warmed on boot.
func TestDemoRealms(t *testing.T) {
	reg := "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	got := demoRealms(reg)
	want := []string{"gno.land/r/gnoland/wugnot", "gno.land/r/gnoland/blog", "gno.land/r/gov/dao", "gno.land/r/sys/users",
		"gno.land/r/gnoland/boards2/v0", "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0", reg}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %s, want %s", i, got[i], want[i])
		}
	}
}
