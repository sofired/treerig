package style

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// environmentReaders are the os functions that read the process's
// environment, directly or through it ($HOME, $TMPDIR). AGENTS.md: only the
// entry point reads the environment; library code is handed the values.
var environmentReaders = map[string]bool{
	"Environ":     true,
	"Getenv":      true,
	"LookupEnv":   true,
	"UserHomeDir": true,
	"TempDir":     true,
}

// environmentAllowList is every non-test file outside cmd/treerig that may
// still name one of environmentReaders, with the reason. A new entry needs a
// reason that a handed-in value cannot meet.
var environmentAllowList = map[string]string{
	"internal/registry/registrytest/tempdir.go": "os.TempDir: a test helper (it takes *testing.T) that puts a scratch directory " +
		"where this machine's own temporary directory is, with a socket-path-length fallback; there is no entry point above a test to hand it in",
	"internal/registry/registrytest/routerguard.go": "os.LookupEnv: a test helper that compares a test's router state with the one " +
		"the real environment would resolve, which is the thing it guards; it must read the real one",
	"internal/overview/render.go": "os.UserHomeDir: userHomeDir is the default for compactPath's home, which only shortens " +
		"displayed paths to ~/; render_test.go pins it to a fixed value, and passing it down would touch every Render call",
}

// Only cmd/treerig and test files read the environment: a non-test file under
// cmd/treerig/, or any _test.go file, is exempt; anything else naming
// os.Environ, os.Getenv, os.LookupEnv, os.UserHomeDir or os.TempDir, called or
// taken as a value, is listed in environmentAllowList or fails here.
func TestOnlyTheEntryPointReadsTheEnvironment(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	used := map[string]bool{}
	scanned := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "dist", ".git", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(rel, "cmd/treerig/") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		scanned++
		osName := ""
		for _, imp := range file.Imports {
			if imp.Path.Value != `"os"` {
				continue
			}
			osName = "os"
			if imp.Name != nil {
				osName = imp.Name.Name
			}
		}
		if osName == "" {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == osName && environmentReaders[sel.Sel.Name] {
				if _, allowed := environmentAllowList[rel]; allowed {
					used[rel] = true
					return true
				}
				found = append(found, fmt.Sprintf("%s:%d: os.%s", rel, fset.Position(sel.Pos()).Line, sel.Sel.Name))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 50 {
		t.Fatalf("scanned only %d files from %s; the walk is not seeing the module", scanned, root)
	}
	if len(found) > 0 {
		t.Fatalf("only cmd/treerig reads the environment; take the value as a parameter instead:\n  %s", strings.Join(found, "\n  "))
	}
	for rel := range environmentAllowList {
		if !used[rel] {
			t.Errorf("%s is on the allow-list but no longer reads the environment; remove its entry", rel)
		}
	}
}
