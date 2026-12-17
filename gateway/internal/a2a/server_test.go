package a2a

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/caps"
	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/httpapi"
	"github.com/safwaankira/shingle/gateway/internal/mcp"
	"github.com/safwaankira/shingle/gateway/internal/signer"
)

const (
	reg    = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	wugnot = "gno.land/r/gnoland/wugnot"
	blog   = "gno.land/r/gnoland/blog"
	// R2 finding 2 fixtures.
	adminOnly = "gno.land/r/demo/adminonly"
	ghost     = "gno.land/r/nope/nothing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rpcData(s string) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"response": map[string]any{
		"ResponseBase": map[string]any{"Error": nil, "Data": base64.StdEncoding.EncodeToString([]byte(s)), "Log": ""},
	}}})
	return b
}

func qstr(s string) []byte { return rpcData("(" + strconv.Quote(s) + " string)") }

func taskJSON(id int, state, reason string) string {
	return `{"id":` + strconv.Itoa(id) + `,"skill":"draft_card","input":"` + blog + `","state":"` + state +
		`","result":"","reason":"` + reason + `","createdHeight":10,"updatedHeight":12}`
}

var allStates = []string{"TASK_STATE_SUBMITTED", "TASK_STATE_WORKING", "TASK_STATE_INPUT_REQUIRED", "TASK_STATE_AUTH_REQUIRED",
	"TASK_STATE_COMPLETED", "TASK_STATE_FAILED", "TASK_STATE_CANCELED", "TASK_STATE_REJECTED"}

type upstream struct {
	srv     *httptest.Server
	mu      sync.Mutex
	queries []string
	rpc     map[string][]byte
}

// set replaces one upstream answer (key "path|data", or "block|<height>").
func (u *upstream) set(key string, v []byte) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.rpc[key] = v
}

func newUpstream(t *testing.T) *upstream {
	u := &upstream{}
	rpc := map[string][]byte{
		"vm/qrender|" + reg + ":agent-card":        fixture(t, "qrender_registry_agentcard_onyx.json"),
		"vm/qrender|" + wugnot + ":agent-card":     fixture(t, "qrender_wugnot_agentcard_404.json"),
		"vm/qeval|" + wugnot + ".TotalSupply()":    fixture(t, "qeval_wugnot_totalsupply.json"),
		"vm/qeval|" + reg + ".TaskJSON(99)":        qstr(""),
		"vm/qeval|" + reg + ".TaskJSON(3)":         qstr(taskJSON(3, "TASK_STATE_SUBMITTED", "")),
		"vm/qeval|" + reg + ".ListTasksJSON(0, 2)": qstr("[" + taskJSON(8, "TASK_STATE_COMPLETED", "") + "," + taskJSON(7, "TASK_STATE_FAILED", "bad") + "]"),
		"vm/qeval|" + reg + ".Stats()":             qstr(`{"drafts":1,"approved":0,"tasks":{"TASK_STATE_COMPLETED":5,"TASK_STATE_FAILED":3}}`),
	}
	for _, p := range []string{reg, wugnot, blog, adminOnly} {
		rpc["vm/qpkgmeta_json|"+p] = rpcData(`{"path":"` + p + `","status":"live","creator":"g1x"}`)
	}
	rpc["vm/qeval|"+reg+".ListTasksJSON(0, 3)"] = qstr("[" + taskJSON(8, "TASK_STATE_COMPLETED", "") + "," + taskJSON(7, "TASK_STATE_FAILED", "bad") + "," + taskJSON(6, "TASK_STATE_FAILED", "bad") + "]")
	rpc["vm/qeval|"+reg+".ListTasksJSON(6, 3)"] = qstr("[" + taskJSON(2, "TASK_STATE_COMPLETED", "") + "," + taskJSON(1, "TASK_STATE_FAILED", "bad") + "]")
	rpc["vm/qeval|"+reg+".ListTasksJSON(6, 2)"] = rpc["vm/qeval|"+reg+".ListTasksJSON(6, 3)"]
	rpc["vm/qeval|"+reg+".TaskJSON(200)"] = qstr(strings.Replace(taskJSON(200, "TASK_STATE_COMPLETED", ""), blog, wugnot, 1))
	rpc["vm/qpkgmeta_json|"+ghost] = rpcData(`{"path":"` + ghost + `","status":"absent"}`)
	rpc["vm/qeval|"+reg+".ListTasksJSON(0, 50)"] = qstr("[" + strings.Replace(taskJSON(9, "TASK_STATE_WORKING", ""), blog, wugnot, 1) + "," + taskJSON(8, "TASK_STATE_COMPLETED", "") + "]")
	for i, s := range allStates {
		rpc["vm/qeval|"+reg+".TaskJSON("+strconv.Itoa(100+i)+")"] = qstr(taskJSON(100+i, s, "why "+s))
	}
	u.rpc = rpc
	notFound := fixture(t, "qrender_pkg_not_found_mainnet.json")
	help := fixture(t, "help_wugnot.json")
	helpBlog := fixture(t, "help_blog.json")
	missing := fixture(t, "help_missing.json")
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/r/gnoland/wugnot$help&json":
				w.Write(help)
				return
			case "/r/gnoland/blog$help&json":
				w.Write(helpBlog)
				return
			case strings.TrimPrefix(adminOnly, "gno.land") + "$help&json":
				w.Write([]byte(`{"pkg_path":"` + adminOnly + `","functions":[{"name":"SetOwner","crossing":true,"params":[{"name":"a","type":"address"}]},{"name":"AdminReset","crossing":true,"params":[]}]}`))
				return
			}
			w.WriteHeader(404)
			w.Write(missing)
			return
		}
		var req struct {
			Method string
			Params struct{ Path, Data, Height string }
		}
		json.NewDecoder(r.Body).Decode(&req)
		d, _ := base64.StdEncoding.DecodeString(req.Params.Data)
		key := req.Params.Path + "|" + string(d)
		if req.Method != "abci_query" {
			key = req.Method + "|" + req.Params.Height
		}
		u.mu.Lock()
		u.queries = append(u.queries, key)
		f, ok := u.rpc[key]
		u.mu.Unlock()
		if ok {
			w.Write(f)
			return
		}
		w.Write(notFound)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

