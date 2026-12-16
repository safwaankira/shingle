package shingle

import (
	"strconv"
	"strings"
	"testing"

	"gno.land/p/nt/testutils/v0"
	"gno.land/p/nt/uassert/v0"
	"gno.land/p/nt/urequire/v0"
)

var (
	op       address = "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"
	alice            = testutils.TestAddress("alice")
	bob              = testutils.TestAddress("bob")
	goodSpec         = "menu\tread\tMenu\t-\tShow the menu.\norder\twrite\tOrder\titem:string\tOrder one item."
)

func alicePath(name string) string {
	return "gno.land/r/" + alice.String() + "/" + name
}

// draftFor runs request -> claim -> complete for p as the operator.
// SetRealm only affects calls made from the frame that set it.
func draftFor(cur realm, p string) uint64 {
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	ClaimTask(cross(cur), id)
	CompleteDraft(cross(cur), id, "Demo", "A demo realm.", goodSpec)
	return id
}

// ---- roles ----

func TestOperatorDefault(t *testing.T) {
	uassert.Equal(t, op, Operator())
}

func TestDeployerConst(t *testing.T) {
	uassert.Equal(t, op, Deployer())
}

func TestSetOperatorRefusesNonDeployer(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: deployer only", func() { SetOperator(cross(cur), alice) })
}

func TestSetOperatorRefusesInvalidAddress(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(op))
	uassert.AbortsWithMessage(t, cur, "shingle: invalid address", func() { SetOperator(cross(cur), address("g1nope")) })
}

// R1 #1: the operator cannot rotate itself (or lock out the deployer); the
// deployer can always take the role back.
func TestSetOperatorOnlyDeployerRotates(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(op))
	SetOperator(cross(cur), bob)
	uassert.Equal(t, bob, Operator())
	testing.SetRealm(testing.NewUserRealm(bob))
	uassert.AbortsWithMessage(t, cur, "shingle: deployer only", func() { SetOperator(cross(cur), alice) })
	uassert.AbortsWithMessage(t, cur, "shingle: deployer only", func() { SetOperator(cross(cur), bob) })
	uassert.Equal(t, bob, Operator())
	testing.SetRealm(testing.NewUserRealm(op))
	SetOperator(cross(cur), op)
	uassert.Equal(t, op, Operator())
	uassert.Equal(t, op, Deployer())
}

// ---- operator-only entry points ----

func TestNonOperatorRefused(cur realm, t *testing.T) {
	p := alicePath("nonop")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: operator only", func() { RequestDraft(cross(cur), alicePath("x")) })
	uassert.AbortsWithMessage(t, cur, "shingle: operator only", func() { ClaimTask(cross(cur), id) })
	uassert.AbortsWithMessage(t, cur, "shingle: operator only", func() { CompleteDraft(cross(cur), id, "n", "d", goodSpec) })
	uassert.AbortsWithMessage(t, cur, "shingle: operator only", func() { FailTask(cross(cur), id, "r") })
	testing.SetRealm(testing.NewUserRealm(op))
	CancelTask(cross(cur), id)
}

// ---- path validation ----

func TestValidatePath(t *testing.T) {
	var c realm
	ok := []string{"gno.land/r/gnoland/wugnot", "gno.land/r/x", "gno.land/r/a-b_c.d/e9"}
	for _, p := range ok {
		uassert.NotPanics(t, c, func() { validatePath(p) }, p)
	}
	bad := map[string]string{
		"gno.land/p/nt/avl/v0":                   "shingle: realm path must start with gno.land/r/",
		"r/gnoland/wugnot":                       "shingle: realm path must start with gno.land/r/",
		"gno.land/r/" + strings.Repeat("a", 190): "shingle: realm path longer than 200 bytes",
		"gno.land/r/Gnoland/wugnot":              "shingle: realm path has an invalid character",
		"gno.land/r/gnoland/wugnot?x":            "shingle: realm path has an invalid character",
		"gno.land/r/gnoland wugnot":              "shingle: realm path has an invalid character",
		"gno.land/r/gnoland//wugnot":             "shingle: realm path has an empty segment",
		"gno.land/r/gnoland/wugnot/":             "shingle: realm path ends with /",
		"gno.land/r/":                            "shingle: realm path ends with /",
	}
	for p, msg := range bad {
		uassert.PanicsWithMessage(t, c, msg, func() { validatePath(p) }, p)
	}
	uassert.NotPanics(t, c, func() { validatePath("gno.land/r/" + strings.Repeat("a", 189)) })
}

