// Package a2a serves an A2A v1.0 JSON-RPC endpoint per realm at
// POST /a2a/{realm path}: SendMessage, GetTask, CancelTask, ListTasks.
//
// Read skills run at once and return a completed Task with the result. Write
// skills return a completed Task whose artifact ("unsigned-tx") is an
// unsigned transaction for a human to sign; nothing is broadcast. Both run
// through the same tool layer as the MCP endpoint (internal/mcp), over an
// in-memory MCP session. Their tasks are synthetic (ids "local-…").
//
// For the Shingle registry realm only, the async skill draft_card sends
// RequestDraft with the operator key; the Task id is the on-chain task id and
// GetTask/ListTasks read the registry's tasks.
//
// CancelTask is not supported for draft_card tasks that are still running
// (SUBMITTED or WORKING): the operator key's allow-list is kept strict
// (RequestDraft, ClaimTask, CompleteDraft, FailTask, RejectTask) and does not
// include the registry's CancelTask. Such a call returns
// UnsupportedOperationError (-32004); a task in a terminal state returns
// TaskNotCancelableError (-32002). Stale WORKING tasks are settled by the
// worker instead (retried once, then failed).
package a2a

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/safwaankira/shingle/gateway/internal/caps"
	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/mcp"
	"github.com/safwaankira/shingle/gateway/internal/ratelimit"
	"github.com/safwaankira/shingle/gateway/internal/signer"
	"github.com/safwaankira/shingle/gateway/internal/worker"
)

// Limits (same request limits as the MCP endpoint).
const (
	MaxBody    = 64 << 10
	RatePerMin = 60
	maxLocal   = 1000
	listMax    = 50
	// pageMax caps a ListTasks page one below the registry's 50-row limit:
	// one extra row is read to know whether a next page exists.
	pageMax = listMax - 1
	// MaxDraftAge: a realm whose card is a community DRAFT may be re-drafted
	// only once that draft is older than this.
	MaxDraftAge = 7 * 24 * time.Hour
	// maxTaskPages bounds the draft gate's task scan (50 tasks a page).
	maxTaskPages = 200
)

// JSON-RPC and A2A error codes (A2A v1.0 spec §8.2 / a2a.proto).
const (
	CodeParse            = -32700
	CodeInvalidRequest   = -32600
	CodeMethodNotFound   = -32601
	CodeInvalidParams    = -32602
	CodeInternal         = -32603
	CodeServer           = -32000 // rate or spending cap
	CodeTaskNotFound     = -32001
	CodeTaskNotCancel    = -32002
	CodeUnsupportedOp    = -32004
	stateCompleted       = "TASK_STATE_COMPLETED"
	stateFailed          = "TASK_STATE_FAILED"
	stateInputRequired   = "TASK_STATE_INPUT_REQUIRED"
	draftFunction        = "RequestDraft"
	localPrefix          = "local-"
	artifactUnsignedTx   = "unsigned-tx"
	artifactResult       = "result"
	artifactDraftRequest = "draft-card"
)

var terminal = map[string]bool{
	"TASK_STATE_COMPLETED": true, "TASK_STATE_FAILED": true,
	"TASK_STATE_CANCELED": true, "TASK_STATE_REJECTED": true,
}

var knownStates = map[string]bool{
	"TASK_STATE_SUBMITTED": true, "TASK_STATE_WORKING": true, "TASK_STATE_INPUT_REQUIRED": true,
	"TASK_STATE_AUTH_REQUIRED": true, "TASK_STATE_COMPLETED": true, "TASK_STATE_FAILED": true,
	"TASK_STATE_CANCELED": true, "TASK_STATE_REJECTED": true,
}

// TxSender is the operator signer (signer.Signer).
type TxSender interface {
	Call(ctx context.Context, fn string, args ...string) (signer.Result, error)
}

// DraftLimiter is the per-IP draft limit (caps.Caps).
type DraftLimiter interface {
	AllowDraftIP(ip string) error
	ReleaseDraftIP(ip string)
}

