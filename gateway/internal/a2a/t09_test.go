package a2a

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// T09 pre-step A: a repeat draft_card soon after a draft completed is refused
// by the 7-day gate even though the resolver had cached the realm's earlier
// UNVERIFIED card (the gate forgets the cache before it resolves).
func TestRepeatDraftAfterCompletionRefused(t *testing.T) {
	sg := &fakeSigner{}
	gw, up, h := newGatewayH(t, sg)
	// First request: wugnot has an open task; this caches its UNVERIFIED card.
	task := sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": wugnot})))
	if task.ID != "9" || len(sg.calls) != 0 {
		t.Fatalf("first request: task %+v, calls %v", task, sg.calls)
	}
	if c, err := h.Resolver.Resolve(t.Context(), wugnot); err != nil || c.Trust != "UNVERIFIED" {
		t.Fatalf("cached card %+v %v, want UNVERIFIED", c.Trust, err)
	}
	// The draft completes on chain 5 minutes ago; the cache still holds UNVERIFIED.
	draftedWugnot(t, up)
	up.set("block|500", blockAt(time.Now().Add(-5*time.Minute)))
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": wugnot}))
	if r.Error == nil || r.Error.Code != CodeInvalidParams || !strings.Contains(r.Error.Message, "DRAFT") {
		t.Fatalf("repeat draft within 10 min: want the 7-day refusal, got %+v %s", r.Error, r.Result)
	}
	if len(sg.calls) != 0 {
		t.Fatalf("signer called: %v", sg.calls)
	}
}

// T09 pre-step B: a page is at most 49 rows, so the extra probe row fits the
// registry's 50-row limit and nextPageToken works past 50 tasks.
func TestListTasksPagesPast50(t *testing.T) {
	gw, up := newGateway(t, nil)
	var rows []string
	for i := 0; i < 50; i++ {
		rows = append(rows, taskJSON(100-i, "TASK_STATE_FAILED", "x"))
	}
	up.set("vm/qeval|"+reg+".ListTasksJSON(0, 50)", qstr("["+strings.Join(rows, ",")+"]"))
	up.set("vm/qeval|"+reg+".ListTasksJSON(49, 50)", qstr("["+taskJSON(51, "TASK_STATE_FAILED", "x")+"]"))
	for _, size := range []any{nil, 500} {
		params := map[string]any{}
		if size != nil {
			params["pageSize"] = size
		}
		r := rpcCall(t, gw, reg, "ListTasks", params)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		var res struct {
			Tasks    []Task `json:"tasks"`
			Next     string `json:"nextPageToken"`
			PageSize int    `json:"pageSize"`
		}
		if err := json.Unmarshal(r.Result, &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Tasks) != 49 || res.PageSize != 49 || res.Next != "49" {
			t.Fatalf("size %v: got %d tasks, pageSize %d, next %q; want 49, 49, \"49\"", size, len(res.Tasks), res.PageSize, res.Next)
		}
	}
	r := rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageToken": "49"})
	if r.Error != nil || !strings.Contains(string(r.Result), `"id":"`+strconv.Itoa(51)+`"`) {
		t.Fatalf("page 2: %+v %s", r.Error, r.Result)
	}
}
