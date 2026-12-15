package style

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// environmentReaders are the standard-library functions that read the
// process's environment, or answer from it ($HOME, $TMPDIR, $PWD, proxy
// variables), or change it, keyed by import path. AGENTS.md: only the entry
// point reads the environment; everything else is handed the values.
var environmentReaders = map[string][]string{
	"os": {
		"Environ", "Getenv", "LookupEnv", "UserHomeDir", "TempDir", "UserCacheDir", "UserConfigDir",
		"Getwd", "ExpandEnv", "Expand", "Setenv", "Unsetenv", "Clearenv",
	},
	"os/exec":  {"LookPath"},
	"net/http": {"ProxyFromEnvironment"},
	"syscall":  {"Getenv"},
	"os/user":  {"Current"},
}

// tempDirCreators put a file or directory in os.TempDir() when handed an empty
// directory, which reads $TMPDIR.
var tempDirCreators = []string{"MkdirTemp", "CreateTemp"}

// environmentAllowList is every non-test file outside cmd/treerig that may
// still name one of environmentReaders, keyed by "file:package.Name", with the
// reason. A new entry needs a reason that a handed-in value cannot meet.
var environmentAllowList = map[string]string{
	"internal/registry/registrytest/tempdir.go:os.TempDir": "a test helper (it takes testing.TB) that puts a scratch " +
		"directory where this machine's own temporary directory is, with a socket-path-length fallback; " +
		"there is no entry point above a test to hand it in",
	"internal/registry/registrytest/routerguard.go:os.LookupEnv": "a test helper that compares a test's router state " +
		"with the one the real environment would resolve, which is the thing it guards; it must read the real one",
	"internal/cli/releases.go:http.ProxyFromEnvironment": "the release client honours the standard proxy variables " +
		"(HTTP_PROXY, HTTPS_PROXY, NO_PROXY), as users expect of an HTTP client; net/http reads them itself",
	"internal/layout/layout.go:user.Current": "HomeDir's last resort when $HOME is unset, the way Node's os.homedir() " +
		"falls back to the password database; HOME itself arrives through the getenv parameter",
}

// TestOnlyTheEntryPointReadsTheEnvironment fails on a use of any of
// environmentReaders, called or taken as a value, outside cmd/treerig and
// _test.go files, unless environmentAllowList names it. An empty-directory
// os.MkdirTemp or os.CreateTemp counts, and so does dot-importing any of the
// packages, which would hide the selector.
func TestOnlyTheEntryPointReadsTheEnvironment(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	used := map[string]bool{}
	scanned := 0
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, file)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel == "dist", d.Name() == "testdata", d.Name() == ".git", d.Name() == "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") || strings.HasPrefix(rel, "cmd/treerig/") {
			return nil
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		scanned++
		// local name -> import path, for the packages that matter.
		locals := map[string]string{}
		for _, imp := range parsed.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			_, watched := environmentReaders[importPath]
			if !watched {
				continue
			}
			name := path.Base(importPath)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "." {
				found = append(found, fmt.Sprintf("%s:%d: dot-import of %s hides what it reads", rel, fset.Position(imp.Pos()).Line, importPath))
				continue
			}
			locals[name] = importPath
		}
		report := func(pos token.Pos, name string) {
			key := rel + ":" + name
			if _, ok := environmentAllowList[key]; ok {
				used[key] = true
				return
			}
			found = append(found, fmt.Sprintf("%s:%d: %s", rel, fset.Position(pos).Line, name))
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			importPath, ok := locals[pkg.Name]
			if !ok {
				return true
			}
			if slices.Contains(environmentReaders[importPath], sel.Sel.Name) {
				report(sel.Pos(), path.Base(importPath)+"."+sel.Sel.Name)
			}
			return true
		})
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || locals[pkg.Name] != "os" || !slices.Contains(tempDirCreators, sel.Sel.Name) {
				return true
			}
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING && lit.Value == `""` {
				report(call.Pos(), "os."+sel.Sel.Name+`("") (the temporary directory)`)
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
	for key := range environmentAllowList {
		if !used[key] {
			t.Errorf("%s is on the allow-list but is no longer there; remove its entry", key)
		}
	}
}
