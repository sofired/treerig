//go:build integration

package cli_test

// What the v0.1.0 release wrote, read by this build (#277). The corpus under
// testdata/v0.1.0 is the state of a worktree that v0.1.0 brought up, backed up
// and pinned a teardown binary for, against the shell fake Docker of
// testdata/fakedocker; internal/cli/testdata/regenerate-corpus.sh makes it and
// its README says how. A change to a stored format, or to its reader, that
// would strand a 0.1.x user fails here, with no Docker.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sofired/treerig/internal/cli"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/stateformat"
	"github.com/sofired/treerig/internal/testenv"
)

// corpusDirectories are the corpus's version directories, one per treerig
// release whose state this build still has to read, as absolute paths. A
// migration adds the next version's directory (docs/design/state.md).
func corpusDirectories(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob("testdata/v[0-9]*")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no corpus directory under testdata/v[0-9]*: %v", err)
	}
	for i, dir := range dirs {
		if dirs[i], err = filepath.Abs(dir); err != nil {
			t.Fatal(err)
		}
	}
	return dirs
}

// corpusFormatOf is the format version a stored file says it is: the top-level
// "version" of a JSON document, or the number on the first line of a marker
// ("format 2").
func corpusFormatOf(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(data, []byte("{")) {
		var document struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(data), &document); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return document.Version
	}
	var version int
	if _, err := fmt.Sscanf(strings.SplitN(string(data), "\n", 2)[0], "format %d", &version); err != nil {
		t.Fatalf("%s is neither a JSON document nor a format marker: %v", path, err)
	}
	return version
}

// corpusRoot is one copy of a corpus directory, set up the way the regeneration
// script ran it: a Git repository holding the worktree's files and identity
// markers, a treerig root, a fake Docker on PATH and a scratch HOME.
type corpusRoot struct {
	base, worktree, treerigHome, backup, fakeState string
	// environ is the KEY=VALUE form of what newCorpusRoot set for the fake
	// Docker and the build: the children of an in-process run get these and
	// the allow-list, not this process's whole environment.
	environ []string
}

// newCorpusRoot copies the corpus directory dir (a path under testdata) into a
// fresh scratch root, rewriting its FIXTURE placeholder to the root's path, and
// points the process at it: the environment variables the fake Docker and the
// build read, the working directory and PATH. Nothing is shared between roots,
// so a command that changes the state (`down`, `remove`) leaves the
// next case's copy as the corpus had it.
func newCorpusRoot(t *testing.T, dir string) corpusRoot {
	t.Helper()
	base := registrytest.TempDir(t)
	root := corpusRoot{
		base: base, worktree: filepath.Join(base, "worktree"), treerigHome: filepath.Join(base, "treerig-home"),
		backup: filepath.Join(base, "backup"), fakeState: filepath.Join(base, "state"),
	}
	copyCorpusTree(t, filepath.Join(dir, "treerig-home"), root.treerigHome, base)
	copyCorpusTree(t, filepath.Join(dir, "backup"), root.backup, base)
	copyCorpusTree(t, filepath.Join(dir, "worktree"), root.worktree, base)
	// The fake engine says it is Linux, which treerig cannot pair with a
	// macOS host on its own, so the router mode is stated, as the other
	// fake-Docker tests do. settings.toml is the script's input, not a record
	// v0.1.0 wrote, so adding to the copy changes no stored format.
	settings, err := os.OpenFile(filepath.Join(root.treerigHome, "settings.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.WriteString("\n[router]\nmode = \"host\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Close(); err != nil {
		t.Fatal(err)
	}
	// The identity markers are a worktree's own .git/treerig, which a Git
	// repository cannot be committed to carry: the corpus keeps them as
	// worktree/git-treerig, and they go back where v0.1.0 wrote them.
	git := exec.Command("git", "init", "-q", "--initial-branch=feature/login", ".")
	git.Dir = root.worktree
	git.Env = testenv.GitEnviron()
	if output, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	if err := os.Rename(filepath.Join(root.worktree, "git-treerig"), filepath.Join(root.worktree, ".git", "treerig")); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{bin, root.fakeState, filepath.Join(base, "home")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "fakedocker", "docker"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), fake, 0o755); err != nil {
		t.Fatal(err)
	}
	// The fake daemon holds the worktree's container, named by the project
	// this build derives from the corpus's own UUIDs.
	project := layout.ComposeProjectName(corpusRepo, corpusWorktree)
	for name, contents := range map[string]string{"c1": "", "project": project + "\n"} {
		if err := os.WriteFile(filepath.Join(root.fakeState, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{
		"HOME": filepath.Join(base, "home"), "TREERIG_HOME": root.treerigHome, "FAKE_STATE": root.fakeState,
		"FAKE_WORKTREE": root.worktree, "FAKE_LABEL_FORMAT": strconv.Itoa(corpusFormatOf(t, filepath.Join(dir, "docker-label-format"))), "PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
	}
	// Checked against the process's own environment, before this test changes it.
	registrytest.RequireIsolatedRouterState(t, func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	})
	for key, value := range env {
		t.Setenv(key, value)
		root.environ = append(root.environ, key+"="+value)
	}
	slices.Sort(root.environ)
	// The control home is TREERIG_HOME's, as in v0.1.0, and the router is the
	// fake one on its default port.
	for _, key := range []string{"TREERIG_CONTROL_HOME", "TREERIG_ROUTER_PORT", "TREERIG_DEBUG"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root.worktree)
	return root
}

// copyCorpusTree copies the directory src to dst, replacing the placeholder
// FIXTURE in every file with base, and giving what it writes the modes treerig
// requires of its own state (git keeps only an executable bit).
func copyCorpusTree(t *testing.T, src, dst, base string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if info.Mode()&0o100 != 0 {
			mode = 0o700
		}
		// Only text is rewritten: a binary, such as the pinned stand-in, must
		// keep the bytes its recorded SHA-256 names.
		if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
			data = bytes.ReplaceAll(data, []byte("FIXTURE"), []byte(base))
		}
		return os.WriteFile(target, data, mode)
	})
	if err != nil {
		t.Fatalf("copying %s: %v", src, err)
	}
}