type fakeSigner struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (f *fakeSigner) Call(ctx context.Context, fn string, args ...string) (signer.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fn+"("+strings.Join(args, ",")+")")
	if f.err != nil {
		return signer.Result{}, f.err
	}
	return signer.Result{Hash: "TXHASH", Height: 5, Data: "(3 uint64)\n\n"}, nil
}

func newGateway(t *testing.T, sg TxSender) (*httptest.Server, *upstream) {
	gw, up, _ := newGatewayH(t, sg)
	return gw, up
}

func newGatewayH(t *testing.T, sg TxSender) (*httptest.Server, *upstream, *Handler) {
	up := newUpstream(t)
	c := &chain.Client{RPC: up.srv.URL, Gnoweb: up.srv.URL, ChainID: "onyx-1", Registry: reg, HTTP: up.srv.Client()}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	res := cards.New(c)
	res.Log = log
	cp, err := caps.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{Chain: c, Resolver: res, PublicURL: "https://shingle-tavern.fly.dev", Registry: reg, Log: log, Drafts: cp}
	if sg != nil {
		h.Signer = sg
	}
	api := &httpapi.Server{Chain: c, Resolver: res, Log: log, A2A: h}
	gw := httptest.NewServer(api.Handler())
	t.Cleanup(gw.Close)
	return gw, up, h
}

type rpcResp struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