// Handler serves /a2a/{realm...}.
type Handler struct {
	Chain     *chain.Client
	Resolver  *cards.Resolver
	PublicURL string
	Registry  string
	Payable   *mcp.PayableIndex // nil: every write skill takes an optional send
	Signer    TxSender          // nil: draft_card is unavailable
	Drafts    DraftLimiter      // required when Signer is set
	Log       *slog.Logger
	// TrustFlyClientIP uses Fly-Client-IP as the client address.
	TrustFlyClientIP bool
	Now              func() time.Time

	once    sync.Once
	limiter *ratelimit.Limiter
	mu      sync.Mutex
	local   map[string]Task
	order   []string
	ctxs    map[uint64]string // draft task id -> caller's contextId

	// Draft requests run one at a time (draftSem); a duplicate for a realm
	// that is already in flight waits for and shares the first call's task.
	draftSem chan struct{}
	flights  map[string]*flight
}

// flight is one in-flight draft request for a realm path.
type flight struct {
	done chan struct{}
	task Task
	err  *rpcError
}

// CORS for the MCP and A2A endpoints.
const (
	CORSMethods = "POST, GET, DELETE, OPTIONS"
	CORSHeaders = "Content-Type, Accept, Mcp-Session-Id, Mcp-Protocol-Version, A2A-Version, Last-Event-ID"
)

// Preflight sets the CORS headers and answers an OPTIONS preflight with
// 204 (returning true when it did).
func Preflight(w http.ResponseWriter, r *http.Request) bool {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", "Mcp-Session-Id, Mcp-Protocol-Version")
	if r.Method != http.MethodOptions {
		return false
	}
	h.Set("Access-Control-Allow-Methods", CORSMethods)
	h.Set("Access-Control-Allow-Headers", CORSHeaders)
	h.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
	return true
}

// ---- wire types ----

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Part is an A2A v1.0 Part (one of text / data).
type Part struct {
	Text      string `json:"text,omitempty"`
	Data      any    `json:"data,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
}

// Message is an A2A message.
type Message struct {
	MessageID string `json:"messageId"`
	ContextID string `json:"contextId,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
	Role      string `json:"role"`
	Parts     []Part `json:"parts"`
}

// Status is a TaskStatus.
type Status struct {
	State     string   `json:"state"`
	Message   *Message `json:"message,omitempty"`
	Timestamp string   `json:"timestamp,omitempty"`
}

// Artifact is a task output.
type Artifact struct {
	ArtifactID string `json:"artifactId"`
	Name       string `json:"name,omitempty"`
	Parts      []Part `json:"parts"`
}

