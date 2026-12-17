package txbuild

import (
	"errors"
	"strings"
	"testing"
)

func TestFeeFromPrice(t *testing.T) {
	for _, c := range []struct {
		gp   GasPrice
		want string
	}{
		{GasPrice{1000, 1}, "20000ugnot"},          // mainnet: 10M × 1/1000 × 2
		{GasPrice{1000, 3}, "60000ugnot"},          // price rises: fee follows
		{GasPrice{3, 1}, "6666667ugnot"},           // 20M/3 rounded up
		{GasPrice{1_000_000_000, 1}, "10000ugnot"}, // tiny price: floor
		{GasPrice{0, 1}, "20000ugnot"},             // unusable: fallback
		{GasPrice{1000, 0}, "20000ugnot"},          // unusable: fallback
		{GasPrice{1, 1 << 62}, "20000ugnot"},       // absurd/overflowing: fallback
	} {
		f := FeeFromPrice(c.gp)
		if f.GasFee != c.want || f.GasWanted != "10000000" {
			t.Errorf("%+v: got %+v, want %s", c.gp, f, c.want)
		}
	}
	if f := FallbackFee(); f.GasFee != "20000ugnot" || f.GasWanted != "10000000" {
		t.Errorf("fallback %+v", f)
	}
}

func TestFeeGNOT(t *testing.T) {
	for ugnot, want := range map[int64]string{20000: "0.02", 10000: "0.01", 1_000_000: "1", 1_234_500: "1.2345", 6666667: "6.666667", 1: "0.000001"} {
		if got := NewFee(1, ugnot).GNOT(); got != want {
			t.Errorf("%d: %s, want %s", ugnot, got, want)
		}
	}
}

func TestFeeInCommandAndTx(t *testing.T) {
	f := FeeFromPrice(GasPrice{1000, 3})
	cmd, err := GnokeyCommandSend(pkg, "Order", nil, "", f, "gnoland-1", "https://rpc.gno.land")
	if err != nil || !strings.Contains(cmd, " -gas-fee 60000ugnot -gas-wanted 10000000 ") {
		t.Fatalf("%s %v", cmd, err)
	}
	tx, err := UnsignedCallSend(pkg, "Order", nil, "", f)
	if err != nil || tx.Fee != f {
		t.Fatalf("%+v %v", tx.Fee, err)
	}
	// The fee is printed unquoted: anything but digits(+ugnot) is refused.
	for _, bad := range []Fee{{"10000000", "1ugnot; rm -rf ~"}, {"1 -broadcast", "1ugnot"}, {"", "1ugnot"}, {"1", ""}, {"0", "1ugnot"}, {"1", "0ugnot"}} {
		if _, err := GnokeyCommandSend(pkg, "F", nil, "", bad, "c", "r"); !errors.Is(err, ErrFee) {
			t.Errorf("cmd fee %+v: %v", bad, err)
		}
		if _, err := UnsignedCallSend(pkg, "F", nil, "", bad); !errors.Is(err, ErrFee) {
			t.Errorf("tx fee %+v: %v", bad, err)
		}
	}
}
