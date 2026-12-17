// Package chain reads a Gno chain over Tendermint JSON-RPC (abci_query) and
// gnoweb ($help&json). Read-only: nothing here signs or broadcasts.
package chain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/txbuild"
)

// CallTimeout bounds every single call (each attempt).
const CallTimeout = 5 * time.Second

// maxBody caps how much of an upstream response is read.
const maxBody = 4 << 20

// Client talks to one chain: its RPC node, its gnoweb and its Shingle registry.
type Client struct {
	RPC      string // e.g. https://rpc.gno.land
	Gnoweb   string // e.g. https://gno.land
	ChainID  string // e.g. gnoland-1
	Registry string // registry realm path
	HTTP     *http.Client

	feeMu   sync.Mutex
	feeAt   time.Time // when fee was cached
	feeTTL  time.Duration
	fee     txbuild.Fee
	feeLive bool
	now     func() time.Time // test seam; nil = time.Now
}

// ErrRedirect is returned for any upstream redirect: the gateway's HTTP
// clients never follow one.
var ErrRedirect = errors.New("upstream redirect refused")

// NewHTTPClient returns an HTTP client that refuses redirects. Every
// outbound client in the gateway (chain, signer, model) uses one.
func NewHTTPClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRedirect }}
}

var defaultClient = NewHTTPClient()

// ChainError is an error reported by the chain itself (ResponseBase.Error).
// Type is the amino type, e.g. "/vm.InvalidPkgPathError". Msg is the first
// message trace line only; stack traces are never kept.
type ChainError struct {
	Type string
	Msg  string
}

func (e *ChainError) Error() string {
	if e.Msg == "" {
		return "chain error " + e.Type
	}
	return "chain error " + e.Type + ": " + e.Msg
}

// ErrNotFound means gnoweb answered 404 (no such package).
var ErrNotFound = errors.New("not found")

// IsPkgNotFound reports whether err says the package does not exist.
func IsPkgNotFound(err error) bool {
	var ce *ChainError
	return errors.As(err, &ce) && ce.Type == "/vm.InvalidPkgPathError"
}

// IsChainError reports whether err came from the chain (not the network).
func IsChainError(err error) bool {
	var ce *ChainError
	return errors.As(err, &ce)
}

// HelpDoc is gnoweb's `$help&json` view of a package.
type HelpDoc struct {
	PkgPath   string     `json:"pkg_path"`
	ChainID   string     `json:"chain_id"`
	Remote    string     `json:"remote"`
	Functions []HelpFunc `json:"functions"`
}

// HelpFunc is one exported function. Crossing means its first parameter is
// `realm` (a state-changing entry point); gnoweb drops that param from Params.
type HelpFunc struct {
	Type      string      `json:"type"`
	Name      string      `json:"name"`
	Crossing  bool        `json:"crossing"`
	Signature string      `json:"signature"`
	Doc       string      `json:"doc"`
	Params    []HelpParam `json:"params"`
	Results   []HelpParam `json:"results"`
	File      string      `json:"file"`
	Line      int         `json:"line"`
}

// HelpParam is a parameter or result.
type HelpParam struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Doc  string `json:"doc"`
}

// QRender returns Render(path) of pkgPath via vm/qrender.
func (c *Client) QRender(ctx context.Context, pkgPath, path string) (string, error) {
	return c.abciQuery(ctx, "vm/qrender", pkgPath+":"+path)
}

// QEval evaluates expr in pkgPath via vm/qeval; the result is Go-style text
// such as `("draft" string)`.
func (c *Client) QEval(ctx context.Context, pkgPath, expr string) (string, error) {
	return c.abciQuery(ctx, "vm/qeval", pkgPath+"."+expr)
}

// QFile returns a package's file list (newline-separated) when path is the
// package path, or one file's source when it is "<pkg>/<file>" (vm/qfile).
func (c *Client) QFile(ctx context.Context, path string) (string, error) {
	return c.abciQuery(ctx, "vm/qfile", path)
}

// PkgStatus returns a package's status from vm/qpkgmeta_json: "live",
// "inert" (submitted, waiting for approval), "absent", ...
func (c *Client) PkgStatus(ctx context.Context, pkgPath string) (string, error) {
	out, err := c.abciQuery(ctx, "vm/qpkgmeta_json", pkgPath)
	if err != nil {
		return "", err
	}
	var m struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		return "", fmt.Errorf("rpc: bad pkgmeta json: %w", err)
	}
	return m.Status, nil
}

// HelpJSON fetches <Gnoweb>/<pkgPath without gno.land>$help&json.
func (c *Client) HelpJSON(ctx context.Context, pkgPath string) (HelpDoc, error) {
	u := strings.TrimRight(c.Gnoweb, "/") + strings.TrimPrefix(pkgPath, "gno.land") + "$help&json"
	var doc HelpDoc
	body, status, err := c.do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return doc, err
	}
	if status == http.StatusNotFound {
		return doc, ErrNotFound
	}
	if status != http.StatusOK {
		return doc, fmt.Errorf("gnoweb: status %d", status)
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return doc, fmt.Errorf("gnoweb: bad help json: %w", err)
	}
	return doc, nil
}

