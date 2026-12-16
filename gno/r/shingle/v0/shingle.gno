// Package shingle is the Shingle registry and demo service. It stores
// community-drafted agent cards for any realm, lets the address in a realm's
// path approve or replace them, and tracks "draft a card" requests as A2A
// tasks.
//
// One operator address acts as both the service key (RequestDraft) and the
// worker key (ClaimTask, CompleteDraft, FailTask). Only the operator can hand
// the role to another address.
package shingle

import (
	"chain/runtime"
	"strconv"
	"strings"
	"time"

	"gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	"gno.land/p/nt/avl/v0"
)

const (
	selfPath     = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	interfaceURL = "https://shingle-tavern.fly.dev"
	cardVersion  = "0.1.0"
	draftSkill   = "draft_card"

	realmPrefix   = "gno.land/r/"
	maxPathLen    = 200
	maxSpecLines  = 32
	maxSpecBytes  = 12 * 1024
	maxReasonLen  = 200
	dailyCap      = 50
	maxOpenTasks  = 100
	recentEntries = 10
	boardTasks    = 50

	statusDraft    = "draft"
	statusApproved = "approved"
)

// Entry is a stored card for one realm path.
type Entry struct {
	Name, Description, SkillsSpec, JSON, Sign string
	Status                                    string // "draft" | "approved"
	TaskID                                    uint64
	ApprovedBy                                address
	UpdatedHeight                             int64
}

var (
	operator address = "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"

	tasks  = shingle.NewTaskBook(maxOpenTasks)
	drafts = avl.NewTree() // realm path -> *Entry
	recent = avl.NewTree() // padded height + "|" + path -> path
	openBy = avl.NewTree() // realm path -> task id of the latest request

	dayIndex int64
	dayCount int

	nDraft, nApproved int

	card *shingle.Card
)

func init() {
	card = shingle.NewCard(
		"Shingle",
		"Drafts, stores and approves A2A agent cards for Gno realms. Ask Shingle to draft a card for any realm; the address in the realm's path can approve it.",
		cardVersion, selfPath, runtime.ChainID(), interfaceURL,
	)
	card.AddSkill(shingle.Skill{
		ID: "draft_card", Name: "Draft a card",
		Description: "Ask Shingle to draft an agent card for a realm. Runs as an A2A task.",
		Examples:    []string{"Draft a card for gno.land/r/gnoland/wugnot"},
		Kind:        shingle.Write, Function: "RequestDraft",
		Params: []shingle.Param{{Name: "realmPath", Type: "string"}},
	})
	card.AddSkill(shingle.Skill{
		ID: "get_card", Name: "Get a card",
		Description: "Read the stored agent card JSON (draft or approved) for a realm path. Empty if none.",
		Kind:        shingle.Read, Function: "CardJSON",
		Params: []shingle.Param{{Name: "realmPath", Type: "string"}},
	})
	card.AddSkill(shingle.Skill{
		ID: "task_status", Name: "Task status",
		Description: "Read one draft task as JSON: state, input realm, result and reason.",
		Kind:        shingle.Read, Function: "TaskJSON",
		Params: []shingle.Param{{Name: "id", Type: "uint64"}},
	})
	card.AddSkill(shingle.Skill{
		ID: "approve_draft", Name: "Approve a draft",
		Description: "Approve the community draft for your realm. Only the g1 address in the realm path can sign this.",
		Kind:        shingle.Write, Function: "Approve",
		Params: []shingle.Param{{Name: "realmPath", Type: "string"}},
	})
	card.AddSkill(shingle.Skill{
		ID: "replace_card", Name: "Replace a card",
		Description: "Publish your own card for your realm (stored as approved). Only the g1 address in the realm path can sign this.",
		Kind:        shingle.Write, Function: "Replace",
		Params: []shingle.Param{
			{Name: "realmPath", Type: "string"},
			{Name: "name", Type: "string"},
			{Name: "description", Type: "string"},
			{Name: "spec", Type: "string"},
		},
	})
}

