package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var namedLawTest = regexp.MustCompile("`(Test[A-Za-z0-9_*]+)`")

func TestEveryTestLawsNamesExists(t *testing.T) {
	laws, err := os.ReadFile("LAWS.md")
	if err != nil {
		t.Fatal(err)
	}

	var tests strings.Builder
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		tests.Write(source)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, match := range namedLawTest.FindAllStringSubmatch(string(laws), -1) {
		name := match[1]
		declaration := regexp.MustCompile(`(?m)^func ` + strings.ReplaceAll(name, "*", `[A-Za-z0-9_]*`) + `\(`)
		if !declaration.MatchString(tests.String()) {
			t.Errorf("LAWS.md names %s, which no longer exists: rename it in LAWS.md, or a law silently loses its check", name)
		}
	}
}