func rpcCall(t *testing.T, gw *httptest.Server, realm, method string, params any) rpcResp {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	resp, err := http.Post(gw.URL+"/a2a/"+realm, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var r rpcResp
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if string(r.ID) != "7" {
		t.Fatalf("id not echoed: %s", r.ID)
	}
	return r
}

func dataMsg(skill string, args any) map[string]any {
	return map[string]any{"message": map[string]any{"messageId": "m1", "role": "ROLE_USER",
		"parts": []any{map[string]any{"data": map[string]any{"skill": skill, "args": args}}}}}
}

func textMsg(s string) map[string]any {
	return map[string]any{"message": map[string]any{"messageId": "m1", "role": "ROLE_USER",
		"parts": []any{map[string]any{"text": s}}}}
}

func sendTask(t *testing.T, r rpcResp) Task {
	t.Helper()
	if r.Error != nil {
		t.Fatalf("rpc error %+v", r.Error)
	}
	var out struct {
		Task Task `json:"task"`
	}
	if err := json.Unmarshal(r.Result, &out); err != nil {
		t.Fatal(err)
	}
	return out.Task
}

func TestSendMessageRead(t *testing.T) {
	gw, _ := newGateway(t, nil)
	task := sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", dataMsg("total_supply", map[string]any{})))
	if !strings.HasPrefix(task.ID, "local-") || task.Status.State != "TASK_STATE_COMPLETED" || len(task.Artifacts) != 1 {
		t.Fatalf("task %+v", task)
	}
	if txt := task.Artifacts[0].Parts[0].Text; !strings.Contains(txt, "int64") && txt == "" {
		t.Fatalf("result %q", txt)
	}
	// GetTask returns the synthetic task on the same realm only.
	g := rpcCall(t, gw, wugnot, "GetTask", map[string]any{"id": task.ID})
	if g.Error != nil {
		t.Fatalf("get local: %+v", g.Error)
	}
	if g2 := rpcCall(t, gw, blog, "GetTask", map[string]any{"id": task.ID}); g2.Error == nil || g2.Error.Code != CodeTaskNotFound {
		t.Fatalf("local task leaked to another realm: %+v", g2)
	}
}

func TestSendMessageWriteReturnsUnsignedTx(t *testing.T) {
	sg := &fakeSigner{}
	gw, up := newGateway(t, sg)
	task := sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", dataMsg("transfer", map[string]any{"to": "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", "amount": 5})))
	if task.Status.State != "TASK_STATE_COMPLETED" || len(task.Artifacts) != 1 || task.Artifacts[0].Name != "unsigned-tx" {
		t.Fatalf("task %+v", task)
	}
	b, _ := json.Marshal(task.Artifacts[0].Parts[0].Data)
	if !strings.Contains(string(b), `"func":"Transfer"`) || !strings.Contains(string(b), "gnokey maketx call") {
		t.Fatalf("artifact %s", b)
	}
	if len(sg.calls) != 0 {
		t.Fatal("write skill touched the signer")
	}
	for _, q := range up.queries {
		if strings.Contains(q, "broadcast") {
			t.Fatal("broadcast")
		}
	}
}

func TestSendMessageBadArgs(t *testing.T) {
	gw, _ := newGateway(t, nil)
	r := rpcCall(t, gw, wugnot, "SendMessage", dataMsg("transfer", map[string]any{"to": "nope", "amount": 5}))
	task := sendTask(t, r)
	if task.Status.State != "TASK_STATE_FAILED" {
		t.Fatalf("task %+v", task)
	}
	if r := rpcCall(t, gw, wugnot, "SendMessage", dataMsg("nosuch", nil)); r.Error == nil || r.Error.Code != CodeInvalidParams {
		t.Fatalf("unknown skill: %+v", r)
	}
}

func TestSendMessageTextPicksSkillOrAsks(t *testing.T) {
	gw, _ := newGateway(t, nil)
	task := sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", textMsg("what is the total_supply?")))
	if task.Status.State != "TASK_STATE_COMPLETED" {
		t.Fatalf("task %+v", task)
	}
	task = sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", textMsg("hello there")))
	if task.Status.State != "TASK_STATE_INPUT_REQUIRED" || !strings.Contains(task.Status.Message.Parts[0].Text, "Which skill") {
		t.Fatalf("task %+v", task)
	}
	task = sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", textMsg("please transfer")))
	if task.Status.State != "TASK_STATE_INPUT_REQUIRED" || !strings.Contains(task.Status.Message.Parts[0].Text, `"to"`) {
		t.Fatalf("task %+v", task)
	}
}

func TestSendMessageDraft(t *testing.T) {
	sg := &fakeSigner{}
	gw, _ := newGateway(t, sg)
	task := sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog})))
	if task.ID != "3" || task.Status.State != "TASK_STATE_SUBMITTED" || task.Metadata["txHash"] != "TXHASH" {
		t.Fatalf("task %+v", task)
	}
	if len(sg.calls) != 1 || sg.calls[0] != "RequestDraft("+blog+")" {
		t.Fatalf("calls %v", sg.calls)
	}
	if r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": "not a path"})); r.Error == nil || r.Error.Code != CodeInvalidParams {
		t.Fatalf("bad path accepted: %+v", r)
	}
	if len(sg.calls) != 1 {
		t.Fatal("bad path reached the signer")
	}
}