// ---- roles ----

// Operator returns the service/worker address.
func Operator() address {
	return operator
}

// SetOperator hands the operator role to addr. Only the current operator.
func SetOperator(cur realm, addr address) {
	assertOperator(cur)
	if !addr.IsValid() {
		panic("shingle: invalid address")
	}
	operator = addr
}

func assertOperator(cur realm) {
	if cur.Previous().Address() != operator {
		panic("shingle: operator only")
	}
}

// ---- entry points ----

// RequestDraft records an A2A "draft_card" task for realmPath and returns
// its id. If an open task for the same path exists, its id is returned.
func RequestDraft(cur realm, realmPath string) uint64 {
	assertOperator(cur)
	validatePath(realmPath)
	if e := getEntry(realmPath); e != nil && e.Status == statusApproved {
		panic("shingle: already approved")
	}
	if v := openBy.Get(realmPath); v != nil {
		id := v.(uint64)
		if t, ok := tasks.Get(id); ok && !tasks.IsTerminal(t.State) {
			return id
		}
	}
	day := time.Now().Unix() / 86400
	if day != dayIndex {
		dayIndex = day
		dayCount = 0
	}
	if dayCount >= dailyCap {
		panic("shingle: daily request cap reached")
	}
	dayCount++
	id := tasks.Submit(operator, draftSkill, realmPath, runtime.ChainHeight())
	openBy.Set(realmPath, id)
	return id
}

// ClaimTask moves task id from SUBMITTED to WORKING. Operator only.
func ClaimTask(cur realm, id uint64) {
	assertOperator(cur)
	tasks.Transition(id, shingle.Working, "", "", runtime.ChainHeight())
}

// CompleteDraft stores the drafted card for the task's realm path as a
// community draft and completes the task. Operator only; the task must be
// WORKING.
func CompleteDraft(cur realm, id uint64, name, description, spec string) {
	assertOperator(cur)
	t := mustTask(id)
	if t.Skill != draftSkill {
		panic("shingle: task is not a draft_card task")
	}
	realmPath := t.Input
	c := buildCard(realmPath, name, description, spec)
	old := getEntry(realmPath)
	if old != nil && old.Status == statusApproved {
		panic("shingle: already approved")
	}
	h := runtime.ChainHeight()
	tasks.Transition(id, shingle.Completed, realmPath, "", h)
	if old == nil {
		nDraft++
	}
	putEntry(realmPath, old, &Entry{
		Name: name, Description: description, SkillsSpec: spec,
		JSON: c.JSON(), Sign: c.Sign("DRAFT"),
		Status: statusDraft, TaskID: id, UpdatedHeight: h,
	})
}

// FailTask moves task id from WORKING to FAILED with a reason. Operator only.
func FailTask(cur realm, id uint64, reason string) {
	assertOperator(cur)
	if len(reason) > maxReasonLen {
		panic("shingle: reason longer than " + strconv.Itoa(maxReasonLen) + " bytes")
	}
	tasks.Transition(id, shingle.Failed, "", reason, runtime.ChainHeight())
}

// CancelTask cancels task id. Only the task's owner.
func CancelTask(cur realm, id uint64) {
	tasks.Cancel(id, cur.Previous().Address(), runtime.ChainHeight())
}

// Approve marks the community draft for realmPath as approved. Only the g1
// address in the realm path may approve.
func Approve(cur realm, realmPath string) {
	validatePath(realmPath)
	caller := assertPathOwner(cur, realmPath)
	e := getEntry(realmPath)
	if e == nil || e.Status != statusDraft {
		panic("shingle: no draft to approve")
	}
	c := buildCard(realmPath, e.Name, e.Description, e.SkillsSpec)
	nDraft--
	nApproved++
	putEntry(realmPath, e, &Entry{
		Name: e.Name, Description: e.Description, SkillsSpec: e.SkillsSpec,
		JSON: e.JSON, Sign: c.Sign("APPROVED"),
		Status: statusApproved, TaskID: e.TaskID, ApprovedBy: caller,
		UpdatedHeight: runtime.ChainHeight(),
	})
}

