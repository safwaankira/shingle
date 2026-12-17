package txbuild

import (
	"errors"
	"testing"
)

// R2 finding 7: C0/C1 controls and bidi runes are refused in every input.
func TestControlCharsRefused(t *testing.T) {
	bad := []string{"a\x00b", "\x1b[31mred\x1b[0m", "x\bY", "a\tb", "a\x7fb", "a\u0085b", "a\u009bb", "a\u202Eb", "a\u2066b", "a\u200Fb", "a\uFEFFb", "a\u061Cb"}
	const pkg, fn, gnoweb = "gno.land/r/gnoland/wugnot", "Transfer", "https://gno.land"
	for _, v := range bad {
		args := []Arg{{Name: "to", Value: v}}
		if _, err := UnsignedCall(pkg, fn, args); !errors.Is(err, ErrControl) {
			t.Errorf("UnsignedCall arg %q: %v", v, err)
		}
		if _, err := GnokeyCommand(pkg, fn, args, "gnoland-1", "https://rpc.gno.land"); !errors.Is(err, ErrControl) {
			t.Errorf("GnokeyCommand arg %q: %v", v, err)
		}
		if _, err := GnowebLink(gnoweb, pkg, fn, args); !errors.Is(err, ErrControl) {
			t.Errorf("GnowebLink arg %q: %v", v, err)
		}
		ok := []Arg{{Name: "to", Value: "g1x"}}
		if _, err := UnsignedCall(pkg+v, fn, ok); !errors.Is(err, ErrControl) {
			t.Errorf("pkgPath %q: %v", v, err)
		}
		if _, err := GnokeyCommand(pkg, fn+v, ok, "gnoland-1", "https://rpc.gno.land"); !errors.Is(err, ErrControl) {
			t.Errorf("func %q: %v", v, err)
		}
		if _, err := GnokeyCommand(pkg, fn, ok, "gnoland-1"+v, "https://rpc.gno.land"+v); !errors.Is(err, ErrControl) {
			t.Errorf("chain/remote %q: %v", v, err)
		}
		if _, err := GnowebLink(gnoweb+v, pkg, fn, ok); !errors.Is(err, ErrControl) {
			t.Errorf("gnoweb %q: %v", v, err)
		}
		if _, err := UnsignedCall(pkg, fn, []Arg{{Name: "t" + v, Value: "x"}}); !errors.Is(err, ErrControl) {
			t.Errorf("arg name %q: %v", v, err)
		}
	}
}