// Task is an A2A Task.
type Task struct {
	ID        string         `json:"id"`
	ContextID string         `json:"contextId"`
	Status    Status         `json:"status"`
	Artifacts []Artifact     `json:"artifacts,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

func (h *Handler) init() {
	h.once.Do(func() {
		if h.Now == nil {
			h.Now = time.Now
		}
		if h.Log == nil {
			h.Log = slog.Default()
		}
		if h.PublicURL == "" {
			h.PublicURL = cards.DefaultPublicURL
		}
		h.limiter = &ratelimit.Limiter{PerMin: RatePerMin, Now: func() time.Time { return h.Now() }}
		h.local = map[string]Task{}
		h.draftSem = make(chan struct{}, 1)
		h.flights = map[string]*flight{}
	})
}

// ServeHTTP handles one JSON-RPC request (no batches).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.init()
	if Preflight(w, r) {
		return
	}
	realm := strings.TrimPrefix(r.URL.Path, "/a2a/")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeHTTP(w, http.StatusMethodNotAllowed, map[string]string{
			"error":   "A2A JSON-RPC: send POST requests. The agent card is at the URL below.",
			"cardUrl": strings.TrimRight(h.PublicURL, "/") + "/r/" + realm + "/.well-known/agent-card.json",
		})
		return
	}
	if !h.limiter.Allow(h.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		writeHTTP(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit: 60 A2A requests per minute"})
		return
	}
	if !cards.ValidPath(realm) {
		writeHTTP(w, http.StatusBadRequest, map[string]string{"error": "invalid realm path: want gno.land/r/<namespace>/<name>[/...]"})
		return
	}
	if r.ContentLength > MaxBody {
		writeHTTP(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body over 64 KB"})
		return
	}
	var req rpcRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
	if err := dec.Decode(&req); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeHTTP(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body over 64 KB"})
			return
		}
		h.reply(w, nil, nil, &rpcError{CodeParse, "parse error"})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		h.reply(w, req.ID, nil, &rpcError{CodeInvalidRequest, "invalid request: want jsonrpc 2.0 with a method"})
		return
	}
	var (
		res  any
		rerr *rpcError
	)
	ctx := r.Context()
	switch req.Method {
	case "SendMessage":
		res, rerr = h.sendMessage(ctx, r, realm, req.Params)
	case "GetTask":
		res, rerr = h.getTask(ctx, realm, req.Params)
	case "CancelTask":
		res, rerr = h.cancelTask(ctx, realm, req.Params)
	case "ListTasks":
		res, rerr = h.listTasks(ctx, realm, req.Params)
	default:
		rerr = &rpcError{CodeMethodNotFound, "method not found: " + clip(req.Method, 40) + " (supported: SendMessage, GetTask, CancelTask, ListTasks)"}
	}
	h.reply(w, req.ID, res, rerr)
}

func (h *Handler) reply(w http.ResponseWriter, id json.RawMessage, res any, rerr *rpcError) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if rerr != nil {
		out["error"] = rerr
	} else {
		out["result"] = res
	}
	writeHTTP(w, http.StatusOK, out)
}

// ---- SendMessage ----

type sendParams struct {
	Message *struct {
		MessageID string `json:"messageId"`
		ContextID string `json:"contextId"`
		Role      string `json:"role"`
		Parts     []struct {
			Text *string         `json:"text"`
			Data json.RawMessage `json:"data"`
		} `json:"parts"`
	} `json:"message"`
}

type skillCall struct {
	Skill string          `json:"skill"`
	Args  json.RawMessage `json:"args"`
}

func (h *Handler) sendMessage(ctx context.Context, r *http.Request, realm string, raw json.RawMessage) (any, *rpcError) {
	var p sendParams
	if err := json.Unmarshal(raw, &p); err != nil || p.Message == nil || len(p.Message.Parts) == 0 {
		return nil, &rpcError{CodeInvalidParams, "params.message with at least one part is required"}
	}
	var call *skillCall
	var text strings.Builder
	for _, part := range p.Message.Parts {
		if len(part.Data) > 0 && string(part.Data) != "null" {
			var sc skillCall
			if err := json.Unmarshal(part.Data, &sc); err != nil || sc.Skill == "" {
				return nil, &rpcError{CodeInvalidParams, `data part must be {"skill": "<id>", "args": {...}}`}
			}
			call = &sc
			break
		}
		if part.Text != nil {
			text.WriteString(*part.Text)
			text.WriteByte(' ')
		}
	}

	card, err := h.Resolver.Resolve(ctx, realm)
	switch {
	case err == nil:
	case errors.Is(err, cards.ErrNotFound):
		return nil, &rpcError{CodeInvalidParams, "realm not found"}
	default:
		h.Log.Warn("a2a resolve failed", "realm", realm, "err", err)
		return nil, &rpcError{CodeInternal, "chain query failed"}
	}
	tools, err := mcp.BuildTools(card.JSON)
	if err != nil {
		return nil, &rpcError{CodeInternal, "card unusable"}
	}
	mcp.AttachSend(ctx, h.Payable, realm, tools)
	callerCtx := clip(p.Message.ContextID, 128)
	ctxID := callerCtx
	if ctxID == "" {
		ctxID = newID()
	}

	var tool *mcp.Tool
	args := json.RawMessage("{}")
	if call != nil {
		want := strings.ToLower(call.Skill)
		for i := range tools {
			if tools[i].Name == want {
				tool = &tools[i]
			}
		}
		if tool == nil {
			return nil, &rpcError{CodeInvalidParams, "unknown skill " + strconv.Quote(clip(call.Skill, 64)) + "; skills: " + skillList(tools)}
		}
		if len(call.Args) > 0 && string(call.Args) != "null" {
			args = call.Args
		}
	} else {
		matches := matchText(text.String(), tools, card.JSON)
		if len(matches) != 1 {
			return h.inputRequired(ctxID, realm, "Which skill? Send a data part {\"skill\": \"<id>\", \"args\": {...}}. Skills: "+skillList(tools)), nil
		}
		tool = matches[0]
		if len(tool.Params) > 0 {
			return h.inputRequired(ctxID, realm, "Skill "+tool.Name+" needs arguments. Send a data part {\"skill\": \""+tool.Name+"\", \"args\": {"+paramList(tool)+"}}."), nil
		}
	}

	if tool.Operator {
		if realm != h.Registry || tool.Function != draftFunction {
			return nil, &rpcError{CodeUnsupportedOp, "skill " + tool.Name + " is not served by this gateway"}
		}
		return h.draft(ctx, r, callerCtx, args)
	}
	return h.runTool(ctx, realm, card, *tool, ctxID, args)
}

func (h *Handler) inputRequired(ctxID, realm, msg string) any {
	t := Task{
		ID: localPrefix + newID(), ContextID: ctxID,
		Status:   Status{State: stateInputRequired, Message: agentText(msg), Timestamp: h.stamp()},
		Metadata: map[string]any{"realmPath": realm},
	}
	h.remember(t)
	return map[string]any{"task": t}
}

// runTool executes a read or builds an unsigned write through the MCP tool
// layer, over an in-memory MCP session.
func (h *Handler) runTool(ctx context.Context, realm string, card cards.Card, tool mcp.Tool, ctxID string, args json.RawMessage) (any, *rpcError) {
	var argMap map[string]any
	if err := json.Unmarshal(args, &argMap); err != nil {
		return nil, &rpcError{CodeInvalidParams, "args must be a JSON object"}
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: "shingle-a2a", Version: "0.1.0"}, nil)
	tool.Register(srv, &mcp.Env{Chain: h.Chain, Realm: realm, Card: card, PublicURL: h.PublicURL})
	st, ct := sdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		return nil, &rpcError{CodeInternal, "tool session failed"}
	}
	defer ss.Close()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "shingle-a2a-client", Version: "0.1.0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, &rpcError{CodeInternal, "tool session failed"}
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: tool.Name, Arguments: argMap})
	if err != nil {
		// Schema validation errors from the SDK land here.
		return nil, &rpcError{CodeInvalidParams, "bad args for " + tool.Name + ": " + clip(err.Error(), 200)}
	}
	var txt strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			txt.WriteString(tc.Text)
		}
	}
	t := Task{ID: localPrefix + newID(), ContextID: ctxID,
		Metadata: map[string]any{"realmPath": realm, "skill": tool.Name, "function": tool.Function, "kind": tool.Kind, "trust": card.Trust}}
	switch {
	case res.IsError:
		t.Status = Status{State: stateFailed, Message: agentText(txt.String()), Timestamp: h.stamp()}
	case tool.Kind == "write":
		t.Status = Status{State: stateCompleted, Message: agentText("Nothing was sent. A human must sign this transaction."), Timestamp: h.stamp()}
		t.Artifacts = []Artifact{{ArtifactID: artifactUnsignedTx, Name: artifactUnsignedTx,
			Parts: []Part{{Data: res.StructuredContent, MediaType: "application/json"}, {Text: txt.String()}}}}
	default:
		t.Status = Status{State: stateCompleted, Timestamp: h.stamp()}
		t.Artifacts = []Artifact{{ArtifactID: artifactResult, Name: artifactResult, Parts: []Part{{Text: txt.String()}}}}
	}
	h.remember(t)
	return map[string]any{"task": t}, nil
}

// draft sends RequestDraft with the operator key and returns the on-chain
// task. The whole path (gate, per-IP slot, signer) is serialized: one draft
// request is in flight at a time, and a duplicate for a realm already in
// flight gets the first call's task (or error) instead of a second tx.
func (h *Handler) draft(ctx context.Context, r *http.Request, ctxID string, args json.RawMessage) (any, *rpcError) {
	if h.Signer == nil || h.Drafts == nil {
		return nil, &rpcError{CodeUnsupportedOp, "draft_card is not enabled on this gateway"}
	}
	var a struct {
		RealmPath string `json:"realmPath"`
	}
	if err := json.Unmarshal(args, &a); err != nil || !cards.ValidPath(a.RealmPath) {
		return nil, &rpcError{CodeInvalidParams, `args.realmPath must be a realm path such as "gno.land/r/gnoland/blog"`}
	}
	h.mu.Lock()
	if f := h.flights[a.RealmPath]; f != nil {
		h.mu.Unlock()
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, &rpcError{CodeInternal, "request cancelled"}
		}
		if f.err != nil {
			return nil, f.err
		}
		t := copyTask(f.task)
		if ctxID != "" {
			t.ContextID = ctxID
		}
		t.Metadata["existing"] = true
		return map[string]any{"task": t}, nil
	}
	f := &flight{done: make(chan struct{})}
	h.flights[a.RealmPath] = f
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.flights, a.RealmPath)
		h.mu.Unlock()
		close(f.done)
	}()

	select {
	case h.draftSem <- struct{}{}:
	case <-ctx.Done():
		f.err = &rpcError{CodeInternal, "request cancelled"}
		return nil, f.err
	}
	defer func() { <-h.draftSem }()

	f.task, f.err = h.draftLocked(ctx, r, ctxID, a.RealmPath)
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{"task": copyTask(f.task)}, nil
}

// draftLocked runs under draftSem.
func (h *Handler) draftLocked(ctx context.Context, r *http.Request, ctxID, path string) (Task, *rpcError) {
	// Gates: nothing below spends a slot, a cap or a tx.
	if open, ok, rerr := h.draftGate(ctx, path); rerr != nil {
		return Task{}, rerr
	} else if ok {
		if ctxID != "" {
			open.ContextID = ctxID
		}
		open.Metadata["existing"] = true
		return open, nil
	}
	ip := h.clientIP(r)
	if err := h.Drafts.AllowDraftIP(ip); err != nil {
		return Task{}, &rpcError{CodeServer, err.Error()}
	}
	res, err := h.Signer.Call(ctx, draftFunction, path)
	if err != nil {
		h.Log.Warn("draft request failed", "realm", path, "err", err)
		if errors.Is(err, signer.ErrNotSent) {
			h.Drafts.ReleaseDraftIP(ip)
		}
		if errors.Is(err, caps.ErrCap) {
			return Task{}, &rpcError{CodeServer, capMessage(err)}
		}
		return Task{}, &rpcError{CodeInternal, "draft request refused by the chain or the gateway; try again later"}
	}
	id, err := signer.ParseUint64(res.Data)
	if err != nil {
		return Task{}, &rpcError{CodeInternal, "draft request sent (tx " + res.Hash + ") but its task id is unreadable"}
	}
	h.Log.Info("draft requested", "task", id, "realm", path, "hash", res.Hash)
	t, found, err := h.chainTask(ctx, id)
	if err != nil || !found {
		t = Task{ID: strconv.FormatUint(id, 10), Status: Status{State: "TASK_STATE_SUBMITTED"},
			Metadata: map[string]any{"skill": worker.DraftCardSkill, "realmPath": path, "registry": h.Registry}}
	}
	if ctxID != "" {
		h.rememberCtx(id, ctxID)
	}
	t.ContextID = h.contextFor(id)
	t.Metadata["txHash"] = res.Hash
	return t, nil
}

// copyTask copies t with its own Metadata map.
func copyTask(t Task) Task {
	m := make(map[string]any, len(t.Metadata)+1)
	for k, v := range t.Metadata {
		m[k] = v
	}
	t.Metadata = m
	return t
}

// draftGate refuses a draft for a realm that is not live on chain, has no
// callable non-admin function, already has a VERIFIED or APPROVED card, or
// has a DRAFT card younger than MaxDraftAge. If an open draft_card task exists
// for the path it is returned (ok = true). Every task is scanned (paged).
func (h *Handler) draftGate(ctx context.Context, path string) (Task, bool, *rpcError) {
	status, err := h.Chain.PkgStatus(ctx, path)
	if err != nil && !chain.IsChainError(err) {
		h.Log.Warn("draft gate: pkgmeta failed", "realm", path, "err", err)
		return Task{}, false, &rpcError{CodeInternal, "chain query failed"}
	}
	if status != "live" {
		return Task{}, false, &rpcError{CodeInvalidParams, "no live realm at " + path + " on " + h.Chain.ChainID}
	}
	help, err := h.Chain.HelpJSON(ctx, path)
	if err != nil {
		if errors.Is(err, chain.ErrNotFound) {
			return Task{}, false, &rpcError{CodeInvalidParams, "no live realm at " + path + " on " + h.Chain.ChainID}
		}
		h.Log.Warn("draft gate: help failed", "realm", path, "err", err)
		return Task{}, false, &rpcError{CodeInternal, "chain query failed"}
	}
	if fns, adminOnly := worker.UserFunctions(help); len(fns) == 0 || adminOnly {
		return Task{}, false, &rpcError{CodeInvalidParams, "realm has no callable non-admin function to describe"}
	}
	// A cached card may predate a draft that just completed: read it fresh.
	h.Resolver.Forget(path)
	card, err := h.Resolver.Resolve(ctx, path)
	switch {
	case errors.Is(err, cards.ErrNotFound):
		return Task{}, false, &rpcError{CodeInvalidParams, "no live realm at " + path + " on " + h.Chain.ChainID}
	case err != nil:
		h.Log.Warn("draft gate: resolve failed", "realm", path, "err", err)
		return Task{}, false, &rpcError{CodeInternal, "chain query failed"}
	case card.Trust == cards.Verified || card.Trust == cards.Approved:
		return Task{}, false, &rpcError{CodeInvalidParams, "realm already has a " + card.Trust + " card; no draft needed"}
	}
	var lastDone int64 // newest completion height of a draft_card task for path
	for page := 0; ; page++ {
		if page == maxTaskPages {
			h.Log.Warn("draft gate: task scan hit the page cap", "pages", page)
			return Task{}, false, &rpcError{CodeInternal, "task list too long to scan"}
		}
		ts, err := worker.ListTasks(ctx, h.Chain, h.Registry, page*listMax, listMax)
		if err != nil {
			h.Log.Warn("draft gate: list tasks failed", "err", err)
			return Task{}, false, &rpcError{CodeInternal, "chain query failed"}
		}
		for _, ct := range ts {
			if ct.Skill != worker.DraftCardSkill || ct.Input != path {
				continue
			}
			if !terminal[ct.State] {
				return h.toA2A(ctx, ct), true, nil
			}
			if ct.State == stateCompleted && ct.UpdatedHeight > lastDone {
				lastDone = ct.UpdatedHeight
			}
		}
		if len(ts) < listMax {
			break
		}
	}
	if card.Trust == cards.Draft {
		if lastDone == 0 {
			return Task{}, false, &rpcError{CodeInvalidParams, "realm already has a DRAFT card; no new draft needed"}
		}
		at, err := h.Chain.BlockTime(ctx, lastDone)
		if err != nil {
			h.Log.Warn("draft gate: block time failed", "height", lastDone, "err", err)
			return Task{}, false, &rpcError{CodeInternal, "chain query failed"}
		}
		if age := h.Now().Sub(at); age < MaxDraftAge {
			return Task{}, false, &rpcError{CodeInvalidParams, "realm already has a DRAFT card from " +
				at.UTC().Format("2006-01-02") + "; a new draft is allowed once it is 7 days old"}
		}
	}
	return Task{}, false, nil
}

// capMessage keeps only the cap's own text (no upstream detail).
func capMessage(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, caps.ErrCap.Error()); i >= 0 {
		msg = msg[i:]
	}
	return clip(msg, 200)
}

// ---- GetTask / CancelTask / ListTasks ----

type idParams struct {
	ID string `json:"id"`
}

func (h *Handler) getTask(ctx context.Context, realm string, raw json.RawMessage) (any, *rpcError) {
	var p idParams
	if err := json.Unmarshal(raw, &p); err != nil || p.ID == "" {
		return nil, &rpcError{CodeInvalidParams, "params.id is required"}
	}
	if strings.HasPrefix(p.ID, localPrefix) {
		if t, ok := h.lookup(p.ID); ok && t.Metadata["realmPath"] == realm {
			return t, nil
		}
		return nil, &rpcError{CodeTaskNotFound, "task not found"}
	}
	id, ok := h.registryID(realm, p.ID)
	if !ok {
		return nil, &rpcError{CodeTaskNotFound, "task not found"}
	}
	t, found, err := h.chainTask(ctx, id)
	if err != nil {
		return nil, &rpcError{CodeInternal, "chain query failed"}
	}
	if !found {
		return nil, &rpcError{CodeTaskNotFound, "task not found"}
	}
	return t, nil
}

func (h *Handler) cancelTask(ctx context.Context, realm string, raw json.RawMessage) (any, *rpcError) {
	res, rerr := h.getTask(ctx, realm, raw)
	if rerr != nil {
		return nil, rerr
	}
	t := res.(Task)
	if terminal[t.Status.State] || strings.HasPrefix(t.ID, localPrefix) {
		return nil, &rpcError{CodeTaskNotCancel, "task is in a terminal state (" + t.Status.State + ")"}
	}
	// The operator key may only sign RequestDraft, ClaimTask, CompleteDraft,
	// FailTask and RejectTask (signer allow-list, kept strict on purpose), so
	// the registry's CancelTask can't be called from here. See package doc.
	return nil, &rpcError{CodeUnsupportedOp, "CancelTask is not supported for running draft tasks: the operator key is not allowed to call CancelTask; the worker settles every task (stale ones are retried once, then failed)"}
}

type listParams struct {
	PageSize  int    `json:"pageSize"`
	PageToken string `json:"pageToken"`
	Status    string `json:"status"`
}

func (h *Handler) listTasks(ctx context.Context, realm string, raw json.RawMessage) (any, *rpcError) {
	if realm != h.Registry {
		return nil, &rpcError{CodeUnsupportedOp, "ListTasks is served for the Shingle registry realm only"}
	}
	var p listParams
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &rpcError{CodeInvalidParams, "bad params"}
		}
	}
	if p.PageSize <= 0 || p.PageSize > pageMax {
		p.PageSize = pageMax
	}
	offset := 0
	if p.PageToken != "" {
		n, err := strconv.Atoi(p.PageToken)
		if err != nil || n < 0 {
			return nil, &rpcError{CodeInvalidParams, "bad pageToken"}
		}
		offset = n
	}
	if p.Status != "" && !knownStates[p.Status] {
		return nil, &rpcError{CodeInvalidParams, "bad status filter"}
	}
	// One extra row tells whether another page exists.
	ts, err := worker.ListTasks(ctx, h.Chain, h.Registry, offset, p.PageSize+1)
	if err != nil {
		h.Log.Warn("list tasks failed", "err", err)
		return nil, &rpcError{CodeInternal, "chain query failed"}
	}
	more := len(ts) > p.PageSize
	if more {
		ts = ts[:p.PageSize]
	}
	out := make([]Task, 0, len(ts))
	for _, ct := range ts {
		// Filter on the raw state first: toA2A may resolve a card.
		if p.Status != "" && ct.State != p.Status {
			continue
		}
		out = append(out, h.toA2A(ctx, ct))
	}
	next := ""
	if more {
		next = strconv.Itoa(offset + len(ts))
	}
	res := map[string]any{"tasks": out, "nextPageToken": next, "pageSize": p.PageSize}
	if total, ok := h.totalTasks(ctx, p.Status); ok {
		res["totalSize"] = total
	}
	return res, nil
}

// totalTasks is the registry's task count, for one state when status is set.
func (h *Handler) totalTasks(ctx context.Context, status string) (int, bool) {
	out, err := h.Chain.QEval(ctx, h.Registry, "Stats()")
	if err != nil {
		return 0, false
	}
	s, err := chain.UnquoteString(out)
	if err != nil {
		return 0, false
	}
	var st struct {
		Tasks map[string]int `json:"tasks"`
	}
	if json.Unmarshal([]byte(s), &st) != nil {
		return 0, false
	}
	if status != "" {
		return st.Tasks[status], true
	}
	n := 0
	for _, c := range st.Tasks {
		n += c
	}
	return n, true
}

func (h *Handler) registryID(realm, id string) (uint64, bool) {
	if realm != h.Registry {
		return 0, false
	}
	n, err := strconv.ParseUint(id, 10, 64)
	return n, err == nil
}

func (h *Handler) chainTask(ctx context.Context, id uint64) (Task, bool, error) {
	out, err := h.Chain.QEval(ctx, h.Registry, "TaskJSON("+strconv.FormatUint(id, 10)+")")
	if err != nil {
		return Task{}, false, err
	}
	s, err := chain.UnquoteString(out)
	if err != nil {
		return Task{}, false, err
	}
	if s == "" {
		return Task{}, false, nil
	}
	var ct worker.Task
	if err := json.Unmarshal([]byte(s), &ct); err != nil {
		return Task{}, false, err
	}
	return h.toA2A(ctx, ct), true, nil
}

// toA2A maps an on-chain task 1:1 (state strings are already TASK_STATE_*).
func (h *Handler) toA2A(ctx context.Context, ct worker.Task) Task {
	id := strconv.FormatUint(ct.ID, 10)
	state := ct.State
	if !knownStates[state] {
		state = "TASK_STATE_UNSPECIFIED"
	}
	t := Task{ID: id, ContextID: h.contextFor(ct.ID), Status: Status{State: state},
		Metadata: map[string]any{
			"skill": ct.Skill, "realmPath": ct.Input, "registry": h.Registry,
			"chainId": h.Chain.ChainID, "createdHeight": ct.CreatedHeight, "updatedHeight": ct.UpdatedHeight,
		}}
	if ct.Reason != "" {
		t.Status.Message = agentText(ct.Reason)
	}
	if state == stateCompleted && ct.Skill == worker.DraftCardSkill {
		cardURL := strings.TrimRight(h.PublicURL, "/") + "/card/" + ct.Input
		trust := "UNKNOWN"
		if c, err := h.Resolver.Resolve(ctx, ct.Input); err == nil {
			trust = c.Trust
		}
		t.Artifacts = []Artifact{{ArtifactID: artifactDraftRequest, Name: artifactDraftRequest, Parts: []Part{
			{Data: map[string]any{"realmPath": ct.Input, "cardUrl": cardURL, "trust": trust}, MediaType: "application/json"},
			{Text: "Community draft card stored for " + ct.Input + ": " + cardURL},
		}}}
	}
	return t
}

// contextFor is the caller's contextId for a draft task this gateway sent
// (kept in memory), else a stable one derived from the id.
func (h *Handler) contextFor(id uint64) string {
	h.mu.Lock()
	c, ok := h.ctxs[id]
	h.mu.Unlock()
	if ok {
		return c
	}
	return "shingle-draft-" + strconv.FormatUint(id, 10)
}

func (h *Handler) rememberCtx(id uint64, c string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctxs == nil {
		h.ctxs = map[uint64]string{}
	}
	if len(h.ctxs) >= maxLocal {
		for k := range h.ctxs {
			delete(h.ctxs, k)
			break
		}
	}
	h.ctxs[id] = c
}

// ---- helpers ----

func (h *Handler) remember(t Task) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.order) >= maxLocal {
		delete(h.local, h.order[0])
		h.order = h.order[1:]
	}
	h.local[t.ID] = t
	h.order = append(h.order, t.ID)
}

func (h *Handler) lookup(id string) (Task, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.local[id]
	return t, ok
}

func (h *Handler) stamp() string { return h.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func agentText(s string) *Message {
	return &Message{MessageID: newID(), Role: "ROLE_AGENT", Parts: []Part{{Text: s}}}
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func skillList(tools []mcp.Tool) string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func paramList(t *mcp.Tool) string {
	ps := make([]string, len(t.Params))
	for i, p := range t.Params {
		ps[i] = strconv.Quote(p.Name) + ": <" + p.Type + ">"
	}
	return strings.Join(ps, ", ")
}

// matchText returns the tools whose skill id or name appears in text.
func matchText(text string, tools []mcp.Tool, cardJSON []byte) []*mcp.Tool {
	low := strings.ToLower(text)
	if strings.TrimSpace(low) == "" {
		return nil
	}
	var c struct {
		Skills []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"skills"`
	}
	_ = json.Unmarshal(cardJSON, &c)
	names := map[string]string{}
	for _, s := range c.Skills {
		names[strings.ToLower(s.ID)] = strings.ToLower(s.Name)
	}
	var out []*mcp.Tool
	for i := range tools {
		t := &tools[i]
		if strings.Contains(low, t.Name) || (names[t.Name] != "" && len(names[t.Name]) >= 3 && strings.Contains(low, names[t.Name])) {
			out = append(out, t)
		}
	}
	return out
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

func writeHTTP(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) clientIP(r *http.Request) string {
	return ratelimit.ClientKey(r, h.TrustFlyClientIP)
}
