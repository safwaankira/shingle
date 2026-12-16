// PKGPATH: gno.land/r/test/dailycap
package dailycap

import (
	"strconv"
	"testing"
	"time"

	shingle "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
)

const op address = "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"

// RequestDraft: max 10 new requests per UTC day.
// Test block time starts at 1234567890 (day 14288); the next UTC day
// starts 1710 s later, i.e. 342 heights at 5 s per height.
func main(cur realm) {
	testing.SetRealm(testing.NewUserRealm(op))
	for i := 0; i < 10; i++ {
		shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap"+strconv.Itoa(i))
	}
	println("10 requests ok, day", time.Now().Unix()/86400)
	println(revive(func() { shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap10") }))

	// A duplicate of an open request is not a new request: still allowed.
	println("dup id", shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap7"))
	println(shingle.Stats()[:70])

	// Note: revive keeps the operator-write bump of a refused call (12 -> 13
	// below); on chain a refused tx reverts and is not counted.

	// last second of the day: still capped
	testing.SkipHeights(341)
	testing.SetRealm(testing.NewUserRealm(op))
	println("day", time.Now().Unix()/86400)
	println(revive(func() { shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap10") }))
	println(shingle.Stats()[:70])

	// first block of the next UTC day: counters read 0, then count again
	testing.SkipHeights(1)
	testing.SetRealm(testing.NewUserRealm(op))
	println("day", time.Now().Unix()/86400)
	println(shingle.Stats()[:70])
	println("new id", shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap10"))
	println(shingle.Stats()[:70])
}

// Output:
// 10 requests ok, day 14288
// shingle: daily request cap reached
// dup id 8
// {"drafts":0,"approved":0,"requestsToday":10,"operatorWritesToday":12,"
// day 14288
// shingle: daily request cap reached
// {"drafts":0,"approved":0,"requestsToday":10,"operatorWritesToday":13,"
// day 14289
// {"drafts":0,"approved":0,"requestsToday":0,"operatorWritesToday":0,"ta
// new id 11
// {"drafts":0,"approved":0,"requestsToday":1,"operatorWritesToday":1,"ta
