package httpapi

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
)

func webServer(t *testing.T) *Server {
	up := upstream(t, false)
	c := &chain.Client{RPC: up.URL, Gnoweb: up.URL, ChainID: "gnoland-1", Registry: reg, HTTP: up.Client()}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	res := cards.New(c)
	res.Log = log
	return &Server{Chain: c, Resolver: res, Log: log, Web: fstest.MapFS{
		"index.html":       {Data: []byte(`<link href="/assets/style.css?v={{v}}"><meta content="{{origin}}/assets/og.png">`)},
		"style.css":        {Data: []byte("body{}")},
		"fonts/x.woff2":    {Data: []byte("wOF2")},
		"screens/skip.png": {Data: []byte("x")},
	}}
}

func TestIndexAndAssets(t *testing.T) {
	s := webServer(t)
	h := s.Handler()
	w := get(h, "/")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index %d %v", w.Code, w.Header())
	}
	body := w.Body.String()
	if strings.Contains(body, "{{") || !strings.Contains(body, "style.css?v="+s.web.version) || !strings.Contains(body, "https://example.com/assets/og.png") {
		t.Fatalf("index not templated: %s", body)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatal("no CSP")
	}
	w = get(h, "/assets/fonts/x.woff2")
	if w.Code != 200 || w.Header().Get("Content-Type") != "font/woff2" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset %d %v", w.Code, w.Header())
	}
	for _, p := range []string{"/assets/index.html", "/assets/../index.html", "/assets/nope.css", "/elsewhere"} {
		// ServeMux may answer a dotted path with a redirect to the cleaned
		// path; anything but a served file is fine.
		if w := get(h, p); w.Code == 200 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestSignRoute(t *testing.T) {
	h := webServer(t).Handler()
	w := get(h, "/sign/gno.land/r/gnoland/wugnot.svg")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if !bytes.HasPrefix(w.Body.Bytes(), []byte("<svg")) || !strings.Contains(w.Body.String(), "data:font/woff2") || !strings.Contains(w.Body.String(), ">UNVERIFIED<") {
		t.Fatal("not a sign with fonts")
	}
	if w := get(h, "/sign/gno.land/r/gnoland/wugnot.svg?fonts=0"); strings.Contains(w.Body.String(), "base64") {
		t.Fatal("fonts=0 still embeds")
	}
	if w := get(h, "/sign/gno.land/r/gnoland/wugnot"); w.Code != 404 {
		t.Fatalf("no .svg: %d", w.Code)
	}
	if w := get(h, "/sign/gno.land/r/nobody/nothere.svg"); w.Code != 404 {
		t.Fatalf("missing realm: %d", w.Code)
	}
}
