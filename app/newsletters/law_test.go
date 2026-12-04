package newsletters

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var unscopedNewsletterQueries = map[string]string{
	"recipientFor":         "finds the owner of an inbound address by its local part; the address is what identifies the owner, and only the user ID leaves the function",
	"SweepReceipts":        "the scheduled sweep looks across owners for stuck receipts, reads only their IDs and owners, and hands each to a job that works within that owner",
	"globalStorageBytes":   "the global storage quota sums sizes across owners and reads no content",
	"ActiveSourcesByOwner": "admin usage counts active sources per owner and reads no content",
	"archiveRows":          "the one-time cutover reads app/'s SQLite archive across owners; every row it returns is written back only through insertOwned under the user ID of the DID that owned it",
}

var ownerScopes = []string{"owned", "sameOwner", "joinSameOwner", "leftJoinSameOwner", "insertOwned"}

var joins = []string{"Join", "JoinOn", "LeftJoin", "LeftJoinOn", "RightJoin", "RightJoinOn", "CrossJoin", "JoinSub", "LeftJoinSub", "Union", "UnionAll"}

var queryFreeDB = []string{"NewJSON", "Raw", "IsNotFound", "Transaction"}

var privateTables = regexp.MustCompile(`^(newsletter_(addresses|sources|receipts|messages|inline_assets|saves)|entry_opens)( as \w+)?$`)

func TestNewsletterQueriesAreScopedByOwner(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			if spec.Path.Value == `"go.laravel.com/model"` {
				t.Errorf("%s imports go.laravel.com/model; model queries are not scoped by owner, so newsletter code queries through owned() and its siblings in scope.go (law 3)", path)
			}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				where := fset.Position(call.Pos()).String() + " in " + fn.Name.Name
				switch callee := uninstantiated(call.Fun).(type) {
				case *ast.SelectorExpr:
					if pkg, ok := callee.X.(*ast.Ident); ok && pkg.Name == "db" && !slices.Contains(queryFreeDB, callee.Sel.Name) {
						if path == "scope.go" {
							return true
						}
						if _, allowed := unscopedNewsletterQueries[fn.Name.Name]; allowed {
							used[fn.Name.Name] = true
							return true
						}
						t.Errorf("%s: db.%s starts a query without the owner; use owned(), sameOwner() or insertOwned() from scope.go, or add the function to unscopedNewsletterQueries with the reason it may read across owners (law 3)", where, callee.Sel.Name)
					}
					if pkg, ok := callee.X.(*ast.Ident); ok && pkg.Name == "strings" {
						return true
					}
					if slices.Contains(joins, callee.Sel.Name) && path != "scope.go" {
						t.Errorf("%s: %s joins without binding the joined table to the same owner; use joinSameOwner or leftJoinSameOwner (law 3)", where, callee.Sel.Name)
					}
				case *ast.Ident:
					if slices.Contains(ownerScopes, callee.Name) {
						arg := 0
						if callee.Name == "joinSameOwner" || callee.Name == "leftJoinSameOwner" || callee.Name == "insertOwned" {
							arg = 1
						}
						if !privateTable(call.Args[arg]) {
							t.Errorf("%s: %s reaches a table other than the newsletter tables and entry_opens, the one table newsletter data shares (law 3)", where, callee.Name)
						}
					}
				}
				return true
			})
		}
	}
	for name := range unscopedNewsletterQueries {
		if !used[name] {
			t.Errorf("unscopedNewsletterQueries lists %s, which no longer runs an unscoped query; remove it so the exception cannot be reused", name)
		}
	}
}

func uninstantiated(expr ast.Expr) ast.Expr {
	switch generic := expr.(type) {
	case *ast.IndexExpr:
		return generic.X
	case *ast.IndexListExpr:
		return generic.X
	}
	return expr
}

func privateTable(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	table, err := strconv.Unquote(literal.Value)
	return err == nil && privateTables.MatchString(table)
}

func TestNewsletterPackageCannotReachPDSOrSharedFeedTables(t *testing.T) {
	for _, dep := range goList(t, ".", "-deps", "-f", "{{.ImportPath}}") {
		if strings.HasPrefix(dep, "app/") && dep != "app/newsletters" {
			t.Errorf("app/newsletters depends on %s; newsletter code reaches only its own tables, never the PDS, sync or the shared feed tables (law 3)", dep)
		}
		if strings.HasPrefix(dep, "github.com/bluesky-social/indigo") {
			t.Errorf("app/newsletters depends on atproto package %s; newsletter data never enters the PDS (law 3)", dep)
		}
	}
}

var newsletterImporters = regexp.MustCompile(`^app/(handlers/\w+|routes|services|listeners|jobs|commands|readers|tests(/.*)?)$`)

func TestOnlyHandlersAndWiringImportNewsletters(t *testing.T) {
	for _, line := range goList(t, "..", "-f", "{{.ImportPath}}{{range .Imports}} {{.}}{{end}}", "./...") {
		fields := strings.Fields(line)
		if len(fields) == 0 || !slices.Contains(fields[1:], "app/newsletters") {
			continue
		}
		if !newsletterImporters.MatchString(fields[0]) {
			t.Errorf("%s imports app/newsletters; only handlers and the app's wiring may hold newsletter values, so nothing else can hand them to the PDS or a shared table (law 3)", fields[0])
		}
		if slices.Contains(fields[1:], "app/pds") || slices.Contains(fields[1:], "app/atprepo") {
			t.Errorf("%s imports app/newsletters and a PDS writer; newsletter data never enters the PDS (law 3)", fields[0])
		}
	}
}

var newsletterTableName = regexp.MustCompile(`"[^"]*\bnewsletter_(addresses|sources|receipts|messages|inline_assets|saves)\b[^"]*"|models\.Newsletter\w+`)

func TestNewsletterTablesAreReachedOnlyThroughTheNewslettersPackage(t *testing.T) {
	allowed := []string{"newsletters", "models", "database"}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("..", path)
		if entry.IsDir() {
			if slices.Contains(allowed, rel) || rel == "node_modules" || strings.HasPrefix(rel, ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if match := newsletterTableName.FindString(string(source)); match != "" {
			t.Errorf("%s names %s; only app/newsletters, the models, migrations and factories touch the newsletter tables, so every query stays scoped by owner (law 3)", rel, match)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func goList(t *testing.T, dir string, args ...string) []string {
	t.Helper()
	command := exec.Command("go", append([]string{"list"}, args...)...)
	command.Dir = dir
	output, err := command.Output()
	if err != nil {
		t.Fatalf("go list %s: %v", strings.Join(args, " "), err)
	}
	return strings.Split(strings.TrimSpace(string(output)), "\n")
}
