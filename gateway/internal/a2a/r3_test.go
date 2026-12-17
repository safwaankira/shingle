package a2a

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"context"
	"github.com/safwaankira/shingle/gateway/internal/signer"
)

// countingDrafts counts per-IP draft slot uses.
type countingDrafts struct {
	mu                sync.Mutex
	allowed, released int
}

func (c *countingDrafts) AllowDraftIP(string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.allowed++
	return nil
}

func (c *countingDrafts) ReleaseDraftIP(string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.released++
}

// slowSigner takes a while to commit, then the new task shows on chain.
type slowSigner struct {
	fakeSigner
	up *upstream
}

func (s *slowSigner) Call(ctx context.Context, fn string, args ...string) (signer.Result, error) {
	time.Sleep(150 * time.Millisecond)
	r, err := s.fakeSigner.Call(ctx, fn, args...)
	s.up.set("vm/qeval|"+reg+".ListTasksJSON(0, 50)", qstr("["+taskJSON(3, "TASK_STATE_SUBMITTED", "")+"]"))
	return r, err
}

// R2 round 2, finding 1: concurrent draft_card calls for one realm send one
// tx and use one per-IP slot; every caller gets that task.
func TestDraftConcurrentOneTx(t *testing.T) {
	gw, up, h := newGatewayH(t, nil)
	sg := &slowSigner{up: up}
	cd := &countingDrafts{}
	h.Signer, h.Drafts = sg, cd
	var wg sync.WaitGroup
	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i] = sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog}))).ID
		}(i)
	}
	wg.Wait()
	if len(sg.calls) != 1 || cd.allowed != 1 {
		t.Fatalf("txs %d (%v), slots used %d; want 1 and 1", len(sg.calls), sg.calls, cd.allowed)
	}
	for _, id := range ids {
		if id != "3" {
			t.Fatalf("task ids %v, want all 3", ids)
		}
	}
}

// R2 round 2, finding 1: draft requests for different realms run one at a time.
func TestDraftGlobalSerial(t *testing.T) {
	gw, up, h := newGatewayH(t, nil)
	var mu sync.Mutex
	inFlight, peak := 0, 0
	h.Signer = signerFunc(func(ctx context.Context, fn string, args ...string) (signer.Result, error) {
		mu.Lock()
		inFlight++
		if inFlight > peak {
			peak = inFlight
		}
		mu.Unlock()
		time.Sleep(80 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		return signer.Result{Hash: "H", Data: "(3 uint64)"}, nil
	})
	h.Drafts = &countingDrafts{}
	up.set("vm/qeval|"+reg+".ListTasksJSON(0, 50)", qstr("[]"))
	var wg sync.WaitGroup
	for _, p := range []string{blog, wugnot} {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": p}))
		}(p)
	}
	wg.Wait()
	if peak != 1 {
		t.Fatalf("peak concurrent draft txs %d, want 1", peak)
	}
}

type signerFunc func(ctx context.Context, fn string, args ...string) (signer.Result, error)

func (f signerFunc) Call(ctx context.Context, fn string, args ...string) (signer.Result, error) {
	return f(ctx, fn, args...)
}

func blockAt(ts time.Time) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{
		"block_meta": map[string]any{"header": map[string]any{"time": ts.UTC().Format(time.RFC3339Nano)}}}})
	return b
}

func draftedWugnot(t *testing.T, up *upstream) {
	up.set("vm/qrender|"+reg+":card/gnoland/wugnot", fixture(t, "qrender_registry_card_wugnot_dev.json"))
	up.set("vm/qeval|"+reg+`.CardStatus("`+wugnot+`")`, fixture(t, "qeval_status_draft_dev.json"))
	done := strings.Replace(taskJSON(9, "TASK_STATE_COMPLETED", ""), blog, wugnot, 1)
	done = strings.Replace(done, `"updatedHeight":12`, `"updatedHeight":500`, 1)
	up.set("vm/qeval|"+reg+".ListTasksJSON(0, 50)", qstr("["+done+"]"))
}

// R2 round 2, finding 2: a realm with a DRAFT card younger than 7 days is
// refused; an older one may be re-drafted.
func TestRedraftDraftAge(t *testing.T) {
	sg := &fakeSigner{}
	gw, up := newGateway(t, sg)
	draftedWugnot(t, up)
	up.set("block|500", blockAt(time.Now().Add(-2*24*time.Hour)))
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": wugnot}))
	if r.Error == nil || r.Error.Code != CodeInvalidParams || !strings.Contains(r.Error.Message, "DRAFT") {
		t.Fatalf("2-day-old draft: want refusal, got %+v %s", r.Error, r.Result)
	}
	if len(sg.calls) != 0 {
		t.Fatalf("signer called: %v", sg.calls)
	}
	up.set("block|500", blockAt(time.Now().Add(-8*24*time.Hour)))
	r = rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": wugnot}))
	if r.Error != nil || len(sg.calls) != 1 {
		t.Fatalf("8-day-old draft: want a new request, got %+v, calls %v", r.Error, sg.calls)
	}
}

// R2 round 2, finding 2: the open-task scan pages past the first 50 tasks.
func TestDraftGateScansAllPages(t *testing.T) {
	sg := &fakeSigner{}
	gw, up := newGateway(t, sg)
	var page []string
	for i := 0; i < listMax; i++ {
		page = append(page, strings.Replace(taskJSON(1000-i, "TASK_STATE_FAILED", "x"), blog, "gno.land/r/demo/x"+strconv.Itoa(i), 1))
	}
	up.set("vm/qeval|"+reg+".ListTasksJSON(0, 50)", qstr("["+strings.Join(page, ",")+"]"))
	up.set("vm/qeval|"+reg+".ListTasksJSON(50, 50)", qstr("["+taskJSON(77, "TASK_STATE_SUBMITTED", "")+"]"))
	task := sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog})))
	if task.ID != "77" || len(sg.calls) != 0 {
		t.Fatalf("task %+v, calls %v; want the open task 77 and no tx", task, sg.calls)
	}
}

// R2 round 2, finding 8: ListTasks filters by state before resolving cards.
func TestListTasksFiltersBeforeResolve(t *testing.T) {
	gw, up := newGateway(t, nil)
	r := rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageSize": 2, "status": "TASK_STATE_FAILED"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	up.mu.Lock()
	defer up.mu.Unlock()
	for _, q := range up.queries {
		if strings.Contains(q, blog+":agent-card") || strings.Contains(q, "CardStatus") {
			t.Fatalf("filtered-out COMPLETED task was resolved: %s", q)
		}
	}
}