// Status returns the node's network (chain id) from the RPC `status` method.
func (c *Client) Status(ctx context.Context) (string, error) {
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "status", "params": map[string]any{}}
	b, _ := json.Marshal(req)
	body, status, err := c.do(ctx, http.MethodPost, c.RPC, b)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("rpc: status %d", status)
	}
	var out struct {
		Result struct {
			NodeInfo struct {
				Network string `json:"network"`
			} `json:"node_info"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("rpc: bad status json: %w", err)
	}
	return out.Result.NodeInfo.Network, nil
}

// LatestHeight returns the node's latest block height from the RPC `status`
// method.
func (c *Client) LatestHeight(ctx context.Context) (int64, error) {
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "status", "params": map[string]any{}}
	b, _ := json.Marshal(req)
	body, status, err := c.do(ctx, http.MethodPost, c.RPC, b)
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, fmt.Errorf("rpc: status %d", status)
	}
	var out struct {
		Result struct {
			SyncInfo struct {
				Height string `json:"latest_block_height"`
			} `json:"sync_info"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, fmt.Errorf("rpc: bad status json: %w", err)
	}
	h, err := strconv.ParseInt(out.Result.SyncInfo.Height, 10, 64)
	if err != nil || h <= 0 {
		return 0, fmt.Errorf("rpc: bad latest_block_height %q", out.Result.SyncInfo.Height)
	}
	return h, nil
}

// BlockTime returns the header time of the block at height (RPC `block`).
func (c *Client) BlockTime(ctx context.Context, height int64) (time.Time, error) {
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "block", "params": map[string]any{"height": strconv.FormatInt(height, 10)}}
	b, _ := json.Marshal(req)
	body, status, err := c.do(ctx, http.MethodPost, c.RPC, b)
	if err != nil {
		return time.Time{}, err
	}
	if status != http.StatusOK {
		return time.Time{}, fmt.Errorf("rpc: block status %d", status)
	}
	var out struct {
		Result struct {
			BlockMeta struct {
				Header struct {
					Time time.Time `json:"time"`
				} `json:"header"`
			} `json:"block_meta"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return time.Time{}, fmt.Errorf("rpc: bad block json: %w", err)
	}
	if out.Result.BlockMeta.Header.Time.IsZero() {
		return time.Time{}, fmt.Errorf("rpc: block %d has no time", height)
	}
	return out.Result.BlockMeta.Header.Time, nil
}

func (c *Client) abciQuery(ctx context.Context, path, data string) (string, error) {
	req := map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "abci_query",
		"params": map[string]any{"path": path, "data": base64.StdEncoding.EncodeToString([]byte(data))},
	}
	b, _ := json.Marshal(req)
	body, status, err := c.do(ctx, http.MethodPost, c.RPC, b)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("rpc: status %d", status)
	}
	var out struct {
		Error  json.RawMessage `json:"error"`
		Result struct {
			Response struct {
				ResponseBase struct {
					Error json.RawMessage `json:"Error"`
					Data  string          `json:"Data"`
					Log   string          `json:"Log"`
				} `json:"ResponseBase"`
			} `json:"response"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("rpc: bad json: %w", err)
	}
	if len(out.Error) > 0 && string(out.Error) != "null" {
		return "", errors.New("rpc: json-rpc error")
	}
	rb := out.Result.Response.ResponseBase
	if len(rb.Error) > 0 && string(rb.Error) != "null" {
		var t struct {
			Type string `json:"@type"`
		}
		_ = json.Unmarshal(rb.Error, &t)
		return "", &ChainError{Type: t.Type, Msg: firstTrace(rb.Log)}
	}
	if rb.Data == "" {
		return "", nil
	}
	dec, err := base64.StdEncoding.DecodeString(rb.Data)
	if err != nil {
		return "", fmt.Errorf("rpc: bad base64 data: %w", err)
	}
	return string(dec), nil
}

// firstTrace extracts the message of the first "Msg Traces" line from a
// chain error log, without file paths or stack frames.
func firstTrace(log string) string {
	i := strings.Index(log, "Msg Traces:")
	if i < 0 {
		return ""
	}
	rest := log[i+len("Msg Traces:"):]
	rest = strings.TrimLeft(rest, "\n")
	if j := strings.IndexByte(rest, '\n'); j >= 0 {
		rest = rest[:j]
	}
	if j := strings.Index(rest, " - "); j >= 0 {
		rest = rest[j+3:]
	}
	rest = strings.TrimSpace(rest)
	if len(rest) > 200 {
		rest = rest[:200]
	}
	return rest
}

// do runs one request with a per-attempt timeout and one retry on a network
// error (transport failure or 502/503/504). Chain errors arrive with HTTP
// 200 and are never retried.
func (c *Client) do(ctx context.Context, method, url string, body []byte) ([]byte, int, error) {
	hc := c.HTTP
	if hc == nil {
		hc = defaultClient
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		b, status, err := c.once(ctx, hc, method, url, body)
		if err == nil && status != http.StatusBadGateway && status != http.StatusServiceUnavailable && status != http.StatusGatewayTimeout {
			return b, status, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("upstream status %d", status)
		}
	}
	return nil, 0, lastErr
}

func (c *Client) once(ctx context.Context, hc *http.Client, method, url string, body []byte) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, 0, err
	}
	return b, resp.StatusCode, nil
}

// UnquoteString parses a vm/qeval string result such as `("draft" string)`.
func UnquoteString(res string) (string, error) {
	res = strings.TrimSpace(res)
	if !strings.HasPrefix(res, "(") || !strings.HasSuffix(res, " string)") {
		return "", fmt.Errorf("not a string result: %.40q", res)
	}
	return strconv.Unquote(res[1 : len(res)-len(" string)")])
}
