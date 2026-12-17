package signer

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/gnolang/gno/tm2/pkg/amino"
	abci "github.com/gnolang/gno/tm2/pkg/bft/abci/types"
	"github.com/gnolang/gno/tm2/pkg/std"

	"github.com/safwaankira/shingle/gateway/internal/signer/tmevent"
	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// test1 of gnodev (public test mnemonic).
const (
	testMnemonic = "source bonus chronic canvas draft south burst lottery vacant surface solve popular case indicate oppose farm nothing bullet exhibit title speed wink action roast"
	testAddr     = "g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5"
	registry     = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"
	chainID      = "onyx-1"
)

// fakeRPC answers the queries the signer makes and records every
// broadcast tx after checking its signature.
type fakeRPC struct {
	t           *testing.T
	mu          sync.Mutex
	calls       int
	broadcasts  []vmmsg.MsgCall
	fees        []std.Fee
	gasUsed     int64
	deposit     int64
	simFail     bool
	simRaw      []byte // whole recorded RPC response for .app/simulate
	returnData  string
	seq         uint64
	sims        []simTx
	checkFail   bool
	deliverFail bool
}

type simTx struct {
	Msg vmmsg.MsgCall
	Fee std.Fee
}

func (f *fakeRPC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	b, _ := io.ReadAll(r.Body)
	var req struct {
		Method string `json:"method"`
		Params struct {
			Path string `json:"path"`
			Data string `json:"data"`
			Tx   string `json:"tx"`
		} `json:"params"`
	}
	_ = json.Unmarshal(b, &req)
	w.Header().Set("Content-Type", "application/json")
	switch {
	case req.Method == "abci_query" && strings.HasPrefix(req.Params.Path, "auth/accounts/"):
		acct := `{"BaseAccount":{"address":"` + testAddr + `","coins":"100000000ugnot","account_number":"42","sequence":"` + itoa(f.seq) + `"}}`
		writeQuery(w, []byte(acct), nil)
	case req.Method == "abci_query" && req.Params.Path == "auth/gasprice":
		writeQuery(w, []byte(`{"gas":"1000","price":"1ugnot"}`), nil)
	case req.Method == "abci_query" && req.Params.Path == ".app/simulate":
		stx := f.checkTx(req.Params.Data)
		f.sims = append(f.sims, simTx{stx.Msgs[0].(vmmsg.MsgCall), stx.Fee})
		if f.simRaw != nil {
			_, _ = w.Write(f.simRaw)
			return
		}
		var dtx abci.ResponseDeliverTx
		dtx.GasUsed = f.gasUsed
		if f.simFail {
			dtx.Error = abci.StringError("boom")
			dtx.Log = "Msg Traces:\n    0  x.go:1 - shingle: daily request cap reached\n"
		} else {
			dtx.Events = []abci.Event{tmevent.StorageDepositEvent{BytesDelta: 100, FeeDelta: std.NewCoin("ugnot", f.deposit), PkgPath: registry}}
		}
		writeQuery(w, nil, amino.MustMarshal(dtx))
	case req.Method == "broadcast_tx_commit":
		tx := f.checkTx(req.Params.Tx)
		if f.checkFail {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"check_tx":{"ResponseBase":{"Error":{"@type":"/std.InsufficientFundsError"},"Log":"insufficient funds"}},"deliver_tx":{},"hash":"","height":"0"}}`)
			return
		}
		f.broadcasts = append(f.broadcasts, tx.Msgs[0].(vmmsg.MsgCall))
		f.fees = append(f.fees, tx.Fee)
		f.seq++
		data := base64.StdEncoding.EncodeToString([]byte(f.returnData))
		ev := `{"@type":"/tm.StorageDepositEvent","bytes_delta":"100","fee_delta":"` + itoa(uint64(f.deposit)) + `ugnot","pkg_path":"` + registry + `"}`
		derr := "null"
		if f.deliverFail {
			derr = `{"@type":"/vm.VMError"}`
			ev = ""
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"check_tx":{"ResponseBase":{"Error":null}},"deliver_tx":{"ResponseBase":{"Error":`+derr+`,"Data":"`+data+`","Events":[`+ev+`]},"GasUsed":"`+itoa(uint64(f.gasUsed))+`"},"hash":"SEFTSA==","height":"77"}}`)
	default:
		f.t.Errorf("unexpected rpc %s %s", req.Method, req.Params.Path)
		w.WriteHeader(500)
	}
}

