package transcripts

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	transcriptTable = "video_transcripts"
	transcriptModel = "VideoTranscript"
	readerPackage   = "handlers/transcripts"
	cutoverDrop     = "cutover/archive.go"
)

var queryFreeDB = []string{"IsNotFound"}

func TestVideoTranscriptsStayInTheirOwnQueries(t *testing.T) {
	seen := false
	eachGoFile(t, ".", func(path string, file *ast.File) {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, model := modelCall(call.Fun)
			if selector == nil {
				return true
			}
			switch pkg := selector.X.(*ast.Ident).Name; {
			case pkg == "db" && !slices.Contains(queryFreeDB, selector.Sel.Name):
				t.Errorf("%s calls db.%s; the transcript handler reaches %s only through models.%s, so no query of it can join a digest, feed or export (law 4)", path, selector.Sel.Name, transcriptTable, transcriptModel)
			case pkg == "model":
				if model != transcriptModel {
					t.Errorf("%s calls model.%s on %s; the transcript handler's own queries touch only %s (law 4)", path, selector.Sel.Name, model, transcriptTable)
				}
				seen = true
			}
			return true
		})
	})
	if !seen {
		t.Fatal("the transcript handler runs no model query on video_transcripts; the check is no longer looking at the transcript queries")
	}
}

func TestVideoTranscriptsReachOnlyTheReaderEndpoint(t *testing.T) {
	table := regexp.MustCompile(`\b` + transcriptTable + `\b`)
	eachGoFile(t, filepath.Join("..", ".."), func(path string, file *ast.File) {
		dir := filepath.ToSlash(filepath.Dir(path))
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.BasicLit:
				if n.Kind == token.STRING && table.MatchString(n.Value) && dir != "database/migrations" && path != cutoverDrop {
					t.Errorf("%s names %s; only %s reads or writes transcripts, through models.%s, so caption text never reaches the PDS, a digest, a feed or an export (law 4)", path, transcriptTable, readerPackage, transcriptModel)
				}
			case *ast.SelectorExpr:
				if pkg, ok := n.X.(*ast.Ident); ok && pkg.Name == "models" && n.Sel.Name == transcriptModel && dir != readerPackage {
					t.Errorf("%s uses models.%s; only %s may read or write transcripts, so caption text never reaches the PDS, a digest, a feed or an export (law 4)", path, transcriptModel, readerPackage)
				}
			}
			return true
		})
	})
}

func modelCall(fun ast.Expr) (*ast.SelectorExpr, string) {
	var typeArg ast.Expr
	switch generic := fun.(type) {
	case *ast.IndexExpr:
		fun, typeArg = generic.X, generic.Index
	case *ast.IndexListExpr:
		fun, typeArg = generic.X, generic.Indices[0]
	}
	selector, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return nil, ""
	}
	if _, ok := selector.X.(*ast.Ident); !ok {
		return nil, ""
	}
	if arg, ok := typeArg.(*ast.SelectorExpr); ok {
		return selector, arg.Sel.Name
	}
	return selector, ""
}

func eachGoFile(t *testing.T, root string, visit func(path string, file *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			if rel == "node_modules" || strings.HasPrefix(entry.Name(), ".") && rel != "." {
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
		visit(filepath.ToSlash(rel), file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
