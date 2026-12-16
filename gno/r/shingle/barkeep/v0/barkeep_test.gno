package barkeep

import (
	"strings"
	"testing"

	"gno.land/p/nt/avl/v0"
	"gno.land/p/nt/testutils/v0"
	"gno.land/p/nt/uassert/v0"
)

func TestMenu(t *testing.T) {
	uassert.Equal(t, "ale, mead, cider, stew, bread", Menu())
}

func TestOrderOnMenu(cur realm, t *testing.T) {
	alice := testutils.TestAddress("alice")
	testing.SetRealm(testing.NewUserRealm(alice))
	before := counts["mead"]
	Order(cross(cur), "mead")
	uassert.Equal(t, before+1, counts["mead"])
	out := Orders()
	uassert.True(t, strings.HasPrefix(out, `[{"caller":"`+alice.String()+`","item":"mead","height":`), out)
}

func TestOrderOffMenu(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(testutils.TestAddress("bob")))
	for _, item := range []string{"", "wine", "Ale", "ale ", "ale,mead"} {
		uassert.AbortsWithMessage(t, cur, "barkeep: not on the menu", func() { Order(cross(cur), item) }, item)
	}
}

func TestOrdersCappedAt100(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(testutils.TestAddress("crowd")))
	for i := 0; i < 130; i++ {
		Order(cross(cur), menu[i%len(menu)])
	}
	uassert.Equal(t, 100, orders.Size())
	// oldest kept is the 100th newest
	k, _ := orders.GetByIndex(0)
	uassert.Equal(t, seqKey(lastSeq-99), k)
	// Orders lists only 20, newest first
	out := Orders()
	uassert.Equal(t, 20, strings.Count(out, `"caller":`))
	uassert.Equal(t, 20, strings.Count(out, `"item":`))
}

func TestOrdersJSONEscaping(t *testing.T) {
	saved := orders
	defer func() { orders = saved }()
	orders = newTreeWith(&order{caller: address("g1\"x"), item: "a\"b\\c\n</script>", height: 7})
	uassert.Equal(t, `[{"caller":"g1\"x","item":"a\"b\\c\n</script>","height":7}]`, Orders())
}

func TestOrdersEmpty(t *testing.T) {
	saved := orders
	defer func() { orders = saved }()
	orders = newTreeWith()
	uassert.Equal(t, "[]", Orders())
}

func TestSeqKeySorts(t *testing.T) {
	uassert.True(t, seqKey(9) < seqKey(10))
	uassert.Equal(t, 20, len(seqKey(1)))
	uassert.Equal(t, "00000000000000000123", seqKey(123))
}

func newTreeWith(os ...*order) *avl.Tree {
	tr := avl.NewTree()
	for i, o := range os {
		tr.Set(seqKey(uint64(i+1)), o)
	}
	return tr
}

func TestOwnCardCached(t *testing.T) {
	uassert.Equal(t, card.JSON(), cardJSON)
	uassert.Equal(t, card.Sign("VERIFIED"), cardSign)
	uassert.Equal(t, cardJSON, Render("agent-card"))
	uassert.True(t, strings.HasPrefix(Render(""), cardSign))
}
