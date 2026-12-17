package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWriteToolShowsNetworkFee(t *testing.T) {
	for _, c := range []struct {
		gas, fee, gnot, how string
	}{
		{`{"gas":"1000","price":"3ugnot"}`, "60000ugnot", "0.06", "live gas price"},
		{"", "20000ugnot", "0.02", "could not be read"},
	} {
		up := newUpstream(t)
		up.gasJSON = c.gas
		gw, _ := newGateway(t, up)
		cs := connect(t, gw, barkeep)
		for i := 0; i < 2; i++ {
			res, txt := callTool(t, cs, "order", map[string]any{"item": "ale"})
			if res.IsError {
				t.Fatalf("order: %s", txt)
			}
			if !strings.Contains(txt, "Network fee ≈ "+c.gnot+" GNOT ("+c.fee+", 10000000 gas wanted") || !strings.Contains(txt, c.how) {
				t.Errorf("text %q", txt)
			}
			if !strings.Contains(txt, "-gas-fee "+c.fee+" -gas-wanted 10000000 ") {
				t.Errorf("gnokey in text %q", txt)
			}
			b, _ := json.Marshal(res.StructuredContent)
			if !strings.Contains(string(b), `"fee":{"gas_fee":"`+c.fee+`","gas_wanted":"10000000"}`) {
				t.Errorf("tx %s", b)
			}
		}
		_, qs := up.calls()
		n := 0
		for _, q := range qs {
			if q == "auth/gasprice|" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("gasprice read %d times for 2 calls, want 1 (cached)", n)
		}
	}
}
