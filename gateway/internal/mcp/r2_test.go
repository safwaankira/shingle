package mcp

import (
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
