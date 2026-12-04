package pds

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var readingIndexSQLWrite = regexp.MustCompile(`(?is)\b(insert\s+into|update|delete\s+from)\s+(subscriptions|saves)\b`)

var builderWrites = map[string]bool{
	"Insert": true, "InsertGetID": true, "InsertOrIgnore": true, "Update": true,
	"Upsert": true, "UpsertSet": true, "Delete": true, "Increment": true, "Decrement": true,
}

var ownWritesOutsideRequests = map[string]bool{
	"syncengine":   true,
	"cutover":      true,
	"database":     true,
	"tests":        true,
	"node_modules": true,
}

type readingIndexFunc struct {
	pkg, name, pos string
	exported       bool
	writes         []token.Pos
	calls          map[string][]token.Pos
	mirrors        [][2]token.Pos
}

func TestReadingIndexWritesRunOnlyAsCommitThenMirrorMirrors(t *testing.T) {
	fset := token.NewFileSet()
	funcs := map[string]*readingIndexFunc{}
	valueUses := map[string][]string{}
	root := ".."
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (ownWritesOutsideRequests[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		pkg := filepath.Dir(path)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			f := &readingIndexFunc{pkg: pkg, name: fn.Name.Name, pos: fset.Position(fn.Pos()).String(), exported: fn.Name.IsExported(), calls: map[string][]token.Pos{}}
			funcs[pkg+"."+fn.Name.Name] = f
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BasicLit:
					if n.Kind == token.STRING {
						if s, err := strconv.Unquote(n.Value); err == nil && readingIndexSQLWrite.MatchString(s) {
							f.writes = append(f.writes, n.Pos())
						}
					}
				case *ast.CallExpr:
					if mirror := commitThenMirrorMirror(n); mirror != nil {
						f.mirrors = append(f.mirrors, [2]token.Pos{mirror.Pos(), mirror.End()})
					}
					if sel, ok := n.Fun.(*ast.SelectorExpr); ok && builderWrites[sel.Sel.Name] && readsReadingIndexTable(sel.X) {
						f.writes = append(f.writes, n.Pos())
					}
					switch fun := n.Fun.(type) {
					case *ast.Ident:
						f.calls[fun.Name] = append(f.calls[fun.Name], n.Pos())
					case *ast.SelectorExpr:
						if !fun.Sel.IsExported() {
							f.calls[fun.Sel.Name] = append(f.calls[fun.Sel.Name], n.Pos())
						}
					}
					for _, arg := range n.Args {
						if id, ok := arg.(*ast.Ident); ok {
							valueUses[pkg+"."+id.Name] = append(valueUses[pkg+"."+id.Name], fset.Position(id.Pos()).String())
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	tainted := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for key, f := range funcs {
			if tainted[key] {
				continue
			}
			uncovered := func(pos token.Pos) bool {
				for _, m := range f.mirrors {
					if pos >= m[0] && pos < m[1] {
						return false
					}
				}
				return true
			}
			hit := false
			for _, pos := range f.writes {
				hit = hit || uncovered(pos)
			}
			for name, sites := range f.calls {
				if !tainted[f.pkg+"."+name] {
					continue
				}
				for _, pos := range sites {
					hit = hit || uncovered(pos)
				}
			}
			if hit {
				tainted[key], changed = true, true
			}
		}
	}

	called := map[string]bool{}
	for _, f := range funcs {
		for name := range f.calls {
			called[f.pkg+"."+name] = true
		}
	}
	for key := range tainted {
		f := funcs[key]
		switch {
		case f.exported:
			t.Errorf("%s (%s) writes subscriptions or saves outside a pds.CommitThenMirror mirror; the reading index may only mirror a committed PDS write (law 1)", f.name, f.pos)
		case len(valueUses[key]) > 0:
			t.Errorf("%s (%s) writes subscriptions or saves and is passed as a value at %v; call it from a pds.CommitThenMirror mirror instead (law 1)", f.name, f.pos, valueUses[key])
		case !called[key]:
			t.Errorf("%s (%s) writes subscriptions or saves outside a pds.CommitThenMirror mirror (law 1)", f.name, f.pos)
		}
	}
}

func commitThenMirrorMirror(call *ast.CallExpr) *ast.FuncLit {
	var name string
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := fun.X.(*ast.Ident); ok && pkg.Name == "pds" {
			name = fun.Sel.Name
		}
	case *ast.IndexExpr:
		if sel, ok := fun.X.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "pds" {
				name = sel.Sel.Name
			}
		}
	}
	if name != "CommitThenMirror" || len(call.Args) == 0 {
		return nil
	}
	mirror, _ := call.Args[len(call.Args)-1].(*ast.FuncLit)
	return mirror
}

func readsReadingIndexTable(expr ast.Expr) bool {
	for expr != nil {
		switch e := expr.(type) {
		case *ast.CallExpr:
			if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Table" && len(e.Args) > 0 {
				if lit, ok := e.Args[0].(*ast.BasicLit); ok && (lit.Value == `"subscriptions"` || lit.Value == `"saves"`) {
					return true
				}
			}
			expr = e.Fun
		case *ast.IndexExpr:
			if sel, ok := e.Index.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Subscription" || sel.Sel.Name == "Save") {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "models" {
					return true
				}
			}
			expr = e.X
		case *ast.SelectorExpr:
			expr = e.X
		default:
			return false
		}
	}
	return false
}
