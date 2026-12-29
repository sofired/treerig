package style

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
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

// unfilteredEnvironmentReaders are the functions that return the whole of the
// process's environment, keyed by import path. A test that passes it to a child
// (cmd.Env, osrun.NewWithEnviron, an Environ field) lets whatever the caller's
// shell has set (a hook's GIT_DIR, GIT_CONFIG_COUNT, a real TREERIG_HOME)
// change what the test does.
var unfilteredEnvironmentReaders = map[string][]string{
	"os":                    {"Environ"},
	"syscall":               {"Environ"},
	"golang.org/x/sys/unix": {"Environ"},
}

// execCmdEnviron names the method (*exec.Cmd).Environ, which also returns the
// whole environment when Env is nil. Without types the check cannot tell the
// receiver, so it takes any zero-argument call of a method called Environ whose
// receiver is not a package.
const execCmdEnviron = "(*exec.Cmd).Environ"

// environmentAllowList is every file that may name one of environmentReaders
// (outside cmd/treerig, and not a test) or of unfilteredEnvironmentReaders
// (a test), keyed by "file:package.Name", or "file:(*exec.Cmd).Environ" for the
// method, with the reason. In library code a new entry needs a reason that a
// handed-in value cannot meet. In a test an entry says why it reads its own
// environment, and passes none of it on to a process it starts.
var environmentAllowList = map[string]string{
	"internal/testenv/testenv.go:os.Environ": "the test helper that builds a child's environment from an allow-list reads " +
		"the test process's own, which is what it filters; there is no entry point above a test to hand it in",
	"internal/testenv/testenv_test.go:os.Environ": "a test of the helper that reads its own environment to put back, " +
		"after a scrub, the variables the scrub removes; it starts nothing and passes none of it on",
	"internal/testenv/testenv.go:os.Unsetenv": "the test helper behind every TestMain strips the variables that locate a " +
		"Git repository or point treerig at a real home from the test process's own environment before a test runs",
	"internal/registry/registrytest/tempdir.go:os.TempDir": "a test helper (it takes testing.TB) that puts a scratch " +
		"directory where this machine's own temporary directory is, with a socket-path-length fallback; " +
		"there is no entry point above a test to hand it in",
	"internal/registry/registrytest/routerguard.go:os.LookupEnv": "a test helper that compares a test's router state " +
		"with the one this process's own environment would resolve, which is the thing it guards; it must read the process's",
	"internal/cli/releases.go:http.ProxyFromEnvironment": "the release client honours the standard proxy variables " +
		"(HTTP_PROXY, HTTPS_PROXY, NO_PROXY), as users expect of an HTTP client; net/http reads them itself",
	"internal/layout/layout.go:user.Current": "HomeDir's last resort when $HOME is unset, the way Node's os.homedir() " +
		"falls back to the password database; HOME itself arrives through the getenv parameter",
}

// unfilteredEnvironmentUse is one use of an unfilteredEnvironmentReaders
// function: what it was spelled as, and where.
type unfilteredEnvironmentUse struct {
	name string
	pos  token.Pos
}

// unfilteredEnvironmentUses is every use in file of an
// unfilteredEnvironmentReaders function, called or taken as a value, however
// its package is named in the file, and every call of a method Environ on
// something that is not a package (execCmdEnviron). Dot-importing one of the
// packages is a use of every function in it, since it hides the selector.
func unfilteredEnvironmentUses(file *ast.File) []unfilteredEnvironmentUse {
	var uses []unfilteredEnvironmentUse
	locals := map[string]string{} // watched packages: local name -> import path
	packages := map[string]bool{} // every imported package's local name
	for _, imp := range file.Imports {
		importPath := strings.Trim(imp.Path.Value, `"`)
		name := path.Base(importPath)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		packages[name] = true
		if _, watched := unfilteredEnvironmentReaders[importPath]; !watched {
			continue
		}
		if name == "." {
			uses = append(uses, unfilteredEnvironmentUse{name: "a dot-import of " + importPath, pos: imp.Pos()})
			continue
		}
		locals[name] = importPath
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := n.X.(*ast.Ident); ok {
				if importPath, ok := locals[pkg.Name]; ok && slices.Contains(unfilteredEnvironmentReaders[importPath], n.Sel.Name) {
					uses = append(uses, unfilteredEnvironmentUse{name: path.Base(importPath) + "." + n.Sel.Name, pos: n.Pos()})
				}
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Environ" || len(n.Args) != 0 {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && packages[pkg.Name] {
				return true
			}
			uses = append(uses, unfilteredEnvironmentUse{name: execCmdEnviron, pos: sel.Pos()})
		}
		return true
	})
	return uses
}