// corpusHint ends every failure to read the corpus, so whoever sees one knows
// what to do and what not to.
const corpusHint = "this build can no longer read what %[1]s wrote: add or fix the reader for the previous format; " +
	"do not edit internal/cli/testdata/%[1]s (docs/design/state.md, \"Adding a migration\")."

// corpusFatalf fails the test with the message and corpusHint for the corpus
// directory version.
func corpusFatalf(t *testing.T, version, format string, args ...any) {
	t.Helper()
	t.Fatalf("%s\n%s", fmt.Sprintf(format, args...), fmt.Sprintf(corpusHint, version))
}

// corpusRun is what one command printed and returned.
type corpusRun struct {
	stdout, stderr string
	exit           int
}

// run runs the build's own command line, in process, in the corpus root as
// newCorpusRoot left it, and reads the fake daemon's record of what it was
// asked.
func (r corpusRoot) run(args ...string) corpusRun {
	var stdout, stderr bytes.Buffer
	exit := cli.Main(append([]string{"treerig"}, args...), strings.NewReader(""), &stdout, &stderr, os.LookupEnv, testenv.Environ(r.environ...))
	return corpusRun{stdout: stdout.String(), stderr: stderr.String(), exit: exit}
}

// dockerCalls is every call the fake daemon has answered.
func (r corpusRoot) dockerCalls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.fakeState, "argv"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// The UUIDs the corpus is scrubbed to; they are the ones of the frozen output
// goldens.
const (
	corpusRepo     = fixtureRepo
	corpusWorktree = fixtureWt
)

// corpusStore is one store whose format the corpus pins: the exported constant
// of internal/stateformat that names it, the files of a corpus directory that
// carry its version, and what this build writes.
type corpusStore struct {
	name, constant string
	globs          []string
	current        int
}

