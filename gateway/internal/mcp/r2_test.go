package mcp

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

// R2 finding 6: read results are labelled untrusted and stripped/escaped.
func TestReadOutputSanitised(t *testing.T) {
	up := newUpstream(t)
	gw, _ := newGateway(t, up)
	cs := connect(t, gw, wugnot)
	_, txt := callTool(t, cs, "render", map[string]any{"path": "evil"})
	if !strings.HasPrefix(txt, untrustedOutput) {
		t.Fatalf("no untrusted prefix: %q", txt)
	}
	body := strings.TrimPrefix(txt, untrustedOutput)
	if body != "# t\n&lt;img src=x&gt;ok\tend" {
		t.Fatalf("body %q", body)
	}
}

// R2 finding 9: tool annotations, and an output schema on write tools.
func TestToolAnnotations(t *testing.T) {
	up := newUpstream(t)
	gw, _ := newGateway(t, up)
	tools := listTools(t, connect(t, gw, wugnot))
	read, write := tools["balance_of"], tools["transfer"]
	if read == nil || write == nil {
		t.Fatalf("tools %v", names(tools))
	}
	if read.Annotations == nil || !read.Annotations.ReadOnlyHint {
		t.Fatalf("read annotations %+v", read.Annotations)
	}
	a := write.Annotations
	if a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
		t.Fatalf("write annotations %+v", a)
	}
	if write.OutputSchema == nil {
		t.Fatal("write tool has no output schema")
	}
	res, _ := callTool(t, connect(t, gw, wugnot), "transfer", map[string]any{"to": "g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9", "amount": 5})
	if res.IsError || res.StructuredContent == nil {
		t.Fatalf("write call %+v", res)
	}
}

// R2 finding 9: CORS preflight on the MCP endpoint.
func TestMCPPreflight(t *testing.T) {
	up := newUpstream(t)
	gw, _ := newGateway(t, up)
	req, _ := http.NewRequest(http.MethodOptions, gw.URL+"/mcp/"+wugnot, nil)
	req.Header.Set("Origin", "https://example.org")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Mcp-Session-Id") ||
		!strings.Contains(resp.Header.Get("Access-Control-Allow-Methods"), "POST") {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
}

// R2 finding 10: a chunked body over 64 KB is a 413.
func TestMCPChunkedOversizeIs413(t *testing.T) {
	up := newUpstream(t)
	gw, _ := newGateway(t, up)
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"x":"`))
		pw.Write(bytes.Repeat([]byte("a"), MaxBody+10))
		pw.Write([]byte(`"}}`))
		pw.Close()
	}()
	req, _ := http.NewRequest(http.MethodPost, gw.URL+"/mcp/"+wugnot, pr)
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