// TestUnfilteredEnvironmentDetector proves the test rule sees what it looks
// for, so a clean module means clean and not a detector that stopped matching.
func TestUnfilteredEnvironmentDetector(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want []string
	}{
		{"a call", `package x; import "os"; var _ = os.Environ()`, []string{"os.Environ"}},
		{"an append to it", `package x; import "os"; var _ = append(os.Environ(), "A=B")`, []string{"os.Environ"}},
		{"a value", `package x; import "os"; var _ = os.Environ`, []string{"os.Environ"}},
		{"a renamed import", `package x; import stdos "os"; var _ = stdos.Environ()`, []string{"os.Environ"}},
		{"the syscall one", `package x; import "syscall"; var _ = syscall.Environ()`, []string{"syscall.Environ"}},
		{"the unix one", `package x; import "golang.org/x/sys/unix"; var _ = unix.Environ()`, []string{"unix.Environ"}},
		{"a command's", `package x; func f(cmd interface{ Environ() []string }) { _ = cmd.Environ() }`, []string{execCmdEnviron}},
		{"the helper's own", `package x; import "github.com/sofired/treerig/internal/testenv"; var _ = testenv.Environ()`, nil},
		{"a method that takes an argument", `package x; func f(c interface{ Environ(int) []string }) { _ = c.Environ(1) }`, nil},
		{"a dot-import", `package x; import . "os"; var _ = Environ()`, []string{"a dot-import of os"}},
		{"one variable", `package x; import "os"; var _ = os.Getenv("PATH")`, nil},
		{"another package's Environ", `package x; import "other"; var _ = other.Environ()`, nil},
		{"a field called Environ", `package x; import "os"; var _ = struct{ Environ []string }{}.Environ; var _ = os.Args`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "x.go", tc.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, use := range unfilteredEnvironmentUses(file) {
				got = append(got, use.name)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("uses = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestOnlyTheEntryPointReadsTheEnvironment fails on a use of any of
// environmentReaders, called or taken as a value, outside cmd/treerig and
// _test.go files, unless environmentAllowList names it. An empty-directory
// os.MkdirTemp or os.CreateTemp counts, and so does dot-importing any of the
// packages, which would hide the selector. In a _test.go file anywhere,
// including cmd/treerig, it fails instead on os.Environ and the other
// unfilteredEnvironmentReaders: a test builds the environment of a process it
// starts with internal/testenv, not from the whole of its own. And a package
// whose test files import os/exec or osrun needs an untagged TestMain ending
// with testenv.Run, unless testMainExceptions names it: a process started with
// no environment of its own inherits the test process's, which Run cleans of
// the caller's GIT_DIR, TREERIG_HOME and the like. The file must be untagged,
// since a plain `go test` runs without the integration tag, and a package
// cannot have a second TestMain to cover it.
func TestOnlyTheEntryPointReadsTheEnvironment(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var found, foundInTests []string
	used := map[string]bool{}
	scanned, scannedTests := 0, 0
	type testPackage struct{ starts, stripped bool }
	packages := map[string]*testPackage{}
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
		if !strings.HasSuffix(file, ".go") {
			return nil
		}
		isTest := strings.HasSuffix(file, "_test.go")
		if !isTest && strings.HasPrefix(rel, "cmd/treerig/") {
			return nil
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if isTest {
			scannedTests++
			dir := path.Dir(rel)
			if packages[dir] == nil {
				packages[dir] = &testPackage{}
			}
			packages[dir].starts = packages[dir].starts || startsProcesses(parsed)
			if untaggedTestMainRunsTestenv(parsed) {
				everywhere, err := buildsOnEveryPlatform(file)
				if err != nil {
					return err
				}
				packages[dir].stripped = packages[dir].stripped || everywhere
			}
			for _, use := range unfilteredEnvironmentUses(parsed) {
				key := rel + ":" + use.name
				if _, ok := environmentAllowList[key]; ok {
					used[key] = true
					continue
				}
				foundInTests = append(foundInTests, fmt.Sprintf(
					"%s:%d: %s returns the whole environment; use testenv.Environ, DockerEnviron, GitEnviron or GoEnviron, or, if the test only reads its own environment, add %q to environmentAllowList with the reason",
					rel, fset.Position(use.pos).Line, use.name, key))
			}
			return nil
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
	if scanned < 50 || scannedTests < 50 {
		t.Fatalf("scanned only %d files and %d test files from %s; the walk is not seeing the module", scanned, scannedTests, root)
	}
	if len(found) > 0 {
		t.Errorf("only cmd/treerig reads the environment; take the value as a parameter instead:\n  %s", strings.Join(found, "\n  "))
	}
	if len(foundInTests) > 0 {
		t.Errorf("a test builds the environment of a process it starts with internal/testenv, never from its own whole environment:\n  %s", strings.Join(foundInTests, "\n  "))
	}
	for key := range environmentAllowList {
		if !used[key] {
			t.Errorf("%s is on the allow-list but is no longer there; remove its entry", key)
		}
	}
	for dir, pkg := range packages {
		_, excepted := testMainExceptions[dir]
		switch {
		case pkg.starts && !pkg.stripped && !excepted:
			t.Errorf("%s: its tests start processes, but no untagged file has a TestMain that ends with os.Exit(testenv.Run(m)); add a main_test.go with one (a helper process dispatches from an init function), or list the package in testMainExceptions with the reason", dir)
		case excepted && (!pkg.starts || pkg.stripped):
			t.Errorf("%s is in testMainExceptions but its tests start no process or it has a TestMain that runs testenv; remove its entry", dir)
		}
	}
	for dir := range testMainExceptions {
		if packages[dir] == nil {
			t.Errorf("%s is in testMainExceptions but has no test files; remove its entry", dir)
		}
	}
}

// testenvPath and osrunPath are the imports of the helper that strips the
// environment and of the real process runner.
const (
	testenvPath = "github.com/sofired/treerig/internal/testenv"
	osrunPath   = "github.com/sofired/treerig/internal/run/osrun"
)

// testMainExceptions are the packages, by directory, whose tests start
// processes and have no untagged TestMain that ends with testenv.Run, with the
// reason. An entry that names a package that no longer needs one fails.
var testMainExceptions = map[string]string{
	"internal/semver": "its one process is `bash validate-tag.sh`, started with an Env of PATH and the tag it is " +
		"asked about, so it reads no Git, treerig, Compose or Docker variable from the test process",
	"internal/run/ptytest": "every file in the package is integration-tagged, so there is no untagged file for a " +
		"TestMain to be in; its shells run fixed scripts that read none of those variables",
}

// startsProcesses reports whether file imports os/exec or the real runner.
func startsProcesses(file *ast.File) bool {
	for _, imp := range file.Imports {
		if importPath := strings.Trim(imp.Path.Value, `"`); importPath == "os/exec" || importPath == osrunPath {
			return true
		}
	}
	return false
}

// supportedPlatforms are the GOOS/GOARCH pairs treerig is built for, on each of
// which a package's scrubbing TestMain has to build.
var supportedPlatforms = [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}}

// buildsOnEveryPlatform reports whether the Go file at file builds, with no
// extra tags, on every supported platform. A `_linux` or `_arm64` suffix in a
// file's name constrains it as a build line would, without one, so the file
// name is judged as go/build judges it, not only the file's comments.
func buildsOnEveryPlatform(file string) (bool, error) {
	dir, name := filepath.Split(file)
	for _, platform := range supportedPlatforms {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.BuildTags = platform[0], platform[1], nil
		ok, err := ctx.MatchFile(dir, name)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// untaggedTestMainRunsTestenv reports whether file has no build constraint and
// declares a TestMain that calls Run of internal/testenv, however the package
// is named in the file, or, in internal/testenv's own tests, plain Run.
func untaggedTestMainRunsTestenv(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.End() > file.Package {
			break
		}
		for _, comment := range group.List {
			if constraint.IsGoBuild(comment.Text) || constraint.IsPlusBuild(comment.Text) {
				return false
			}
		}
	}
	local := ""
	for _, imp := range file.Imports {
		if strings.Trim(imp.Path.Value, `"`) == testenvPath {
			local = path.Base(testenvPath)
			if imp.Name != nil {
				local = imp.Name.Name
			}
		}
	}
	if local == "" && file.Name.Name != "testenv" {
		return false
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "TestMain" || fn.Body == nil {
			continue
		}
		found := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := fun.X.(*ast.Ident); ok && fun.Sel.Name == "Run" && local != "" && pkg.Name == local {
					found = true
				}
			case *ast.Ident:
				if fun.Name == "Run" && local == "" {
					found = true
				}
			}
			return true
		})
		return found
	}
	return false
}

// TestBuildsOnEveryPlatform proves a file name's platform suffix counts as a
// build constraint.
func TestBuildsOnEveryPlatform(t *testing.T) {
	const src = "package x\n"
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		src  string
		want bool
	}{
		{"main_test.go", src, true},
		{"main_linux_test.go", src, false},
		{"main_darwin_arm64_test.go", src, false},
		{"main_amd64_test.go", src, false},
		{"tagged_test.go", "//go:build integration\n\n" + src, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(dir, tc.name)
			if err := os.WriteFile(file, []byte(tc.src), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := buildsOnEveryPlatform(file)
			if err != nil || got != tc.want {
				t.Errorf("buildsOnEveryPlatform(%s) = %v, %v; want %v", tc.name, got, err, tc.want)
			}
		})
	}
}

// TestUntaggedTestMainDetector proves the rule below sees what it looks for.
func TestUntaggedTestMainDetector(t *testing.T) {
	const header = "package x\nimport (\"os\"; \"testing\"; \"github.com/sofired/treerig/internal/testenv\")\n"
	const body = "func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }\n"
	for _, tc := range []struct {
		name string
		src  string
		want bool
	}{
		{"an untagged TestMain that runs testenv", header + body, true},
		{"a tagged one", "//go:build integration\n\n" + header + body, false},
		{"an old-style tagged one", "// +build integration\n\n" + header + body, false},
		{"a bare m.Run", "package x\nimport (\"os\"; \"testing\"; _ \"github.com/sofired/treerig/internal/testenv\")\nfunc TestMain(m *testing.M) { os.Exit(m.Run()) }\n", false},
		{"no TestMain", header + "func TestX(t *testing.T) { testenv.Run(nil) }\n", false},
		{"a renamed import", "package x\nimport (\"os\"; \"testing\"; te \"github.com/sofired/treerig/internal/testenv\")\nfunc TestMain(m *testing.M) { os.Exit(te.Run(m)) }\n", true},
		{"plain Run in testenv's own tests", "package testenv\nimport (\"os\"; \"testing\")\nfunc TestMain(m *testing.M) { os.Exit(Run(m)) }\n", true},
		{"plain Run elsewhere", "package x\nimport (\"os\"; \"testing\")\nfunc TestMain(m *testing.M) { os.Exit(Run(m)) }\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "x_test.go", tc.src, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			if got := untaggedTestMainRunsTestenv(file); got != tc.want {
				t.Errorf("untaggedTestMainRunsTestenv = %v, want %v", got, tc.want)
			}
		})
	}
}
