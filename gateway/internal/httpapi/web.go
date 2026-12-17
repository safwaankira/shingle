package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/safwaankira/shingle/gateway/internal/sign"
)

// signs caches rendered SVGs per realm, trust and font mode for sign.TTL.
var signs = &sign.Cache{}

// webAssets loads the install page once: index.html (templated with the
// asset version and the request origin) and the hashed asset version.
type webAssets struct {
	fs      fs.FS
	index   string
	version string
}

func newWebAssets(fsys fs.FS) (*webAssets, error) {
	idx, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(fsys, p)
			h.Write([]byte(p))
			h.Write(b)
		}
		return nil
	})
	return &webAssets{fs: fsys, index: string(idx), version: hex.EncodeToString(h.Sum(nil))[:12]}, nil
}

// origin is the page's own origin (https unless the request says otherwise).
func origin(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (strings.HasPrefix(r.Host, "localhost") || strings.HasPrefix(r.Host, "127.0.0.1")) {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func (s *Server) getIndex(w http.ResponseWriter, r *http.Request) {
	page := strings.NewReplacer("{{v}}", s.web.version, "{{origin}}", html.EscapeString(origin(r))).Replace(s.web.index)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write([]byte(page))
}

// getAsset serves files under web/ (except index.html) with a year-long
// immutable cache: the page links them with ?v=<content hash>.
func (s *Server) getAsset(w http.ResponseWriter, r *http.Request) {
	p := path.Clean(r.PathValue("file"))
	if p == "index.html" || strings.HasPrefix(p, "..") || strings.HasPrefix(p, "/") {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	b, err := fs.ReadFile(s.web.fs, p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	ct := mime.TypeByExtension(path.Ext(p))
	switch path.Ext(p) {
	case ".woff2":
		ct = "font/woff2"
	case ".svg":
		ct = "image/svg+xml"
	case ".txt":
		ct = "text/plain; charset=utf-8"
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// getSign serves GET /sign/{realm}.svg. ?fonts=0 leaves the fonts out (the
// install page inlines the SVG and has its own fonts).
func (s *Server) getSign(w http.ResponseWriter, r *http.Request) {
	realm, ok := strings.CutSuffix(r.PathValue("realm"), ".svg")
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	c, ok := s.resolve(w, r, realm)
	if !ok {
		return
	}
	embed := r.URL.Query().Get("fonts") != "0"
	key := realm + "|" + c.Trust + "|" + map[bool]string{true: "f", false: "n"}[embed]
	svg, hit := signs.Get(key)
	if !hit {
		sg, err := sign.FromCard(c.JSON, realm, c.Trust)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "card unusable")
			return
		}
		svg = sign.Render(sg, sign.Options{EmbedFonts: embed})
		signs.Put(key, svg)
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "public, max-age=60")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:")
	h.Set("X-Content-Type-Options", "nosniff")
	cors(w)
	_, _ = w.Write([]byte(svg))
}