// corpusStores are the stores the corpus holds. Each one's current version has
// to be in some directory, so raising a constant in internal/stateformat fails
// here until the corpus gains the next version's directory, and with it the
// migration that reads the previous one's (docs/design/state.md, "Adding a
// migration").
var corpusStores = []corpusStore{
	{"control home marker", "ControlHome", []string{"treerig-home/control-home/.treerig-control-home"}, stateformat.ControlHome},
	{"identity markers", "IdentityMarker", []string{"worktree/git-treerig/repository-id", "worktree/git-treerig/worktree-id"}, stateformat.IdentityMarker},
	{"registration", "Registration", []string{"treerig-home/control-home/repositories/*/worktrees/*.json"}, stateformat.Registration},
	{"shared-service record", "SharedRecord", []string{"treerig-home/control-home/repositories/*/shared/*.json"}, stateformat.SharedRecord},
	{"router state", "RouterState", []string{"treerig-home/router/state.json"}, stateformat.RouterState},
	{"lock holder record", "LockRecord", []string{"treerig-home/router/lock.holder", "treerig-home/control-home/locks/*.holder", "held/worktree.holder"}, stateformat.LockRecord},
	{"index card", "IndexCard", []string{"treerig-home/control-home/repositories/*/instances/*/index.json"}, stateformat.IndexCard},
	// The previous card format is read for as long as a worktree can hold one:
	// v0.1.0's directory is where it is pinned.
	{"index card, previous format", "IndexCardPrevious", []string{"treerig-home/control-home/repositories/*/instances/*/index.json"}, stateformat.IndexCardPrevious},
	{"teardown pin", "TeardownPin", []string{"treerig-home/control-home/teardown/pin.json"}, stateformat.TeardownPin},
	// The label the fake daemon puts on what it holds, as the override file
	// v0.1.0 wrote says (the script records it): a bump leaves the daemon's
	// resources at a format this build does not prove owned, and the removal
	// and `down` cases refuse.
	{"Docker label", "DockerLabel", []string{"docker-label-format"}, stateformat.DockerLabel},
}

// corpusUncovered are the format constants of internal/stateformat that the
// corpus does not pin, each with the reason.
var corpusUncovered = map[string]string{
	"RemovalMarker":  "v0.1.0 writes none; the first release that writes it adds it",
	"BackupManifest": "v0.1.0 writes no manifest; the first release that writes it adds it",
}