func TestRequestDraftRefusesBadPath(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(op))
	uassert.AbortsWithMessage(t, cur, "shingle: realm path ends with /", func() { RequestDraft(cross(cur), "gno.land/r/x/") })
}

func TestPathOwner(t *testing.T) {
	a, ok := pathOwner(alicePath("demo"))
	uassert.True(t, ok)
	uassert.Equal(t, alice, a)
	a, ok = pathOwner("gno.land/r/" + op.String())
	uassert.True(t, ok)
	uassert.Equal(t, op, a)
	_, ok = pathOwner("gno.land/r/gnoland/wugnot")
	uassert.False(t, ok)
	_, ok = pathOwner("gno.land/r/nym-tavernfan001/x")
	uassert.False(t, ok)
	_, ok = pathOwner("gno.land/r/g1notanaddress/x")
	uassert.False(t, ok)
	// one character changed: bad checksum
	s := alice.String()
	_, ok = pathOwner("gno.land/r/" + s[:len(s)-1] + "q/x")
	uassert.False(t, ok)
}

// ---- request / claim / complete / fail / cancel ----

func TestRequestDraftDuplicateReturnsSameID(cur realm, t *testing.T) {
	p := alicePath("dup")
	testing.SetRealm(testing.NewUserRealm(op))
	id1 := RequestDraft(cross(cur), p)
	id2 := RequestDraft(cross(cur), p)
	uassert.Equal(t, id1, id2)
	ClaimTask(cross(cur), id1)
	id3 := RequestDraft(cross(cur), p)
	uassert.Equal(t, id1, id3, "still open while WORKING")
	FailTask(cross(cur), id1, "model down")
	id4 := RequestDraft(cross(cur), p)
	uassert.NotEqual(t, id1, id4, "terminal task -> new task")
	CancelTask(cross(cur), id4)
}

func TestFullDraftFlow(cur realm, t *testing.T) {
	p := alicePath("flow")
	id := draftFor(cur, p)
	uassert.Equal(t, "draft", CardStatus(p))
	uassert.True(t, strings.Contains(CardJSON(p), `"realmPath":"`+p+`"`))
	uassert.True(t, strings.Contains(TaskJSON(id), `"state":"TASK_STATE_COMPLETED","result":"`+p+`"`))
	e := getEntry(p)
	uassert.Equal(t, id, e.TaskID)
	uassert.True(t, strings.Contains(renderEntry(p), "**DRAFT**"))
}

func TestCompleteDraftRequiresWorking(cur realm, t *testing.T) {
	p := alicePath("notworking")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	uassert.AbortsWithMessage(t, cur, "illegal transition TASK_STATE_SUBMITTED -> TASK_STATE_COMPLETED", func() {
		CompleteDraft(cross(cur), id, "n", "d", goodSpec)
	})
	uassert.Equal(t, "", CardStatus(p))
	CancelTask(cross(cur), id)
	uassert.AbortsWithMessage(t, cur, "illegal transition TASK_STATE_CANCELED -> TASK_STATE_WORKING", func() { ClaimTask(cross(cur), id) })
}

func TestIllegalTransitions(cur realm, t *testing.T) {
	p := alicePath("illegal")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	uassert.AbortsWithMessage(t, cur, "illegal transition TASK_STATE_SUBMITTED -> TASK_STATE_FAILED", func() { FailTask(cross(cur), id, "x") })
	ClaimTask(cross(cur), id)
	uassert.AbortsWithMessage(t, cur, "illegal transition TASK_STATE_WORKING -> TASK_STATE_WORKING", func() { ClaimTask(cross(cur), id) })
	FailTask(cross(cur), id, "bad source")
	uassert.True(t, strings.Contains(TaskJSON(id), `"reason":"bad source"`))
	uassert.AbortsWithMessage(t, cur, "illegal transition TASK_STATE_FAILED -> TASK_STATE_CANCELED", func() { CancelTask(cross(cur), id) })
	uassert.AbortsWithMessage(t, cur, "shingle: task 999999 not found", func() { ClaimTask(cross(cur), 999999) })
	uassert.AbortsWithMessage(t, cur, "shingle: task 999999 not found", func() { CompleteDraft(cross(cur), 999999, "n", "d", goodSpec) })
}