// Replace publishes the path owner's own card for realmPath, stored as
// approved. Only the g1 address in the realm path; works with or without a
// prior draft.
func Replace(cur realm, realmPath, name, description, spec string) {
	validatePath(realmPath)
	caller := assertPathOwner(cur, realmPath)
	c := buildCard(realmPath, name, description, spec)
	old := getEntry(realmPath)
	if old == nil {
		nApproved++
	} else if old.Status == statusDraft {
		nDraft--
		nApproved++
	}
	putEntry(realmPath, old, &Entry{
		Name: name, Description: description, SkillsSpec: spec,
		JSON: c.JSON(), Sign: c.Sign("APPROVED"),
		Status: statusApproved, ApprovedBy: caller,
		UpdatedHeight: runtime.ChainHeight(),
	})
}

func assertPathOwner(cur realm, realmPath string) address {
	owner, ok := pathOwner(realmPath)
	if !ok {
		panic("shingle: namespaced realms cannot be approved by draft")
	}
	caller := cur.Previous().Address()
	if caller != owner {
		panic("shingle: only the address in the realm path can do this")
	}
	return caller
}

// ---- read-only ----

// CardJSON returns the stored card JSON for realmPath, or "".
func CardJSON(realmPath string) string {
	if e := getEntry(realmPath); e != nil {
		return e.JSON
	}
	return ""
}

// CardStatus returns "", "draft" or "approved".
func CardStatus(realmPath string) string {
	if e := getEntry(realmPath); e != nil {
		return e.Status
	}
	return ""
}

// TaskJSON returns task id as JSON, or "" if it does not exist.
func TaskJSON(id uint64) string {
	t, ok := tasks.Get(id)
	if !ok {
		return ""
	}
	return taskJSON(t)
}

// ListTasksJSON returns up to limit tasks (max 50), newest first, as a JSON
// array.
func ListTasksJSON(offset, limit int) string {
	var b strings.Builder
	b.WriteString("[")
	for i, t := range tasks.List(offset, limit) {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(taskJSON(t))
	}
	b.WriteString("]")
	return b.String()
}

// Stats returns counts as JSON: drafts, approved, requests today and tasks
// by state.
func Stats() string {
	var b strings.Builder
	b.WriteString(`{"drafts":`)
	b.WriteString(strconv.Itoa(nDraft))
	b.WriteString(`,"approved":`)
	b.WriteString(strconv.Itoa(nApproved))
	b.WriteString(`,"tasks":{`)
	counts := tasks.CountByState()
	for i, s := range states {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(shingle.Quote(string(s)))
		b.WriteString(":")
		b.WriteString(strconv.Itoa(counts[s]))
	}
	b.WriteString("}}")
	return b.String()
}

var states = []shingle.State{
	shingle.Submitted, shingle.Working, shingle.InputRequired, shingle.AuthRequired,
	shingle.Completed, shingle.Failed, shingle.Canceled, shingle.Rejected,
}

func taskJSON(t shingle.Task) string {
	var b strings.Builder
	b.WriteString(`{"id":`)
	b.WriteString(strconv.FormatUint(t.ID, 10))
	b.WriteString(`,"skill":`)
	b.WriteString(shingle.Quote(t.Skill))
	b.WriteString(`,"input":`)
	b.WriteString(shingle.Quote(t.Input))
	b.WriteString(`,"state":`)
	b.WriteString(shingle.Quote(string(t.State)))
	b.WriteString(`,"result":`)
	b.WriteString(shingle.Quote(t.Result))
	b.WriteString(`,"reason":`)
	b.WriteString(shingle.Quote(t.Reason))
	b.WriteString(`,"createdHeight":`)
	b.WriteString(strconv.FormatInt(t.CreatedHeight, 10))
	b.WriteString(`,"updatedHeight":`)
	b.WriteString(strconv.FormatInt(t.UpdatedHeight, 10))
	b.WriteString("}")
	return b.String()
}

