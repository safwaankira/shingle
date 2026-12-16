// PKGPATH: gno.land/r/test/dailycap
package dailycap

import (
	"strconv"
	"testing"
	"time"

	shingle "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
)

const op address = "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"

// Test block time starts at 1234567890 (day 14288); the next UTC day
// starts 1710 s later, i.e. 342 heights at 5 s per height.
func main(cur realm) {
	testing.SetRealm(testing.NewUserRealm(op))
	for i := 0; i < 50; i++ {
		shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap"+strconv.Itoa(i))
	}
	println("50 requests ok, day", time.Now().Unix()/86400)
	println(revive(func() { shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap50") }))

	// A duplicate of an open request is not a new request: still allowed.
	println("dup id", shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap7"))

	testing.SkipHeights(341)
	testing.SetRealm(testing.NewUserRealm(op))
	println("day", time.Now().Unix()/86400)
	println(revive(func() { shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap50") }))

	testing.SkipHeights(1)
	testing.SetRealm(testing.NewUserRealm(op))
	println("day", time.Now().Unix()/86400)
	println("new id", shingle.RequestDraft(cross(cur), "gno.land/r/demo/cap50"))
}

// Output:
// 50 requests ok, day 14288
// shingle: daily request cap reached
// dup id 8
// day 14288
// shingle: daily request cap reached
// day 14289
// new id 51