func TestDraftCapErrors(t *testing.T) {
	sg := &fakeSigner{err: errors.Join(caps.ErrCap, errors.New("5 draft requests per UTC day"))}
	gw, _ := newGateway(t, sg)
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog}))
	if r.Error == nil || r.Error.Code != CodeServer {
		t.Fatalf("%+v", r)
	}
}

func TestDraftPerIPLimit(t *testing.T) {
	sg := &fakeSigner{}
	gw, _ := newGateway(t, sg)
	for i := 0; i < caps.DraftsPerIPHour; i++ {
		sendTask(t, rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog})))
	}
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog}))
	if r.Error == nil || r.Error.Code != CodeServer || len(sg.calls) != caps.DraftsPerIPHour {
		t.Fatalf("11th: %+v calls %d", r.Error, len(sg.calls))
	}
}

func TestDraftDisabledWithoutSigner(t *testing.T) {
	gw, _ := newGateway(t, nil)
	r := rpcCall(t, gw, reg, "SendMessage", dataMsg("draft_card", map[string]any{"realmPath": blog}))
	if r.Error == nil || r.Error.Code != CodeUnsupportedOp {
		t.Fatalf("%+v", r)
	}
}

func TestGetTaskMapsStatesOneToOne(t *testing.T) {
	gw, _ := newGateway(t, nil)
	for i, s := range allStates {
		r := rpcCall(t, gw, reg, "GetTask", map[string]any{"id": strconv.Itoa(100 + i)})
		if r.Error != nil {
			t.Fatalf("%s: %+v", s, r.Error)
		}
		var task Task
		_ = json.Unmarshal(r.Result, &task)
		if task.Status.State != s || task.ID != strconv.Itoa(100+i) || task.Status.Message.Parts[0].Text != "why "+s {
			t.Fatalf("%s -> %+v", s, task)
		}
		if s == "TASK_STATE_COMPLETED" && (len(task.Artifacts) != 1 || !strings.Contains(task.Artifacts[0].Parts[1].Text, "/card/"+blog)) {
			t.Fatalf("completed artifact %+v", task.Artifacts)
		}
	}
	if r := rpcCall(t, gw, reg, "GetTask", map[string]any{"id": "99"}); r.Error == nil || r.Error.Code != CodeTaskNotFound {
		t.Fatalf("missing: %+v", r)
	}
	if r := rpcCall(t, gw, wugnot, "GetTask", map[string]any{"id": "3"}); r.Error == nil || r.Error.Code != CodeTaskNotFound {
		t.Fatalf("registry id on another realm: %+v", r)
	}
}

func TestCancelTask(t *testing.T) {
	sg := &fakeSigner{}
	gw, _ := newGateway(t, sg)
	if r := rpcCall(t, gw, reg, "CancelTask", map[string]any{"id": "104"}); r.Error == nil || r.Error.Code != CodeTaskNotCancel {
		t.Fatalf("terminal: %+v", r)
	}
	if r := rpcCall(t, gw, reg, "CancelTask", map[string]any{"id": "3"}); r.Error == nil || r.Error.Code != CodeUnsupportedOp ||
		!strings.Contains(r.Error.Message, "not supported for running draft tasks") {
		t.Fatalf("open: %+v", r)
	}
	if r := rpcCall(t, gw, reg, "CancelTask", map[string]any{"id": "99"}); r.Error == nil || r.Error.Code != CodeTaskNotFound {
		t.Fatalf("missing: %+v", r)
	}
	if len(sg.calls) != 0 {
		t.Fatalf("cancel signed something: %v", sg.calls)
	}
}

