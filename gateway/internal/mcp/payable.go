package mcp

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync"
	"time"
)

// Payable detection: a realm function is payable when it (or a package-level
// function it calls, transitively) reads the coins sent with the tx through
// OriginSend (unsafe.OriginSend, std.OriginSend) or the older GetOrigSend.
// Write tools for payable functions take an optional `send` argument. When
// the realm's source can't be read or parsed, every write tool offers it.

// Source limits for one realm.
const (
	maxSourceFiles = 64
	maxSourceBytes = 1 << 20
	payableTTL     = 10 * time.Minute
	payableFailTTL = time.Minute
	payableMax     = 500
	sourceTimeout  = 4 * time.Second
)

var sendReaders = map[string]bool{"OriginSend": true, "GetOrigSend": true}

// PayableFuncs parses Gno source files (name → source) and returns the set
// of top-level functions that read the sent coins. ok is false when any file
// fails to parse.
func PayableFuncs(files map[string]string) (fns map[string]bool, ok bool) {
	fset := token.NewFileSet()
	direct := map[string]bool{}
	calls := map[string]map[string]bool{}
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, false
		}
		for _, d := range f.Decls {
			fd, isFn := d.(*ast.FuncDecl)
			if !isFn || fd.Body == nil || fd.Recv != nil {
				continue
			}
			fn := fd.Name.Name
			if calls[fn] == nil {
				calls[fn] = map[string]bool{}
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					if sendReaders[x.Sel.Name] {
						direct[fn] = true
					}
				case *ast.CallExpr:
					if id, isID := x.Fun.(*ast.Ident); isID {
						calls[fn][id.Name] = true
					}
				}
				return true
			})
		}
	}
	// Propagate through same-package calls until nothing changes.
	for changed := true; changed; {
		changed = false
		for fn, callees := range calls {
			if direct[fn] {
				continue
			}
			for c := range callees {
				if direct[c] {
					direct[fn] = true
					changed = true
					break
				}
			}
		}
	}
	return direct, true
}

// SourceReader reads vm/qfile (chain.Client).
type SourceReader interface {
	QFile(ctx context.Context, path string) (string, error)
}

// PayableIndex caches payable-function sets per realm.
type PayableIndex struct {
	Source SourceReader
	Now    func() time.Time

	mu sync.Mutex
	m  map[string]payEntry
}

type payEntry struct {
	fns     map[string]bool
	known   bool
	expires time.Time
}

func (p *PayableIndex) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Lookup returns realm's payable functions; known is false when the source
// couldn't be read or parsed. A nil index knows nothing.
func (p *PayableIndex) Lookup(ctx context.Context, realm string) (fns map[string]bool, known bool) {
	if p == nil || p.Source == nil {
		return nil, false
	}
	p.mu.Lock()
	if e, ok := p.m[realm]; ok && p.now().Before(e.expires) {
		p.mu.Unlock()
		return e.fns, e.known
	}
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	fns, known = p.fetch(ctx, realm)
	ttl := payableTTL
	if !known {
		ttl = payableFailTTL
	}
	p.mu.Lock()
	if p.m == nil || len(p.m) >= payableMax {
		p.m = map[string]payEntry{}
	}
	p.m[realm] = payEntry{fns: fns, known: known, expires: p.now().Add(ttl)}
	p.mu.Unlock()
	return fns, known
}

func (p *PayableIndex) fetch(ctx context.Context, realm string) (map[string]bool, bool) {
	list, err := p.Source.QFile(ctx, realm)
	if err != nil {
		return nil, false
	}
	files := map[string]string{}
	left := maxSourceBytes
	for _, name := range strings.Split(list, "\n") {
		name = strings.TrimSpace(name)
		if !strings.HasSuffix(name, ".gno") || strings.HasSuffix(name, "_test.gno") ||
			strings.HasSuffix(name, "_filetest.gno") || strings.Contains(name, "/") {
			continue
		}
		if len(files) >= maxSourceFiles {
			return nil, false
		}
		src, err := p.Source.QFile(ctx, realm+"/"+name)
		if err != nil {
			return nil, false
		}
		if left -= len(src); left < 0 {
			return nil, false
		}
		files[name] = src
	}
	if len(files) == 0 {
		return nil, false
	}
	return PayableFuncs(files)
}

// AttachSend looks up realm's payable functions (only when tools has a user
// write tool) and applies them.
func AttachSend(ctx context.Context, idx *PayableIndex, realm string, tools []Tool) {
	for _, t := range tools {
		if t.Kind == "write" && !t.Operator {
			fns, known := idx.Lookup(ctx, realm)
			ApplySend(tools, fns, known)
			return
		}
	}
}

// ApplySend marks which write tools take a `send` argument: the payable
// ones when known, else every user write tool. A tool with its own param
// named "send" never gets one.
func ApplySend(tools []Tool, fns map[string]bool, known bool) {
	for i := range tools {
		t := &tools[i]
		if t.Kind != "write" || t.Operator || t.hasParam(sendArg) {
			continue
		}
		if known && !fns[t.Function] {
			continue
		}
		t.Send = true
		t.Payable = known
	}
}

func (t Tool) hasParam(name string) bool {
	for _, p := range t.Params {
		if p.Name == name {
			return true
		}
	}
	return false
}