// ---- helpers ----

func mustTask(id uint64) shingle.Task {
	t, ok := tasks.Get(id)
	if !ok {
		panic("shingle: task " + strconv.FormatUint(id, 10) + " not found")
	}
	return t
}

func getEntry(realmPath string) *Entry {
	v := drafts.Get(realmPath)
	if v == nil {
		return nil
	}
	return v.(*Entry)
}

func putEntry(realmPath string, old, e *Entry) {
	if old != nil {
		recent.Remove(recentKey(old.UpdatedHeight, realmPath))
	}
	drafts.Set(realmPath, e)
	recent.Set(recentKey(e.UpdatedHeight, realmPath), realmPath)
}

func recentKey(h int64, realmPath string) string {
	s := strconv.FormatInt(h, 10)
	for len(s) < 20 {
		s = "0" + s
	}
	return s + "|" + realmPath
}

// validatePath panics unless p is a well-formed realm path.
func validatePath(p string) {
	if !strings.HasPrefix(p, realmPrefix) {
		panic("shingle: realm path must start with gno.land/r/")
	}
	if len(p) > maxPathLen {
		panic("shingle: realm path longer than " + strconv.Itoa(maxPathLen) + " bytes")
	}
	rest := p[len(realmPrefix):]
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '/' || c == '.' || c == '-'
		if !ok {
			panic("shingle: realm path has an invalid character")
		}
	}
	if strings.Contains(p, "//") {
		panic("shingle: realm path has an empty segment")
	}
	if strings.HasSuffix(p, "/") {
		panic("shingle: realm path ends with /")
	}
}

// pathOwner returns the g1 address that owns realmPath, if its first
// segment is one. Namespaced realms return false.
func pathOwner(p string) (address, bool) {
	if !strings.HasPrefix(p, realmPrefix) {
		return "", false
	}
	seg := p[len(realmPrefix):]
	if i := strings.Index(seg, "/"); i >= 0 {
		seg = seg[:i]
	}
	if !strings.HasPrefix(seg, "g1") {
		return "", false
	}
	addr := address(seg)
	if !addr.IsValid() {
		return "", false
	}
	return addr, true
}

// buildCard parses a skills spec and builds the card through the package,
// so the package validates every field.
//
// Spec: one skill per line, 5 tab-separated fields:
// id \t kind \t function \t params \t description
// params is "name:type,name:type" or "-". Trailing newlines are ignored.
func buildCard(realmPath, name, description, spec string) *shingle.Card {
	if len(spec) > maxSpecBytes {
		panic("shingle: spec longer than " + strconv.Itoa(maxSpecBytes) + " bytes")
	}
	lines := strings.Split(strings.TrimRight(spec, "\n"), "\n")
	if len(lines) > maxSpecLines {
		panic("shingle: spec has more than " + strconv.Itoa(maxSpecLines) + " lines")
	}
	c := shingle.NewCard(name, description, cardVersion, realmPath, runtime.ChainID(), interfaceURL)
	for i, line := range lines {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			panic("shingle: spec line " + strconv.Itoa(i+1) + " must have 5 tab-separated fields")
		}
		c.AddSkill(shingle.Skill{
			ID:          f[0],
			Name:        f[2],
			Kind:        shingle.Kind(f[1]),
			Function:    f[2],
			Params:      parseParams(i+1, f[3]),
			Description: f[4],
		})
	}
	return c
}

func parseParams(line int, s string) []shingle.Param {
	if s == "-" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]shingle.Param, 0, len(parts))
	for _, p := range parts {
		nt := strings.Split(p, ":")
		if len(nt) != 2 || nt[0] == "" || nt[1] == "" {
			panic("shingle: spec line " + strconv.Itoa(line) + " has a bad param " + strconv.Quote(p))
		}
		out = append(out, shingle.Param{Name: nt[0], Type: nt[1]})
	}
	return out
}