func TestListTasks(t *testing.T) {
	gw, _ := newGateway(t, nil)
	r := rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageSize": 2})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	var out struct {
		Tasks         []Task `json:"tasks"`
		NextPageToken string `json:"nextPageToken"`
		TotalSize     int    `json:"totalSize"`
	}
	_ = json.Unmarshal(r.Result, &out)
	if len(out.Tasks) != 2 || out.Tasks[0].ID != "8" || out.NextPageToken != "2" || out.TotalSize != 8 {
		t.Fatalf("%+v", out)
	}
	r = rpcCall(t, gw, reg, "ListTasks", map[string]any{"pageSize": 2, "status": "TASK_STATE_FAILED"})
	_ = json.Unmarshal(r.Result, &out)
	if len(out.Tasks) != 1 || out.Tasks[0].ID != "7" {
		t.Fatalf("filter %+v", out)
	}
	if r := rpcCall(t, gw, wugnot, "ListTasks", nil); r.Error == nil || r.Error.Code != CodeUnsupportedOp {
		t.Fatalf("non-registry: %+v", r)
	}
}

func TestProtocolErrors(t *testing.T) {
	gw, _ := newGateway(t, nil)
	if r := rpcCall(t, gw, wugnot, "message/send", nil); r.Error == nil || r.Error.Code != CodeMethodNotFound {
		t.Fatalf("%+v", r)
	}
	resp, _ := http.Post(gw.URL+"/a2a/"+wugnot, "application/json", strings.NewReader("{nope"))
	var pr rpcResp
	json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()
	if pr.Error == nil || pr.Error.Code != CodeParse {
		t.Fatalf("parse: %+v", pr)
	}
	resp, _ = http.Get(gw.URL + "/a2a/" + wugnot)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 405 || resp.Header.Get("Allow") != "POST" || !strings.Contains(string(b), "/r/"+wugnot+"/.well-known/agent-card.json") {
		t.Fatalf("GET: %d %s", resp.StatusCode, b)
	}
	resp, _ = http.Post(gw.URL+"/a2a/not/a/realm", "application/json", strings.NewReader("{}"))
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("bad path status %d", resp.StatusCode)
	}
}

// payableSource: Deposit reads OriginSend, Transfer doesn't.
type payableSource struct{}

func (payableSource) QFile(_ context.Context, path string) (string, error) {
	switch path {
	case wugnot:
		return "wugnot.gno", nil
	case wugnot + "/wugnot.gno":
		return "package wugnot\nfunc Deposit(cur realm) { _ = unsafe.OriginSend() }\nfunc Transfer(cur realm, to address, amount int64) {}\n", nil
	}
	return "", errors.New("not found")
}

func TestSendMessageWriteWithSend(t *testing.T) {
	sg := &fakeSigner{}
	gw, _, h := newGatewayH(t, sg)
	h.Payable = &mcp.PayableIndex{Source: payableSource{}}
	task := sendTask(t, rpcCall(t, gw, wugnot, "SendMessage", dataMsg("deposit", map[string]any{"send": "1000000ugnot"})))
	if task.Status.State != "TASK_STATE_COMPLETED" || len(task.Artifacts) != 1 {
		t.Fatalf("task %+v", task)
	}
	b, _ := json.Marshal(task.Artifacts[0].Parts[0].Data)
	for _, want := range []string{`"send":"1000000ugnot"`, `-send '1000000ugnot'`, `.send=1000000ugnot`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("artifact lacks %s: %s", want, b)
		}
	}
	// Transfer doesn't read coins: send is refused.
	r := rpcCall(t, gw, wugnot, "SendMessage", dataMsg("transfer", map[string]any{"to": "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", "amount": 5, "send": 5}))
	if r.Error == nil {
		if tk := sendTask(t, r); tk.Status.State != "TASK_STATE_FAILED" {
			t.Errorf("send on transfer accepted: %+v", tk)
		}
	}
	if len(sg.calls) != 0 {
		t.Fatal("write skill touched the signer")
	}
}