func TestV010StateCorpus(t *testing.T) {
	t.Run("every format constant of internal/stateformat is pinned or excused", func(t *testing.T) {
		parsed, err := parser.ParseFile(token.NewFileSet(), "../stateformat/stateformat.go", nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var constants []string
		for _, declaration := range parsed.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || general.Tok != token.CONST {
				continue
			}
			for _, spec := range general.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					if i >= len(value.Values) {
						continue // an iota constant of the Verdict type
					}
					if literal, ok := value.Values[i].(*ast.BasicLit); name.IsExported() && ok && literal.Kind == token.INT {
						constants = append(constants, name.Name)
					}
				}
			}
		}
		sort.Strings(constants)
		if len(constants) == 0 {
			t.Fatal("no exported integer constant found in internal/stateformat/stateformat.go")
		}
		for _, name := range constants {
			covered := false
			for _, store := range corpusStores {
				covered = covered || store.constant == name
			}
			reason, excused := corpusUncovered[name]
			switch {
			case covered && excused:
				t.Errorf("stateformat.%s is both in corpusStores and excused (%s): it is one or the other", name, reason)
			case !covered && !excused:
				t.Errorf("stateformat.%s is in neither corpusStores nor corpusUncovered: decide, and say why if it is not pinned", name)
			}
		}
	})

	for _, store := range corpusStores {
		t.Run("the corpus holds the "+store.name+" at the format this build writes", func(t *testing.T) {
			// An older directory may hold none of a store that did not exist
			// when it was made (the removal marker, in v0.1.0): the store is
			// required in some directory, not in every one.
			var found []string
			var matched bool
			for _, dir := range corpusDirectories(t) {
				for _, pattern := range store.globs {
					paths, err := filepath.Glob(filepath.Join(dir, pattern))
					if err != nil {
						t.Fatal(err)
					}
					for _, path := range paths {
						matched = true
						if corpusFormatOf(t, path) == store.current {
							found = append(found, filepath.Base(dir))
						}
					}
				}
			}
			if !matched {
				t.Errorf("no corpus directory holds the %s: no file matches %v", store.name, store.globs)
			} else if len(found) == 0 {
				t.Errorf("no corpus directory holds the %s at format %d, the one this build writes. Add the next version's directory with internal/cli/testdata/regenerate-corpus.sh (see internal/cli/testdata/v0.1.0/README.md), keep the older ones, and keep the reader for the previous format (docs/design/state.md, \"Adding a migration\").", store.name, store.current)
			}
		})
	}

	for _, dir := range corpusDirectories(t) {
		version := filepath.Base(dir)
		t.Run(version, func(t *testing.T) {
			t.Run("status reads the registration, the shared-service record and the fake daemon's container", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("status")
				want := "feature-login.acme.localhost   partly running\n" +
					"  SERVICE           STATE        URL\n" +
					"  api               running      http://feature-login.acme.localhost\n" +
					"  mail              not created  -\n" +
					"  mailpit (shared)  not created  -\n"
				if result.exit != 0 || result.stdout != want || result.stderr != "" {
					corpusFatalf(t, version, "status = exit %d\nstdout:\n%s\nstderr:\n%s\nwant stdout:\n%s", result.exit, result.stdout, result.stderr, want)
				}
			})

			t.Run("status names the worktree from elsewhere, through its index card", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				t.Chdir(root.base)
				result := root.run("status", "feature-login")
				if result.exit != 0 || !strings.HasPrefix(result.stdout, "feature-login.acme.localhost   partly running\n") || result.stderr != "" {
					corpusFatalf(t, version, "status feature-login = exit %d\nstdout:\n%s\nstderr:\n%s", result.exit, result.stdout, result.stderr)
				}
			})

			t.Run("the index card reads as a card, with the services its `up` routed", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				got, err := card.ReadIndexCard(filepath.Join(root.treerigHome, "control-home"), corpusRepo, corpusWorktree)
				if err != nil || got == nil {
					corpusFatalf(t, version, "the index card reads as %+v, %v; want a card", got, err)
				}
				var routed []string
				for _, service := range got.Services {
					routed = append(routed, service.Name)
				}
				if got.Slug != "feature-login" || !slices.Equal(routed, []string{"api", "mail"}) {
					corpusFatalf(t, version, "the index card is %+v; want feature-login routing api and mail", got)
				}
			})

			t.Run("list shows the registered worktree and its directory", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("list")
				want := "   WORKTREE       STATE           URL                                  DIRECTORY\n" +
					"*  feature-login  partly running  http://feature-login.acme.localhost  " + root.worktree + "\n"
				if result.exit != 0 || result.stdout != want || result.stderr != "" {
					corpusFatalf(t, version, "list = exit %d\nstdout:\n%s\nstderr:\n%s\nwant stdout:\n%s", result.exit, result.stdout, result.stderr, want)
				}
			})

			t.Run("doctor reads every store without a failure", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("doctor")
				if result.exit != 0 || !strings.Contains(result.stderr, "No checks failed") {
					corpusFatalf(t, version, "doctor = exit %d\nstdout:\n%s\nstderr:\n%s", result.exit, result.stdout, result.stderr)
				}
				for _, line := range []string{
					"ok    control home   " + filepath.Join(root.treerigHome, "control-home"),
					"ok    router state   " + filepath.Join(root.treerigHome, "router"),
					"ok    registrations  1 readable",
					"ok    locks  none held",
					"ok    this worktree      registered as feature-login.acme.localhost",
				} {
					if !strings.Contains(result.stdout, line) {
						t.Errorf("doctor has no line %q:\n%s\n%s", line, result.stdout, fmt.Sprintf(corpusHint, version))
					}
				}
			})

			t.Run("doctor reads the shared-service record's ports", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("doctor")
				// ok when 127.0.0.1:30004 is free on this machine, warn when
				// something holds it (doctor probes the real host): either way the
				// record's port was read.
				if !regexp.MustCompile(`(?m)^ +(ok|warn) +shared service mailpit port 8025 `).MatchString(result.stdout) {
					corpusFatalf(t, version, "doctor has no shared service mailpit port 8025 line:\n%s", result.stdout)
				}
			})

			t.Run("doctor reads the teardown pin, which holds one platform's binary", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("doctor")
				// The pin is a file pin made on linux_amd64 (the corpus's README):
				// elsewhere doctor warns that it has no binary for this platform,
				// and still exits 0.
				want := "ok    teardown pin   release " + strings.TrimPrefix(version, "v") + " (linux_amd64), binary intact"
				if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
					want = "warn  teardown pin   " + strings.TrimPrefix(version, "v") + " has no binary for " + runtime.GOOS + "_" + runtime.GOARCH
				}
				if result.exit != 0 || !strings.Contains(result.stdout, want) {
					corpusFatalf(t, version, "doctor = exit %d, want exit 0 and a line starting %q:\n%s", result.exit, want, result.stdout)
				}
			})

			t.Run("down stops the worktree's project", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("down")
				calls := strings.Join(root.dockerCalls(t), "\n")
				if result.exit != 0 || !strings.Contains(result.stderr, "feature-login.acme.localhost is down.") ||
					!strings.Contains(calls, " down --remove-orphans") {
					corpusFatalf(t, version, "down = exit %d\nstderr:\n%s\ndocker:\n%s", result.exit, result.stderr, calls)
				}
			})

			t.Run("remove removes what the registration and the labels prove", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("remove", "--yes")
				if result.exit != 0 || !strings.Contains(result.stderr, "Removed feature-login.acme.localhost: 1 container, home directory, registration, identity marker.") {
					corpusFatalf(t, version, "remove = exit %d\nstdout:\n%s\nstderr:\n%s", result.exit, result.stdout, result.stderr)
				}
				registration := filepath.Join(root.treerigHome, "control-home", "repositories", corpusRepo, "worktrees", corpusWorktree+".json")
				if _, err := os.Stat(registration); !os.IsNotExist(err) {
					t.Errorf("the registration is still there after the removal: %v", err)
				}
				if _, err := os.Stat(filepath.Join(root.fakeState, "c1")); !os.IsNotExist(err) {
					t.Errorf("the container is still in the fake daemon after the removal: %v", err)
				}
			})

			t.Run("corpus integrity, no reader yet: the backup bundle and the held lock record are intact", func(t *testing.T) {
				// Nothing in this build reads either yet: their readers are the later
				// steps' (`restore`, `unlock --list`), which add cases here. Until then
				// this pins only that the files are what v0.1.0 made and that the held
				// record is in the format its own version wrote (the one of the
				// released records beside it, not this build's: the current format
				// is the store check's); no lock reader or stale-holder logic sees it.
				for name, want := range map[string]string{"backup/dump.sql": "acme dump\n", "backup/manifest": "stage=backup\n"} {
					got, err := os.ReadFile(filepath.Join(dir, name))
					if err != nil || string(got) != want {
						t.Errorf("%s = %q, %v; want %q", name, got, err, want)
					}
				}
				held, err := os.ReadFile(filepath.Join(dir, "held", "worktree.holder"))
				if err != nil {
					t.Fatal(err)
				}
				heldPath := filepath.Join(dir, "held", "worktree.holder")
				wantFormat := corpusFormatOf(t, filepath.Join(dir, "treerig-home", "router", "lock.holder"))
				if got := corpusFormatOf(t, heldPath); got != wantFormat || bytes.Contains(held, []byte("releasedAt")) {
					t.Errorf("held/worktree.holder is not a held record of format %d (its version's own): %s", wantFormat, held)
				}
			})
		})
	}
}

// TestV010BackupRestores is `restore` of the bundle v0.1.0's `backup` wrote,
// which has no manifest: it restores as it always did, and says nothing about a
// record.
func TestV010BackupRestores(t *testing.T) {
	for _, dir := range corpusDirectories(t) {
		version := filepath.Base(dir)
		t.Run(version, func(t *testing.T) {
			t.Run("restore runs the restore hook on the bundle, which has no manifest", func(t *testing.T) {
				root := newCorpusRoot(t, dir)
				result := root.run("restore", root.backup)
				if result.exit != 0 || !strings.Contains(result.stderr, "Restored feature-login.acme.localhost from "+root.backup+".") ||
					strings.Contains(result.stderr, "record") {
					corpusFatalf(t, version, "restore = exit %d\nstdout:\n%s\nstderr:\n%s", result.exit, result.stdout, result.stderr)
				}
			})
		})
	}
}