func TestFailTaskReasonCap(cur realm, t *testing.T) {
	p := alicePath("reason")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	ClaimTask(cross(cur), id)
	uassert.AbortsWithMessage(t, cur, "shingle: reason longer than 200 bytes", func() { FailTask(cross(cur), id, strings.Repeat("r", 201)) })
	FailTask(cross(cur), id, strings.Repeat("r", 200))
}

func TestCancelTaskOwnerOnly(cur realm, t *testing.T) {
	p := alicePath("cancel")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: only the task owner can cancel", func() { CancelTask(cross(cur), id) })
	testing.SetRealm(testing.NewUserRealm(op))
	CancelTask(cross(cur), id)
	uassert.True(t, strings.Contains(TaskJSON(id), `"state":"TASK_STATE_CANCELED"`))
}

// ---- approve / replace ----

func TestApprove(cur realm, t *testing.T) {
	p := alicePath("approve")
	draftFor(cur, p)
	testing.SetRealm(testing.NewUserRealm(bob))
	uassert.AbortsWithMessage(t, cur, "shingle: only the address in the realm path can do this", func() { Approve(cross(cur), p) })
	testing.SetRealm(testing.NewUserRealm(op))
	uassert.AbortsWithMessage(t, cur, "shingle: only the address in the realm path can do this", func() { Approve(cross(cur), p) })
	testing.SetRealm(testing.NewUserRealm(alice))
	Approve(cross(cur), p)
	uassert.Equal(t, "approved", CardStatus(p))
	e := getEntry(p)
	uassert.Equal(t, alice, e.ApprovedBy)
	uassert.True(t, strings.Contains(renderEntry(p), "**APPROVED**"))
	uassert.AbortsWithMessage(t, cur, "shingle: no draft to approve", func() { Approve(cross(cur), p) })
}

func TestApproveWithoutDraft(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: no draft to approve", func() { Approve(cross(cur), alicePath("nothing")) })
}

func TestApproveNamespacedRefused(cur realm, t *testing.T) {
	p := "gno.land/r/gnoland/wugnot"
	draftFor(cur, p)
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: namespaced realms cannot be approved by draft", func() { Approve(cross(cur), p) })
	uassert.AbortsWithMessage(t, cur, "shingle: namespaced realms cannot be approved by draft", func() {
		Replace(cross(cur), p, "n", "d", goodSpec)
	})
	uassert.Equal(t, "draft", CardStatus(p))
}

func TestApproveRefusesBadPath(cur realm, t *testing.T) {
	testing.SetRealm(testing.NewUserRealm(alice))
	uassert.AbortsWithMessage(t, cur, "shingle: realm path must start with gno.land/r/", func() { Approve(cross(cur), "gno.land/p/x") })
}

func TestCompleteDraftRefusesApproved(cur realm, t *testing.T) {
	p := alicePath("locked")
	testing.SetRealm(testing.NewUserRealm(alice))
	Replace(cross(cur), p, "Mine", "My own card.", goodSpec)
	testing.SetRealm(testing.NewUserRealm(op))
	uassert.AbortsWithMessage(t, cur, "shingle: already approved", func() { RequestDraft(cross(cur), p) })

	// A task opened before the approval cannot overwrite it either.
	p2 := alicePath("race")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p2)
	ClaimTask(cross(cur), id)
	testing.SetRealm(testing.NewUserRealm(alice))
	Replace(cross(cur), p2, "Mine", "My own card.", goodSpec)
	testing.SetRealm(testing.NewUserRealm(op))
	uassert.AbortsWithMessage(t, cur, "shingle: already approved", func() {
		CompleteDraft(cross(cur), id, "n", "d", goodSpec)
	})
	uassert.Equal(t, "Mine", getEntry(p2).Name)
	FailTask(cross(cur), id, "already approved")
}