func (f *fakeRPC) checkTx(b64 string) std.Tx {
	bz, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		f.t.Fatalf("tx base64: %v", err)
	}
	var tx std.Tx
	if err := amino.Unmarshal(bz, &tx); err != nil {
		f.t.Fatalf("tx decode: %v", err)
	}
	sb, err := tx.GetSignBytes(chainID, 42, f.seq)
	if err != nil {
		f.t.Fatal(err)
	}
	sig := tx.Signatures[0]
	if sig.PubKey.Address().String() != testAddr || !sig.PubKey.VerifyBytes(sb, sig.Signature) {
		f.t.Fatalf("bad signature")
	}
	return tx
}

func writeQuery(w http.ResponseWriter, data, value []byte) {
	out := map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"response": map[string]any{
		"ResponseBase": map[string]any{"Error": nil, "Data": data}, "Value": value}}}
	_ = json.NewEncoder(w).Encode(out)
}

func itoa(n uint64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type fakeBudget struct {
	refuse    bool
	spent     int64
	drafts    int
	txs       int
	remaining int64 // 0 = 10 GNOT
	reserve   []int64
}

func (b *fakeBudget) CheckOperatorTx(draft bool) (int64, error) {
	if b.refuse {
		return 0, errors.New("cap reached")
	}
	if b.remaining == 0 {
		return 10_000_000 - b.spent, nil
	}
	return b.remaining - b.spent, nil
}

func (b *fakeBudget) SpendOperatorTx(draft bool, ugnot int64) error {
	if b.refuse {
		return errors.New("cap reached")
	}
	b.reserve = append(b.reserve, ugnot)
	b.spent += ugnot
	b.txs++
	if draft {
		b.drafts++
	}
	return nil
}

func (b *fakeBudget) ReleaseOperatorTx(draft bool, ugnot int64) {
	b.spent -= ugnot
	b.txs--
	if draft {
		b.drafts--
	}
}

func (b *fakeBudget) RefundUgnot(n int64) { b.spent -= n }

func newTest(t *testing.T) (*Signer, *fakeRPC, *fakeBudget) {
	f := &fakeRPC{t: t, gasUsed: 1_000_000, deposit: 400_000, returnData: "(7 uint64)\n\n"}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	b := &fakeBudget{}
	s, err := New(srv.URL, chainID, registry, testMnemonic, b, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return s, f, b
}

func TestAddressFromMnemonic(t *testing.T) {
	s, _, _ := newTest(t)
	if s.Address() != testAddr {
		t.Fatalf("address %s, want %s", s.Address(), testAddr)
	}
}

func TestBadMnemonicErrorHasNoWords(t *testing.T) {
	_, err := New("http://x", chainID, registry, "secret words that are not a mnemonic", &fakeBudget{}, nil)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestRefusesFuncsOutsideAllowList(t *testing.T) {
	s, f, b := newTest(t)
	for _, fn := range []string{"CancelTask", "Approve", "Replace", "SetOperator", "Transfer", "requestdraft", ""} {
		if _, err := s.Call(context.Background(), fn, "1"); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%q: err = %v, want ErrNotAllowed", fn, err)
		}
	}
	if f.calls != 0 || len(b.reserve) != 0 {
		t.Fatalf("refused calls touched the RPC (%d) or the budget (%d)", f.calls, len(b.reserve))
	}
}

func TestRefusesOtherPkgPaths(t *testing.T) {
	s, f, _ := newTest(t)
	for _, p := range []string{"gno.land/r/gnoland/wugnot", registry + "x", "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0", ""} {
		if _, err := s.call(context.Background(), p, "RequestDraft", []string{"x"}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%q: err = %v", p, err)
		}
	}
	if f.calls != 0 {
		t.Fatalf("rpc touched")
	}
}

func TestCallSimulatesSignsAndBroadcasts(t *testing.T) {
	s, f, b := newTest(t)
	res, err := s.Call(context.Background(), "RequestDraft", "gno.land/r/gnoland/blog")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.broadcasts) != 1 {
		t.Fatalf("broadcasts = %d", len(f.broadcasts))
	}
	m := f.broadcasts[0]
	if m.PkgPath != registry || m.Func != "RequestDraft" || len(m.Args) != 1 || m.Args[0] != "gno.land/r/gnoland/blog" {
		t.Fatalf("msg = %+v", m)
	}
	wantMaxDep := int64(400_000*13/10 + depositSlack)
	if m.MaxDeposit.AmountOf("ugnot") != wantMaxDep {
		t.Fatalf("max deposit %v, want %d", m.MaxDeposit, wantMaxDep)
	}
	fee := f.fees[0]
	if fee.GasWanted != 1_300_000 || fee.GasFee.Amount != 2600 || fee.GasFee.Denom != "ugnot" {
		t.Fatalf("fee = %+v (want 1.3M gas, 1300×1ugnot×2)", fee)
	}
	id, err := ParseUint64(res.Data)
	if err != nil || id != 7 {
		t.Fatalf("id %d err %v", id, err)
	}
	if res.Fee != 2600 || res.Deposit != 400_000 || res.Height != 77 {
		t.Fatalf("res = %+v", res)
	}
	if b.drafts != 1 || b.reserve[0] != 2600+wantMaxDep || b.spent != 2600+400_000 {
		t.Fatalf("budget = %+v", b)
	}
}

func TestBudgetRefusalBlocksBroadcast(t *testing.T) {
	s, f, b := newTest(t)
	b.refuse = true
	if _, err := s.Call(context.Background(), "ClaimTask", "1"); err == nil {
		t.Fatal("want error")
	}
	if len(f.broadcasts) != 0 {
		t.Fatal("broadcast despite cap")
	}
}

func TestSimulationFailureBlocksBroadcast(t *testing.T) {
	s, f, b := newTest(t)
	f.simFail = true
	_, err := s.Call(context.Background(), "RequestDraft", "gno.land/r/gnoland/blog")
	if err == nil || !strings.Contains(err.Error(), "daily request cap reached") {
		t.Fatalf("err = %v", err)
	}
	if len(f.broadcasts) != 0 || len(b.reserve) != 0 {
		t.Fatal("broadcast or reservation after failed simulation")
	}
}

// Recorded on onyx-1 (simulate only, nothing broadcast): a MsgCall whose pkg
// path fails validation returns a /vm.InvalidPkgPathError, a type this binary
// doesn't register. It used to surface as "bad simulate response".
func TestSimulationChainErrorTypeFromFixture(t *testing.T) {
	s, f, b := newTest(t)
	raw, err := os.ReadFile("../../testdata/simulate_badpath_onyx.json")
	if err != nil {
		t.Fatal(err)
	}
	f.simRaw = raw
	_, err = s.Call(context.Background(), "ClaimTask", "1")
	if err == nil || !strings.Contains(err.Error(), "ClaimTask simulation failed: vm.InvalidPkgPathError") ||
		strings.Contains(err.Error(), "bad simulate response") {
		t.Fatalf("err = %v", err)
	}
	if len(f.broadcasts) != 0 || len(b.reserve) != 0 {
		t.Fatal("broadcast or reservation after failed simulation")
	}
}

// Recorded on onyx-1: ClaimTask on a task that doesn't exist panics in the realm.
func TestSimulationRealmPanicFromFixture(t *testing.T) {
	s, f, _ := newTest(t)
	raw, err := os.ReadFile("../../testdata/simulate_claim_missing_onyx.json")
	if err != nil {
		t.Fatal(err)
	}
	f.simRaw = raw
	_, err = s.Call(context.Background(), "ClaimTask", "999999")
	if err == nil || !strings.HasSuffix(err.Error(), "simulation failed: VM panic: shingle: task 999999 not found") {
		t.Fatalf("err = %v", err)
	}
	if len(f.broadcasts) != 0 {
		t.Fatal("broadcast after failed simulation")
	}
}

func TestDecodeDeliverTxUnknownTypeWithLog(t *testing.T) {
	field := func(num int, v []byte) []byte {
		out := binary.AppendUvarint(nil, uint64(num<<3|2))
		out = binary.AppendUvarint(out, uint64(len(v)))
		return append(out, v...)
	}
	anyErr := field(1, []byte("/vm.TypeCheckError"))
	base := append(field(1, anyErr), field(4, []byte("Msg Traces:\n    0  x.go:1 - main.gno:3: undefined: foo\nStacktrace: ..."))...)
	value := field(1, base)
	value = append(value, binary.AppendUvarint(binary.AppendUvarint(nil, 3<<3|0), 4242)...)

	s, f, _ := newTest(t)
	resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"response": map[string]any{
		"ResponseBase": map[string]any{"Error": nil}, "Value": value}}})
	f.simRaw = resp
	_, err := s.Call(context.Background(), "ClaimTask", "1")
	if err == nil || !strings.HasSuffix(err.Error(), "simulation failed: vm.TypeCheckError: main.gno:3: undefined: foo") {
		t.Fatalf("err = %v", err)
	}
	if typ, _, _, gas, ok := decodeDeliverTx(value); !ok || typ != "/vm.TypeCheckError" || gas != 4242 {
		t.Fatalf("decode %q %d %v", typ, gas, ok)
	}
	if _, _, _, _, ok := decodeDeliverTx([]byte{0x0a, 0x7f, 0x01}); ok {
		t.Fatal("truncated input accepted")
	}
}
