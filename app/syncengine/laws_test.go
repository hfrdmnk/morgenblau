package syncengine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var runDoneWriters = map[string]bool{
	"Engine.finishSync": true,
	"finishFetch":       true,
	"finishMove":        true,
}

func TestAReaderSyncReachesDoneOnlyThroughFinishSync(t *testing.T) {
	seen := map[string]bool{}
	for path, file := range parseGoSources(t, "..") {
		eachDecl(file, func(name string, decl ast.Node) {
			ast.Inspect(decl, func(n ast.Node) bool {
				if !marksRunDone(n) {
					return true
				}
				seen[name] = true
				if !runDoneWriters[name] {
					t.Errorf("%s: %s marks a sync run done outside finishSync; only finishSync checks that every reconcile pass committed (law 2)", path, name)
				}
				return true
			})
		})
	}
	if !seen["Engine.finishSync"] {
		t.Error("keep sync_user completion in Engine.finishSync: done must prove every reconciliation pass committed (law 2)")
	}
}

func marksRunDone(n ast.Node) bool {
	kv, ok := n.(*ast.KeyValueExpr)
	if !ok {
		return false
	}
	switch v := kv.Value.(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "SyncRunDone"
	case *ast.BasicLit:
		value, err := strconv.Unquote(v.Value)
		key, isLit := kv.Key.(*ast.BasicLit)
		return err == nil && value == "done" && isLit && key.Value == `"status"`
	}
	return false
}

func TestCommitProofIsMintedOnlyByReconcileCollection(t *testing.T) {
	minted := false
	for path, file := range parseGoSources(t, ".") {
		eachDecl(file, func(name string, decl ast.Node) {
			ast.Inspect(decl, func(n ast.Node) bool {
				if !constructsCommitted(n) {
					return true
				}
				if name != "reconcileCollection" {
					t.Errorf("%s: %s constructs a commit proof; only reconcileCollection may, after its transaction commits, or done stops meaning caught up (law 2)", path, name)
					return true
				}
				minted = true
				return true
			})
		})
	}
	if !minted {
		t.Error("mint the commit proof in reconcileCollection after commit: without that proof, done cannot certify a caught-up index (law 2)")
	}
}

var recordWrites = map[string]bool{
	"CreateRecord": true, "CreateRecordIfCommit": true, "PutRecord": true, "PutRecordIfCID": true, "ApplyWrites": true, "ApplyWritesIfCommit": true,
}

var syncRecordWriters = map[string]string{
	"Engine.upgradeToHTTPS":                "move an http feed URL to https",
	"Engine.dropUnfollowedRecommendations": "drop sources the reader no longer follows from their recommendations",
}

func TestTheSyncWritesRecordsOnlyForHTTPSAndUnfollowedRecommendations(t *testing.T) {
	writers := map[string]bool{}
	for path, file := range parseGoSources(t, ".") {
		eachDecl(file, func(name string, decl ast.Node) {
			ast.Inspect(decl, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !recordWrites[sel.Sel.Name] {
					return true
				}
				if _, allowed := syncRecordWriters[name]; !allowed {
					t.Errorf("%s: %s writes a record with %s; the sync mirrors the PDS and writes a record only to move an http feed URL to https or to drop unfollowed recommendations (law 1)", path, name, sel.Sel.Name)
				}
				writers[name] = true
				return true
			})
		})
	}
	for name, purpose := range syncRecordWriters {
		if !writers[name] {
			t.Errorf("keep the write that exists to %s in %s so this law still has its subject (law 1)", purpose, name)
		}
	}
}

var listingGuardFields = []string{"snapshotAt", "baseline", "changedSinceSnapshot", "updatedAtOf"}

func TestEveryReconcilePassCarriesTheListingGuard(t *testing.T) {
	passes := 0
	fset := token.NewFileSet()
	for path, file := range parseGoSourcesWith(t, fset, ".") {
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || !isReconcilePassType(lit.Type) {
				return true
			}
			passes++
			set := map[string]bool{}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, _ := kv.Key.(*ast.Ident)
				value, isIdent := kv.Value.(*ast.Ident)
				if key != nil && (!isIdent || value.Name != "nil") {
					set[key.Name] = true
				}
			}
			for _, field := range listingGuardFields {
				if !set[field] {
					t.Errorf("%s:%d: reconcile pass omits %s; without the listing guard a stale PDS listing erases newer mirror writes (law 2)", path, fset.Position(lit.Pos()).Line, field)
				}
			}
			return true
		})
	}
	if passes < 3 {
		t.Errorf("found %d reconcilePass literals, want the rss, standardfeed and saves passes; restore pass discovery so law 2 protects newer mirror writes", passes)
	}
}

func isReconcilePassType(expr ast.Expr) bool {
	if index, ok := expr.(*ast.IndexExpr); ok {
		expr = index.X
	}
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "reconcilePass"
}

func constructsCommitted(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.CompositeLit:
		return isCommittedType(n.Type)
	case *ast.CallExpr:
		if ident, ok := n.Fun.(*ast.Ident); ok && ident.Name == "new" && len(n.Args) == 1 {
			return isCommittedType(n.Args[0])
		}
		return isCommittedType(n.Fun)
	case *ast.ValueSpec:
		return isCommittedType(n.Type)
	}
	return false
}

func isCommittedType(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "committed"
	case *ast.IndexExpr:
		return isCommittedType(e.X)
	case *ast.IndexListExpr:
		return isCommittedType(e.X)
	case *ast.ParenExpr:
		return isCommittedType(e.X)
	}
	return false
}

func eachDecl(file *ast.File, visit func(name string, decl ast.Node)) {
	for _, decl := range file.Decls {
		name := "package scope"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			name = funcName(fn)
		}
		visit(name, decl)
	}
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	if index, ok := recv.(*ast.IndexExpr); ok {
		recv = index.X
	}
	if ident, ok := recv.(*ast.Ident); ok {
		return ident.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func parseGoSources(t *testing.T, dir string) map[string]*ast.File {
	return parseGoSourcesWith(t, token.NewFileSet(), dir)
}

func parseGoSourcesWith(t *testing.T, fset *token.FileSet, dir string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		files[path] = file
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
