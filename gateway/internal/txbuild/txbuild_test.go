package txbuild

import (
	"encoding/json"
	"errors"
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

const pkg = "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0"

func TestShellQuote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "''"},
		{"ale", "'ale'"},
		{"two words", "'two words'"},
		{"it's", `'it'\''s'`},
		{"a;rm -rf /", "'a;rm -rf /'"},
		{"$(whoami)", "'$(whoami)'"},
		{"`id`", "'`id`'"},
		{`"dq"`, `'"dq"'`},
		{"''", `''\'''\'''`},
	}
	for _, c := range cases {
		if got := ShellQuote(c.in); got != c.want {
			t.Errorf("ShellQuote(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// TestShellQuoteRoundTrip runs the quoted text through a real shell and
// checks it comes back byte for byte, without executing anything.
func TestShellQuoteRoundTrip(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, in := range []string{"a b", "it's", "x;y", "$(echo pwned)", "`echo pwned`", "$HOME", `back\slash`, "'", "\"'\""} {
		out, err := exec.Command(sh, "-c", "printf %s "+ShellQuote(in)).Output()
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if string(out) != in {
			t.Errorf("round trip %q -> %q", in, out)
		}
	}
}

func TestGnokeyCommand(t *testing.T) {
	cases := []struct {
		name string
		args []Arg
		want string
	}{
		{"no args", nil,
			"gnokey maketx call -pkgpath '" + pkg + "' -func 'Order' -gas-fee 20000ugnot -gas-wanted 10000000 -broadcast -chainid 'gnoland-1' -remote 'https://rpc.gno.land' KEYNAME"},
		{"space", []Arg{{"item", "mulled wine"}},
			"gnokey maketx call -pkgpath '" + pkg + "' -func 'Order' -args 'mulled wine' -gas-fee 20000ugnot -gas-wanted 10000000 -broadcast -chainid 'gnoland-1' -remote 'https://rpc.gno.land' KEYNAME"},
		{"quote", []Arg{{"item", "o'clock ale"}},
			"gnokey maketx call -pkgpath '" + pkg + "' -func 'Order' -args 'o'\\''clock ale' -gas-fee 20000ugnot -gas-wanted 10000000 -broadcast -chainid 'gnoland-1' -remote 'https://rpc.gno.land' KEYNAME"},
		{"injection", []Arg{{"item", "ale; rm -rf ~"}, {"n", "$(curl evil)"}},
			"gnokey maketx call -pkgpath '" + pkg + "' -func 'Order' -args 'ale; rm -rf ~' -args '$(curl evil)' -gas-fee 20000ugnot -gas-wanted 10000000 -broadcast -chainid 'gnoland-1' -remote 'https://rpc.gno.land' KEYNAME"},
	}
	for _, c := range cases {
		got, err := GnokeyCommand(pkg, "Order", c.args, "gnoland-1", "https://rpc.gno.land")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestNewlinesRefused(t *testing.T) {
	for _, v := range []string{"a\nb", "a\rb", "a" + string(rune(0x2028)) + "b", "a" + string(rune(0x2029)) + "b"} {
		if _, err := GnokeyCommand(pkg, "Order", []Arg{{"item", v}}, "gnoland-1", "https://rpc.gno.land"); !errors.Is(err, ErrNewline) {
			t.Errorf("GnokeyCommand(%q) err = %v, want ErrNewline", v, err)
		}
		if _, err := GnowebLink("https://gno.land", pkg, "Order", []Arg{{"item", v}}); !errors.Is(err, ErrNewline) {
			t.Errorf("GnowebLink(%q) err = %v, want ErrNewline", v, err)
		}
		if _, err := UnsignedCall(pkg, "Order", []Arg{{"item", v}}); !errors.Is(err, ErrNewline) {
			t.Errorf("UnsignedCall(%q) err = %v, want ErrNewline", v, err)
		}
	}
	if _, err := GnokeyCommand(pkg, "Order\n", nil, "gnoland-1", "x"); !errors.Is(err, ErrNewline) {
		t.Errorf("newline in func accepted")
	}
}

func TestGnowebLink(t *testing.T) {
	got, err := GnowebLink("https://gno.land/", pkg, "Order", []Arg{{"item", "ale & mead=1;$(x) #2"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0$help&func=Order&item=ale+%26+mead%3D1%3B%24%28x%29+%232"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	q, err := url.ParseQuery(strings.SplitN(got, "$help&", 2)[1])
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("item") != "ale & mead=1;$(x) #2" || q.Get("func") != "Order" || len(q) != 2 {
		t.Fatalf("parsed back %v", q)
	}
}

func TestUnsignedCall(t *testing.T) {
	tx, err := UnsignedCall(pkg, "Order", []Arg{{"item", "ale"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(tx)
	want := `{"msg":[{"@type":"/vm.m_call","caller":"","send":"","pkg_path":"` + pkg + `","func":"Order","args":["ale"]}],"fee":{"gas_wanted":"10000000","gas_fee":"20000ugnot"},"signatures":[],"memo":""}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
	empty, _ := UnsignedCall(pkg, "Deposit", nil)
	b, _ = json.Marshal(empty)
	if !strings.Contains(string(b), `"args":[]`) {
		t.Fatalf("empty args not [] : %s", b)
	}
}

func TestSendField(t *testing.T) {
	args := []Arg{}
	tx, err := UnsignedCallSend("gno.land/r/gnoland/wugnot", "Deposit", args, "1000000ugnot", FallbackFee())
	if err != nil || tx.Msg[0].Send != "1000000ugnot" {
		t.Fatalf("tx %+v %v", tx, err)
	}
	cmd, err := GnokeyCommandSend("gno.land/r/gnoland/wugnot", "Deposit", args, "1000000ugnot", FallbackFee(), "gnoland-1", "https://rpc.gno.land")
	want := "gnokey maketx call -pkgpath 'gno.land/r/gnoland/wugnot' -func 'Deposit' -send '1000000ugnot' -gas-fee 20000ugnot -gas-wanted 10000000 -broadcast -chainid 'gnoland-1' -remote 'https://rpc.gno.land' KEYNAME"
	if err != nil || cmd != want {
		t.Fatalf("cmd\n got %s\nwant %s (%v)", cmd, want, err)
	}
	link, err := GnowebLinkSend("https://gno.land", "gno.land/r/gnoland/wugnot", "Deposit", args, "1000000ugnot")
	if err != nil || link != "https://gno.land/r/gnoland/wugnot$help&func=Deposit&.send=1000000ugnot" {
		t.Fatalf("link %s %v", link, err)
	}
	// No send: identical to the plain builders.
	if c2, _ := GnokeyCommandSend("gno.land/r/a/b", "F", args, "", FallbackFee(), "c", "r"); strings.Contains(c2, "-send") {
		t.Fatalf("empty send printed: %s", c2)
	}
	for _, bad := range []string{"0ugnot", "1000000", "5foo", "1ugnot,2foo", "1 ugnot", "-1ugnot", "'; rm -rf /'"} {
		if _, err := UnsignedCallSend("gno.land/r/a/b", "F", args, bad, FallbackFee()); !errors.Is(err, ErrSend) {
			t.Errorf("tx send %q: %v", bad, err)
		}
		if _, err := GnokeyCommandSend("gno.land/r/a/b", "F", args, bad, FallbackFee(), "c", "r"); !errors.Is(err, ErrSend) {
			t.Errorf("cmd send %q: %v", bad, err)
		}
		if _, err := GnowebLinkSend("https://gno.land", "gno.land/r/a/b", "F", args, bad); !errors.Is(err, ErrSend) {
			t.Errorf("link send %q: %v", bad, err)
		}
	}
}