func TestReplace(cur realm, t *testing.T) {
	p := alicePath("replace")
	draftFor(cur, p)
	testing.SetRealm(testing.NewUserRealm(bob))
	uassert.AbortsWithMessage(t, cur, "shingle: only the address in the realm path can do this", func() {
		Replace(cross(cur), p, "n", "d", goodSpec)
	})
	testing.SetRealm(testing.NewUserRealm(alice))
	Replace(cross(cur), p, "Alice's", "Written by the author.", "menu\tread\tMenu\t-\tShow it.")
	e := getEntry(p)
	uassert.Equal(t, "approved", e.Status)
	uassert.Equal(t, alice, e.ApprovedBy)
	uassert.Equal(t, uint64(0), e.TaskID)
	uassert.True(t, strings.Contains(CardJSON(p), `"name":"Alice's"`))
	// replace again
	Replace(cross(cur), p, "Alice v2", "Second.", "menu\tread\tMenu\t-\tShow it.")
	uassert.Equal(t, "Alice v2", getEntry(p).Name)
}

// ---- spec parsing ----

func TestBuildCardSpec(t *testing.T) {
	c := buildCard("gno.land/r/x/y", "N", "D", goodSpec+"\n")
	sk := c.Skills()
	urequire.Equal(t, 2, len(sk))
	uassert.Equal(t, "menu", sk[0].ID)
	uassert.Equal(t, "Menu", sk[0].Function)
	uassert.Equal(t, 0, len(sk[0].Params))
	uassert.Equal(t, "write", string(sk[1].Kind))
	uassert.Equal(t, "item", sk[1].Params[0].Name)
	uassert.Equal(t, "string", sk[1].Params[0].Type)
	uassert.Equal(t, "https://shingle-tavern.fly.dev", c.InterfaceURL)
}

func TestBuildCardSpecErrors(t *testing.T) {
	var c realm
	many := strings.Repeat("a\tread\tA\t-\td\n", 33)
	uassert.PanicsWithMessage(t, c, "shingle: spec has more than 32 lines", func() { buildCard("gno.land/r/x/y", "N", "D", many) })
	big := strings.Repeat("x", 4097)
	uassert.PanicsWithMessage(t, c, "shingle: spec longer than 4096 bytes", func() { buildCard("gno.land/r/x/y", "N", "D", big) })
	uassert.PanicsWithMessage(t, c, "shingle: spec line 1 must have 5 tab-separated fields", func() { buildCard("gno.land/r/x/y", "N", "D", "a\tread\tA\t-") })
	uassert.PanicsWithMessage(t, c, "shingle: spec line 2 must have 5 tab-separated fields", func() {
		buildCard("gno.land/r/x/y", "N", "D", "a\tread\tA\t-\td\nb\tread\tB\t-\td\textra")
	})
	uassert.PanicsWithMessage(t, c, "shingle: spec line 1 must have 5 tab-separated fields", func() { buildCard("gno.land/r/x/y", "N", "D", "") })
	uassert.PanicsWithMessage(t, c, `shingle: spec line 1 has a bad param "item"`, func() { buildCard("gno.land/r/x/y", "N", "D", "a\twrite\tA\titem\td") })
	uassert.PanicsWithMessage(t, c, `shingle: spec line 1 has a bad param ":string"`, func() { buildCard("gno.land/r/x/y", "N", "D", "a\twrite\tA\t:string\td") })
	// package validation surfaces
	uassert.PanicsWithMessage(t, c, "shingle: skill kind must be read or write", func() { buildCard("gno.land/r/x/y", "N", "D", "a\tadmin\tA\t-\td") })
	uassert.PanicsWithMessage(t, c, "shingle: skill id is required", func() { buildCard("gno.land/r/x/y", "N", "D", "\tread\tA\t-\td") })
	uassert.PanicsWithMessage(t, c, "shingle: skill name required", func() { buildCard("gno.land/r/x/y", "N", "D", "a\tread\t\t-\td") })
	uassert.PanicsWithMessage(t, c, `shingle: duplicate skill id "a"`, func() { buildCard("gno.land/r/x/y", "N", "D", "a\tread\tA\t-\td\na\tread\tB\t-\td") })
	uassert.PanicsWithMessage(t, c, "shingle: skill description longer than 300 bytes", func() {
		buildCard("gno.land/r/x/y", "N", "D", "a\tread\tA\t-\t"+strings.Repeat("d", 301))
	})
	uassert.PanicsWithMessage(t, c, "shingle: card name is required", func() { buildCard("gno.land/r/x/y", "", "D", goodSpec) })
	// exactly 32 lines is fine
	var lines []string
	for i := 0; i < 32; i++ {
		lines = append(lines, "s"+strconv.Itoa(i)+"\tread\tF\t-\td")
	}
	uassert.NotPanics(t, c, func() { buildCard("gno.land/r/x/y", "N", "D", strings.Join(lines, "\n")) })
}

