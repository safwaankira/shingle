// Package signer signs and broadcasts the Shingle operator's own txs: a
// MsgCall to the registry realm, for one of five allow-listed functions.
// Nothing else can be signed here. It is the only place in the gateway that
// holds a key.
//
// Built on the tm2 packages of github.com/gnolang/gno v1.9.0 (keys, amino,
// std) rather than gnoclient, whose import graph pulls in the whole Gno VM,
// gRPC and OpenTelemetry (51 MB test binary vs 11.5 MB).
package signer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnolang/gno/tm2/pkg/amino"
	abci "github.com/gnolang/gno/tm2/pkg/bft/abci/types"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/crypto/bip39"
	"github.com/gnolang/gno/tm2/pkg/crypto/hd"
	"github.com/gnolang/gno/tm2/pkg/crypto/secp256k1"
	"github.com/gnolang/gno/tm2/pkg/std"

	"github.com/safwaankira/shingle/gateway/internal/signer/tmevent"
	"github.com/safwaankira/shingle/gateway/internal/signer/vmmsg"
)

// Allowed is the complete list of functions the operator key may call.
var Allowed = map[string]bool{
	"RequestDraft":  true,
	"ClaimTask":     true,
	"CompleteDraft": true,
	"FailTask":      true,
	"RejectTask":    true,
}

// ErrNotSent is wrapped by every error returned before the tx reached a
// block (caps, simulation, CheckTx, RPC failures before broadcast): nothing
// was spent. A failure after broadcast does not wrap it.
var ErrNotSent = errors.New("signer: tx not sent")

type notSentError struct{ err error }

func (e notSentError) Error() string   { return e.err.Error() }
func (e notSentError) Unwrap() []error { return []error{ErrNotSent, e.err} }

// ErrNotAllowed is returned for any pkg path or function outside the list.
var ErrNotAllowed = errors.New("signer: call not allowed")

const (
	simulateGas   = 150_000_000 // simulation pass only: mainnet CompleteDraft used 27.4M (801 B spec), 30.0M (974 B), 74.4M (3203 B); a 4096 B spec ≈ 98M; sim fee ≈ 0.15 GNOT
	simMaxDeposit = 3_000_000   // simulation max deposit never above 3 GNOT
	gasMarginNum  = 13          // gas wanted = simulated gas used × 1.3
	gasMarginDen  = 10
	feeMultiplier = 2     // fee = live gas price × 2
	depositSlack  = 10000 // ugnot added to the simulated deposit (0.01 GNOT)
	callTimeout   = 30 * time.Second
	maxBody       = 4 << 20
)

// Budget is the cap check run before anything is built or signed, and again
// before the broadcast (caps.Caps).
type Budget interface {
	// CheckOperatorTx checks every cap without recording anything and
	// returns the GNOT (ugnot) left in today's budget.
	CheckOperatorTx(draft bool) (remainingUgnot int64, err error)
	SpendOperatorTx(draft bool, ugnot int64) error
	// ReleaseOperatorTx undoes a reservation for a tx that was never sent.
	ReleaseOperatorTx(draft bool, ugnot int64)
	RefundUgnot(n int64)
}

// Result of a delivered tx.
type Result struct {
	Hash    string // base64, as the RPC reports it
	Height  int64
	Data    string // the call's return value text, e.g. "(5 uint64)"
	GasUsed int64
	Fee     int64 // ugnot
	Deposit int64 // ugnot locked
}

// Signer holds the operator key.
type Signer struct {
	RPC      string
	ChainID  string
	Registry string
	HTTP     *http.Client
	Budget   Budget

	mu   sync.Mutex
	priv secp256k1.PrivKeySecp256k1
	addr crypto.Address

	signFn func(msg vmmsg.MsgCall, gasWanted, feeUgnot int64, accNum, seq uint64) ([]byte, error) // test seam; nil = sign
}

