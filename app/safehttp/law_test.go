package safehttp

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

const defaultClient = "fetch through safehttp or atidentity: the default client follows attacker-chosen URLs into private networks (SSRF)"

var unguardedFetches = map[string]map[string]string{
	"net/http": {
		"DefaultClient": defaultClient,
		"Get":           defaultClient,
		"Head":          defaultClient,
		"Post":          defaultClient,
		"PostForm":      defaultClient,
	},
	"app/safehttp": {
		"WithAllowLoopback": "WithAllowLoopback lets fetched URLs reach every service on this machine; outside tests, open only the ports a local PDS and PLC use with WithAllowLoopbackPorts",
	},
}

func TestNothingOutsideTestsFetchesAroundTheGuardedTransport(t *testing.T) {
	fset := token.NewFileSet()
	root := ".."
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		banned := map[string]map[string]string{}
		for _, imp := range file.Imports {
			importPath, _ := strconv.Unquote(imp.Path.Value)
			if names, ok := unguardedFetches[importPath]; ok {
				name := filepath.Base(importPath)
				if imp.Name != nil {
					name = imp.Name.Name
				}
				banned[name] = names
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok {
				if msg, ok := banned[pkg.Name][sel.Sel.Name]; ok {
					t.Errorf("%s: %s.%s: %s", fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name, msg)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