func TestCompleteDraftBadSpecLeavesTaskWorking(cur realm, t *testing.T) {
	p := alicePath("badspec")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	ClaimTask(cross(cur), id)
	uassert.AbortsWithMessage(t, cur, "shingle: spec line 1 must have 5 tab-separated fields", func() {
		CompleteDraft(cross(cur), id, "n", "d", "nope")
	})
	uassert.True(t, strings.Contains(TaskJSON(id), `"state":"TASK_STATE_WORKING"`))
	FailTask(cross(cur), id, "bad spec")
}

// ---- read-only ----

func TestReadOnlyEmpty(t *testing.T) {
	uassert.Equal(t, "", CardJSON("gno.land/r/none/here"))
	uassert.Equal(t, "", CardStatus("gno.land/r/none/here"))
	uassert.Equal(t, "", TaskJSON(424242))
}

func TestListTasksJSON(cur realm, t *testing.T) {
	uassert.Equal(t, "[]", ListTasksJSON(0, 0))
	p := alicePath("list")
	testing.SetRealm(testing.NewUserRealm(op))
	id := RequestDraft(cross(cur), p)
	out := ListTasksJSON(0, 1)
	uassert.True(t, strings.HasPrefix(out, `[{"id":`+strconv.FormatUint(id, 10)+`,`), out)
	uassert.True(t, strings.HasSuffix(out, "}]"))
	CancelTask(cross(cur), id)
}

func TestStatsShape(t *testing.T) {
	s := Stats()
	uassert.True(t, strings.HasPrefix(s, `{"drafts":`), s)
	uassert.True(t, strings.Contains(s, `"TASK_STATE_REJECTED":0}}`), s)
}

// ---- storage (R1 #4) ----

// Entries keep only their source; JSON and sign are rebuilt on read and
// match what the package builds from the same source.
func TestEntryBuiltOnRead(cur realm, t *testing.T) {
	p := alicePath("onread")
	draftFor(cur, p)
	e := getEntry(p)
	uassert.Equal(t, goodSpec, e.SkillsSpec)
	want := buildCard(p, "Demo", "A demo realm.", goodSpec)
	uassert.Equal(t, want.JSON(), CardJSON(p))
	uassert.True(t, strings.HasPrefix(renderEntry(p), want.Sign("DRAFT")))
}

func TestOwnCardCached(t *testing.T) {
	uassert.Equal(t, card.JSON(), cardJSON)
	uassert.Equal(t, card.Sign("VERIFIED"), cardSign)
	uassert.Equal(t, cardJSON, Render("agent-card"))
}

func TestSpecCapExact(t *testing.T) {
	var c realm
	line := "a\tread\tA\t-\t"
	spec := line + strings.Repeat("d", 300)
	for len(spec) < 4096 {
		spec += "\n"
	}
	uassert.NotPanics(t, c, func() { buildCard("gno.land/r/x/y", "N", "D", spec) })
	uassert.PanicsWithMessage(t, c, "shingle: spec longer than 4096 bytes", func() { buildCard("gno.land/r/x/y", "N", "D", spec+"\n") })
}