// New derives the key from mnemonic (BIP44 m/44'/118'/0'/0/0, as gnokey).
// Errors never contain the mnemonic.
func New(rpc, chainID, registry, mnemonic string, budget Budget, hc *http.Client) (*Signer, error) {
	if budget == nil {
		return nil, errors.New("signer: budget required")
	}
	seed, err := bip39.NewSeedWithErrorChecking(strings.TrimSpace(mnemonic), "")
	if err != nil {
		return nil, errors.New("signer: invalid operator mnemonic")
	}
	master, ch := hd.ComputeMastersFromSeed(seed)
	key, err := hd.DerivePrivateKeyForPath(master, ch, hd.NewFundraiserParams(0, crypto.CoinType, 0).String())
	if err != nil {
		return nil, errors.New("signer: key derivation failed")
	}
	if hc == nil {
		hc = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	s := &Signer{RPC: rpc, ChainID: chainID, Registry: registry, HTTP: hc, Budget: budget}
	s.priv = secp256k1.PrivKeySecp256k1(key)
	s.addr = s.priv.PubKey().Address()
	return s, nil
}

// Address is the operator's g1 address.
func (s *Signer) Address() string { return s.addr.String() }

// Call signs and broadcasts registry.fn(args...) and waits for the block.
func (s *Signer) Call(ctx context.Context, fn string, args ...string) (Result, error) {
	return s.call(ctx, s.Registry, fn, args)
}

func (s *Signer) call(ctx context.Context, pkgPath, fn string, args []string) (Result, error) {
	res, sent, err := s.callInner(ctx, pkgPath, fn, args)
	if err != nil && !sent {
		err = notSentError{err}
	}
	return res, err
}

// callInner reports sent = true once the tx may have reached a block.
func (s *Signer) callInner(ctx context.Context, pkgPath, fn string, args []string) (_ Result, sent bool, _ error) {
	if pkgPath == "" || pkgPath != s.Registry {
		return Result{}, false, fmt.Errorf("%w: pkg path %q", ErrNotAllowed, pkgPath)
	}
	if !Allowed[fn] {
		return Result{}, false, fmt.Errorf("%w: func %q", ErrNotAllowed, fn)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	// Every cap is checked before anything is built or signed.
	draft := fn == "RequestDraft"
	remaining, err := s.Budget.CheckOperatorTx(draft)
	if err != nil {
		return Result{}, false, err
	}
	if remaining <= 0 {
		return Result{}, false, errors.New("signer: no GNOT left in today's budget")
	}
	accNum, seq, err := s.account(ctx)
	if err != nil {
		return Result{}, false, err
	}
	gp, err := s.gasPrice(ctx)
	if err != nil {
		return Result{}, false, err
	}
	// The simulation's own fee comes out of the deposit budget first.
	simFee := fee(simulateGas, gp, 1)
	simDeposit := min(remaining-simFee, simMaxDeposit)
	if simDeposit <= 0 {
		return Result{}, false, errors.New("signer: not enough GNOT left in today's budget")
	}
	msg := vmmsg.MsgCall{Caller: s.addr, PkgPath: pkgPath, Func: fn, Args: args,
		MaxDeposit: std.Coins{std.NewCoin("ugnot", simDeposit)}}

	// Pass 1: simulate to learn gas used and storage deposit.
	simTx, err := s.signTx(msg, simulateGas, simFee, accNum, seq)
	if err != nil {
		return Result{}, false, err
	}
	dtx, err := s.simulate(ctx, simTx)
	if err != nil {
		return Result{}, false, err
	}
	if dtx.Error != nil {
		return Result{}, false, fmt.Errorf("signer: %s simulation failed: %s", fn, firstTrace(dtx.Log))
	}
	gasWanted := dtx.GasUsed * gasMarginNum / gasMarginDen
	if gasWanted < 100_000 {
		gasWanted = 100_000
	}
	deposit := tmevent.Deposit(dtx.Events)
	maxDeposit := deposit*gasMarginNum/gasMarginDen + depositSlack
	msg.MaxDeposit = std.Coins{std.NewCoin("ugnot", maxDeposit)}
	f := fee(gasWanted, gp, feeMultiplier)
	worst := f + maxDeposit

	// Caps again (records the reservation), then pass 2: sign and broadcast.
	if err := s.Budget.SpendOperatorTx(draft, worst); err != nil {
		return Result{}, false, err
	}
	tx, err := s.signTx(msg, gasWanted, f, accNum, seq)
	if err != nil {
		s.Budget.ReleaseOperatorTx(draft, worst)
		return Result{}, false, err
	}
	res, err := s.broadcast(ctx, tx)
	if err != nil {
		// Unknown outcome: keep the full reservation counted.
		return Result{}, true, err
	}
	if res.notSent {
		// Rejected at CheckTx: never included, nothing spent.
		s.Budget.ReleaseOperatorTx(draft, worst)
		return Result{}, false, res.err
	}
	res.Fee = f
	if res.Deposit > maxDeposit {
		res.Deposit = maxDeposit
	}
	s.Budget.RefundUgnot(worst - f - res.Deposit)
	if res.err != nil {
		return res.Result, true, res.err
	}
	return res.Result, true, nil
}

func fee(gasWanted int64, gp std.GasPrice, mult int64) int64 {
	if gp.Gas <= 0 || gp.Price.Amount <= 0 {
		return 1000 * mult
	}
	units := (gasWanted + gp.Gas - 1) / gp.Gas
	return units * gp.Price.Amount * mult
}

func (s *Signer) signTx(msg vmmsg.MsgCall, gasWanted, feeUgnot int64, accNum, seq uint64) ([]byte, error) {
	if s.signFn != nil {
		return s.signFn(msg, gasWanted, feeUgnot, accNum, seq)
	}
	return s.sign(msg, gasWanted, feeUgnot, accNum, seq)
}

func (s *Signer) sign(msg vmmsg.MsgCall, gasWanted, feeUgnot int64, accNum, seq uint64) ([]byte, error) {
	tx := std.Tx{
		Msgs: []std.Msg{msg},
		Fee:  std.NewFee(gasWanted, std.NewCoin("ugnot", feeUgnot)),
	}
	tx.Signatures = []std.Signature{{}}
	signBytes, err := tx.GetSignBytes(s.ChainID, accNum, seq)
	if err != nil {
		return nil, fmt.Errorf("signer: sign bytes: %w", err)
	}
	sig, err := s.priv.Sign(signBytes)
	if err != nil {
		return nil, errors.New("signer: signing failed")
	}
	tx.Signatures = []std.Signature{{PubKey: s.priv.PubKey(), Signature: sig}}
	bz, err := amino.Marshal(tx)
	if err != nil {
		return nil, fmt.Errorf("signer: encode tx: %w", err)
	}
	return bz, nil
}

// ---- RPC ----

func (s *Signer) account(ctx context.Context) (uint64, uint64, error) {
	data, _, err := s.query(ctx, "auth/accounts/"+s.addr.String(), nil)
	if err != nil {
		return 0, 0, err
	}
	var a struct {
		BaseAccount struct {
			AccountNumber string `json:"account_number"`
			Sequence      string `json:"sequence"`
		} `json:"BaseAccount"`
	}
	if err := json.Unmarshal(data, &a); err != nil || a.BaseAccount.AccountNumber == "" {
		return 0, 0, errors.New("signer: operator account not found on chain")
	}
	n, err1 := strconv.ParseUint(a.BaseAccount.AccountNumber, 10, 64)
	q, err2 := strconv.ParseUint(a.BaseAccount.Sequence, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, errors.New("signer: bad account json")
	}
	return n, q, nil
}

func (s *Signer) gasPrice(ctx context.Context) (std.GasPrice, error) {
	var gp std.GasPrice
	data, _, err := s.query(ctx, "auth/gasprice", nil)
	if err != nil {
		return gp, err
	}
	if err := amino.UnmarshalJSON(data, &gp); err != nil {
		return gp, fmt.Errorf("signer: bad gas price: %w", err)
	}
	return gp, nil
}

func (s *Signer) simulate(ctx context.Context, tx []byte) (abci.ResponseDeliverTx, error) {
	var dtx abci.ResponseDeliverTx
	_, value, err := s.query(ctx, ".app/simulate", tx)
	if err != nil {
		return dtx, err
	}
	if err := amino.Unmarshal(value, &dtx); err != nil {
		// The error is a chain type this binary doesn't register (e.g.
		// /vm.InvalidPkgPathError: we don't link the Gno VM). Read the
		// fields by hand so the chain's message still reaches the caller.
		typ, data, log, gasUsed, ok := decodeDeliverTx(value)
		if !ok || typ == "" {
			return dtx, fmt.Errorf("signer: bad simulate response: %w", err)
		}
		msg := strings.TrimPrefix(typ, "/")
		switch {
		case strings.TrimSpace(log) != "":
			msg += ": " + firstTrace(log)
		case len(bytes.TrimSpace(data)) > 0:
			msg += ": " + firstTrace(string(data))
		}
		dtx.Error = abci.StringError(msg)
		dtx.Log = msg
		dtx.Data = data
		dtx.GasUsed = gasUsed
	}
	return dtx, nil
}

// decodeDeliverTx reads an amino-binary ResponseDeliverTx without the type
// registry: ResponseBase (field 1: Error as Any{1: type_url}, Data 2, Log 4)
// and GasUsed (field 3).
func decodeDeliverTx(b []byte) (typ string, data []byte, log string, gasUsed int64, ok bool) {
	ok = walkFields(b, func(num int, wt int, v []byte, n uint64) bool {
		switch {
		case num == 1 && wt == 2:
			return walkFields(v, func(num int, wt int, v []byte, _ uint64) bool {
				switch {
				case num == 1 && wt == 2:
					return walkFields(v, func(num int, wt int, v []byte, _ uint64) bool {
						if num == 1 && wt == 2 {
							typ = string(v)
						}
						return true
					})
				case num == 2 && wt == 2:
					data = v
				case num == 4 && wt == 2:
					log = string(v)
				}
				return true
			})
		case num == 3 && wt == 0:
			gasUsed = int64(n)
		}
		return true
	})
	return typ, data, log, gasUsed, ok
}

// walkFields calls fn for each protobuf field in b (varint: n set; bytes: v
// set). It returns false on malformed input or if fn does.
func walkFields(b []byte, fn func(num, wireType int, v []byte, n uint64) bool) bool {
	for len(b) > 0 {
		key, k := binary.Uvarint(b)
		if k <= 0 {
			return false
		}
		b = b[k:]
		num, wt := int(key>>3), int(key&7)
		switch wt {
		case 0:
			n, k := binary.Uvarint(b)
			if k <= 0 {
				return false
			}
			b = b[k:]
			if !fn(num, wt, nil, n) {
				return false
			}
		case 1:
			if len(b) < 8 {
				return false
			}
			b = b[8:]
		case 2:
			l, k := binary.Uvarint(b)
			if k <= 0 || l > uint64(len(b)-k) {
				return false
			}
			v := b[k : k+int(l)]
			b = b[k+int(l):]
			if !fn(num, wt, v, 0) {
				return false
			}
		case 5:
			if len(b) < 4 {
				return false
			}
			b = b[4:]
		default:
			return false
		}
	}
	return true
}

// query runs abci_query and returns (Data, Value).
func (s *Signer) query(ctx context.Context, path string, data []byte) ([]byte, []byte, error) {
	var out struct {
		Result struct {
			Response struct {
				ResponseBase struct {
					Error json.RawMessage `json:"Error"`
					Data  []byte          `json:"Data"`
					Log   string          `json:"Log"`
				} `json:"ResponseBase"`
				Value []byte `json:"Value"`
			} `json:"response"`
		} `json:"result"`
	}
	params := map[string]any{"path": path, "data": base64.StdEncoding.EncodeToString(data)}
	if err := s.rpc(ctx, "abci_query", params, &out); err != nil {
		return nil, nil, err
	}
	rb := out.Result.Response.ResponseBase
	if isErr(rb.Error) {
		return nil, nil, fmt.Errorf("signer: query %s: %s", path, firstTrace(rb.Log))
	}
	return rb.Data, out.Result.Response.Value, nil
}

// Query exposes abci_query (Data) for read-only paths such as vm/qfile.
func (s *Signer) Query(ctx context.Context, path string, data []byte) ([]byte, error) {
	d, _, err := s.query(ctx, path, data)
	return d, err
}

type txResponse struct {
	ResponseBase struct {
		Error  json.RawMessage   `json:"Error"`
		Data   []byte            `json:"Data"`
		Events []json.RawMessage `json:"Events"`
		Log    string            `json:"Log"`
	} `json:"ResponseBase"`
	GasUsed string `json:"GasUsed"`
}

type broadcastResult struct {
	Result
	err     error // the tx failed (fee spent unless notSent)
	notSent bool  // rejected at CheckTx: never included
}

func (s *Signer) broadcast(ctx context.Context, tx []byte) (broadcastResult, error) {
	var out struct {
		Result struct {
			CheckTx   txResponse `json:"check_tx"`
			DeliverTx txResponse `json:"deliver_tx"`
			Hash      string     `json:"hash"`
			Height    string     `json:"height"`
		} `json:"result"`
	}
	params := map[string]any{"tx": base64.StdEncoding.EncodeToString(tx)}
	if err := s.rpc(ctx, "broadcast_tx_commit", params, &out); err != nil {
		return broadcastResult{}, err
	}
	r := out.Result
	var br broadcastResult
	if isErr(r.CheckTx.ResponseBase.Error) {
		// Rejected before inclusion: nothing spent.
		br.err = fmt.Errorf("signer: check tx failed: %s", firstTrace(r.CheckTx.ResponseBase.Log))
		br.notSent = true
		return br, nil
	}
	br.Hash = r.Hash
	br.Height, _ = strconv.ParseInt(r.Height, 10, 64)
	br.GasUsed, _ = strconv.ParseInt(r.DeliverTx.GasUsed, 10, 64)
	br.Data = strings.TrimSpace(string(r.DeliverTx.ResponseBase.Data))
	br.Deposit = jsonDeposit(r.DeliverTx.ResponseBase.Events)
	if isErr(r.DeliverTx.ResponseBase.Error) {
		br.err = fmt.Errorf("signer: tx %s failed: %s", r.Hash, firstTrace(r.DeliverTx.ResponseBase.Log))
	}
	return br, nil
}

// jsonDeposit sums fee_delta of StorageDepositEvents in amino-JSON events.
func jsonDeposit(events []json.RawMessage) int64 {
	var n int64
	for _, raw := range events {
		var e struct {
			Type     string `json:"@type"`
			FeeDelta string `json:"fee_delta"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Type != "/tm.StorageDepositEvent" {
			continue
		}
		if c, err := std.ParseCoin(e.FeeDelta); err == nil && c.Denom == "ugnot" {
			n += c.Amount
		}
	}
	return n
}

func (s *Signer) rpc(ctx context.Context, method string, params any, out any) error {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.RPC, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("signer: rpc %s: %w", method, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("signer: rpc %s: %w", method, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("signer: rpc %s: status %d", method, resp.StatusCode)
	}
	var env struct {
		Error *struct {
			Message string `json:"message"`
			Data    string `json:"data"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &env) == nil && env.Error != nil {
		msg := env.Error.Message + " " + env.Error.Data
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("signer: rpc %s: %s", method, strings.TrimSpace(msg))
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("signer: rpc %s: bad json: %w", method, err)
	}
	return nil
}

func isErr(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t != "" && t != "null"
}

// firstTrace keeps the first "Msg Traces" message of a chain log, or the
// first line, max 200 bytes. No stack frames.
func firstTrace(log string) string {
	rest := log
	if i := strings.Index(log, "Msg Traces:"); i >= 0 {
		rest = strings.TrimLeft(log[i+len("Msg Traces:"):], "\n ")
		if j := strings.Index(rest, " - "); j >= 0 && j < strings.IndexByte(rest+"\n", '\n') {
			rest = rest[j+3:]
		}
	}
	if j := strings.IndexByte(rest, '\n'); j >= 0 {
		rest = rest[:j]
	}
	rest = strings.TrimSpace(rest)
	if len(rest) > 200 {
		rest = rest[:200]
	}
	if rest == "" {
		return "unknown error"
	}
	return rest
}

var uint64Re = regexp.MustCompile(`^\((\d+) uint64\)`)

// ParseUint64 reads a call return value such as "(5 uint64)".
func ParseUint64(data string) (uint64, error) {
	m := uint64Re.FindStringSubmatch(strings.TrimSpace(data))
	if m == nil {
		return 0, fmt.Errorf("signer: not a uint64 result: %.40q", data)
	}
	return strconv.ParseUint(m[1], 10, 64)
}
