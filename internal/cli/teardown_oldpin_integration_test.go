//go:build integration

package cli_test

// The 0.1.x path of `worktree remove`'s gate through real processes (#210
// step 3b, docs/design/teardown.md, "The 0.1.x fallback"): a stand-in for a
// 0.1.x pin, which fails `teardown run --contract` as v0.1.0 does and records
// what it is run with, is pinned, and the gate is shown to resolve the
// worktree to its UUID, change into its main worktree and hand it
// `worktree remove <uuid>`. No Docker is involved. The recorded answers of the
// real v0.1.0 and v0.1.0-rc.3 are the unit tests' fixture, in
// internal/commands/testdata/oldpin.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run/osrun"
)

// oldPinStub is a program that answers `teardown run --contract` the way
// v0.1.0 does (exit 1, an unknown flag, nothing on stdout) and, for any other
// command, records its argv, working directory and environment to the file
// its OLD_PIN_RECORD variable names (exit 2 if it cannot) and exits 1, as a
// 0.1.x `worktree remove` that found nothing to remove would.
const oldPinStub = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	if strings.Join(os.Args[1:], " ") == "teardown run --contract" {
		fmt.Fprintln(os.Stderr, "[treerig] ERROR: unknown flag: --contract")
		os.Exit(1)
	}
	cwd, _ := os.Getwd()
	data, _ := json.Marshal(map[string]any{"args": os.Args, "cwd": cwd, "env": os.Environ()})
	if err := os.WriteFile(os.Getenv("OLD_PIN_RECORD"), data, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "fake 0.1.x pin: could not record:", err)
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "fake 0.1.x pin: removed nothing")
	os.Exit(1)
}
`

// oldPinRun is what the stand-in recorded.
type oldPinRun struct {
	Args []string `json:"args"`
	Cwd  string   `json:"cwd"`
	Env  []string `json:"env"`
}

// oldPinGit runs git in dir against the scratch repositories only: the
// developer's own configuration, configuration passed in the environment, and
// every variable that says where a repository is (a hook's GIT_DIR, say) are
// left out.
func oldPinGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CEILING_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
			"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
			continue
		}
		// Command-scope configuration (GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n)
		// would outlive the global and system files being off.
		if strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

// buildOldPinStub builds oldPinStub for this machine.
func buildOldPinStub(t *testing.T) string {
	t.Helper()
	scratch := registrytest.TempDir(t)
	source := filepath.Join(scratch, "main.go")
	if err := os.WriteFile(source, []byte(oldPinStub), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(scratch, "old-pin")
	build := exec.Command("go", "build", "-o", stub, source)
	build.Dir = scratch
	build.Env = append(os.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v\n%s", err, output)
	}
	return stub
}

// readOldPinRun reads what the stand-in recorded, and removes it so the next
// run starts clean; ok is false when nothing was recorded.
func readOldPinRun(t *testing.T, record string) (got oldPinRun, ok bool) {
	t.Helper()
	data, err := os.ReadFile(record)
	if os.IsNotExist(err) {
		return oldPinRun{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("the stand-in's record %q: %v", data, err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	return got, true
}

func TestTeardownGateOldPinThroughProcesses(t *testing.T) {
	invoked := buildVersioned(t, "invoked-9.9.9")
	stub := buildOldPinStub(t)

	// setup pins a stand-in 0.1.x binary in a scratch root and registers one
	// worktree of a real repository there, whose main worktree holds a
	// treerig.toml. The root itself is in no repository, so the control home
	// is where the gate accepts it.
	type world struct {
		dir, record, main, worktree, uuid string
	}
	// runIn runs the invoked build in cwd, with the world's record file for
	// the stand-in to write.
	runIn := func(t *testing.T, w world, cwd string, args []string, options treerigOptions) invocation {
		t.Helper()
		env := map[string]string{"OLD_PIN_RECORD": w.record}
		for name, value := range options.env {
			env[name] = value
		}
		options.env = env
		return runTreerig(t, invoked, cwd, args, options)
	}
	setup := func(t *testing.T) world {
		t.Helper()
		w := world{dir: scratchTeardownRoot(t)}
		w.record = filepath.Join(w.dir, "old-pin-record.json")
		if pin := runTreerig(t, invoked, w.dir, []string{"teardown", "pin", "--file", stub, "--sha256", fileSHA256(t, stub), "--release", "0.1.0", "--yes"}, treerigOptions{}); pin.Code != 0 {
			t.Fatalf("pin = %+v", pin)
		}

		w.main, w.worktree = filepath.Join(w.dir, "repo"), filepath.Join(w.dir, "wt-feature-login")
		if err := os.MkdirAll(w.main, 0o755); err != nil {
			t.Fatal(err)
		}
		oldPinGit(t, w.main, "init", "--initial-branch=main", ".")
		oldPinGit(t, w.main, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--allow-empty", "-m", "initial")
		oldPinGit(t, w.main, "worktree", "add", "-b", "feature/other", w.worktree)
		if err := os.WriteFile(filepath.Join(w.main, brand.ConfigFile), []byte("[project]\nname = \"acme\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		controlHome := filepath.Join(w.dir, "control-home", "control-home")
		identities := registry.NewIdentityService(w.worktree, osrun.NewWithEnviron(os.Environ()), []string{"PATH=" + os.Getenv("PATH")})
		identity, err := registrytest.Register(context.Background(), controlHome, identities, w.worktree, "acme.localhost", "feature-login", nil, "complete")
		if err != nil {
			t.Fatal(err)
		}
		err = card.WriteIndexCard(controlHome, identity.RepositoryID, identity.WorktreeID, card.IndexCard{
			Project: "acme", LabelNamespace: brand.LabelNamespace, Services: []card.IndexService{}, Domain: "acme.localhost", Slug: "feature-login",
			Host: "feature-login.acme.localhost", Root: w.worktree, Branch: "feature/other", UpdatedAt: "2026-01-01T00:00:00.000Z",
		})
		if err != nil {
			t.Fatal(err)
		}
		w.uuid = identity.WorktreeID
		return w
	}

	t.Run("the top-level remove and rm run the pin as `worktree remove <uuid>` too", func(t *testing.T) {
		w := setup(t)
		for _, name := range []string{"remove", "rm"} {
			result := runIn(t, w, w.dir, []string{name, "--yes", "feature-login"}, treerigOptions{argv0: "trig"})
			got, ok := readOldPinRun(t, w.record)
			if !ok {
				t.Fatalf("%s: the pin was never run: %+v", name, result)
			}
			want := []string{"trig", "worktree", "remove", "--yes", "--config", filepath.Join(w.main, brand.ConfigFile), w.uuid}
			if result.Code != 1 || !slices.Equal(got.Args, want) {
				t.Fatalf("%s: argv = %q, result = %+v\nwant argv %q", name, got.Args, result, want)
			}
		}
	})

	t.Run("a registered worktree is run from its main worktree as `worktree remove <uuid>`, with --config, the caller's name and a filtered environment", func(t *testing.T) {
		w := setup(t)
		// Nothing of the invoked build's own flags and nothing it does not
		// model reaches the pin; the loader and runtime variables do not
		// either, and the rest of the environment does.
		options := treerigOptions{argv0: "trig", env: map[string]string{
			"LD_TREERIG_TEST": "1", "DYLD_TREERIG_TEST": "1", "GODEBUG": "x=1", "GOFLAGS": "-mod=mod", "TREERIG_TEST_KEPT": "kept",
		}}
		result := runIn(t, w, w.dir, []string{"worktree", "remove", "--yes", "--domain", "acme.localhost", "-v", "--progress", "plain", "feature-login"}, options)
		got, ok := readOldPinRun(t, w.record)
		if !ok {
			t.Fatalf("the pin was never run: %+v", result)
		}
		// The stand-in's own failure is what the person sees, as the pinned
		// build's exit and message are for any pin.
		if result.Code != 1 || result.Stdout != "" || !strings.HasSuffix(result.Stderr, "fake 0.1.x pin: removed nothing\n") ||
			!strings.Contains(result.Stderr, "Running the pinned teardown binary ") || !strings.Contains(result.Stderr, " (release 0.1.0) to remove the worktree feature-login.") {
			t.Fatalf("remove = %+v", result)
		}
		want := []string{"trig", "worktree", "remove", "--yes", "--config", filepath.Join(w.main, brand.ConfigFile), w.uuid}
		if !slices.Equal(got.Args, want) {
			t.Fatalf("argv = %q\nwant   %q", got.Args, want)
		}
		if wd, err := filepath.EvalSymlinks(got.Cwd); err != nil || wd != w.main {
			t.Fatalf("working directory = %q (%v), want the main worktree %s", got.Cwd, err, w.main)
		}
		for _, name := range []string{"LD_TREERIG_TEST", "DYLD_TREERIG_TEST", "GODEBUG", "GOFLAGS"} {
			if slices.ContainsFunc(got.Env, func(entry string) bool { return strings.HasPrefix(entry, name+"=") }) {
				t.Errorf("the pin's environment holds %s", name)
			}
		}
		if !slices.Contains(got.Env, "TREERIG_TEST_KEPT=kept") {
			t.Errorf("the pin's environment lost an ordinary variable: %q", got.Env)
		}
		// Nothing of the invoked build ran after the gate.
		if _, err := os.Lstat(filepath.Join(w.dir, "control-home", "control-home", "bin")); !os.IsNotExist(err) {
			t.Fatalf("bin/: %v; nothing of the invoked build may run", err)
		}
	})

	t.Run("with no name, the worktree it is run in; a --config given is made absolute against where it was typed", func(t *testing.T) {
		w := setup(t)
		conf := filepath.Join(w.worktree, "conf")
		if err := os.MkdirAll(conf, 0o755); err != nil {
			t.Fatal(err)
		}
		// The file exists, so the relative --config resolves; one that names no
		// file is refused, as it is for the removal.
		if err := os.WriteFile(filepath.Join(conf, "treerig.toml"), []byte("[project]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		result := runIn(t, w, w.worktree, []string{"--config", "conf/treerig.toml", "worktree", "remove"}, treerigOptions{argv0: "trig", env: map[string]string{
			// runTreerig puts the treerig root under its working directory.
			"TREERIG_HOME": filepath.Join(w.dir, "control-home"), "HOME": w.dir,
		}})
		got, ok := readOldPinRun(t, w.record)
		if !ok {
			t.Fatalf("the pin was never run: %+v", result)
		}
		want := []string{"trig", "worktree", "remove", "--config", filepath.Join(w.worktree, "conf", "treerig.toml"), w.uuid}
		if !slices.Equal(got.Args, want) {
			t.Fatalf("argv = %q\nwant   %q", got.Args, want)
		}
		if wd, err := filepath.EvalSymlinks(got.Cwd); err != nil || wd != w.main {
			t.Fatalf("working directory = %q (%v), want the main worktree %s", got.Cwd, err, w.main)
		}
	})

	t.Run("a relative TREERIG_HOME is made absolute for the pin, and PWD follows its directory", func(t *testing.T) {
		w := setup(t)
		// Relative to where it is run, which is not where the pin will be.
		result := runIn(t, w, w.dir, []string{"worktree", "remove", "--yes", "feature-login"}, treerigOptions{env: map[string]string{"TREERIG_HOME": "control-home"}})
		got, ok := readOldPinRun(t, w.record)
		if !ok {
			t.Fatalf("the pin was never run: %+v", result)
		}
		for _, want := range []string{"TREERIG_HOME=" + filepath.Join(w.dir, "control-home"), "PWD=" + w.main} {
			if !slices.Contains(got.Env, want) {
				t.Errorf("the pin's environment lacks %s: %q", want, got.Env)
			}
		}
	})

	t.Run("a relative --config is read against the physical working directory, not a symbolic link's spelling", func(t *testing.T) {
		w := setup(t)
		if err := os.MkdirAll(filepath.Join(w.worktree, "conf"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.worktree, "conf", "treerig.toml"), []byte("[project]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(w.dir, "link")
		if err := os.Symlink(w.worktree, link); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"TREERIG_HOME": filepath.Join(w.dir, "control-home"), "HOME": w.dir, "PWD": link}
		result := runIn(t, w, link, []string{"worktree", "remove", "--config", "conf/treerig.toml"}, treerigOptions{argv0: "trig", env: env})
		got, ok := readOldPinRun(t, w.record)
		if !ok {
			t.Fatalf("the pin was never run: %+v", result)
		}
		want := []string{"trig", "worktree", "remove", "--config", filepath.Join(w.worktree, "conf", "treerig.toml"), w.uuid}
		if !slices.Equal(got.Args, want) {
			t.Fatalf("argv = %q\nwant   %q", got.Args, want)
		}
	})

	t.Run("a worktree this machine has not registered goes through as typed, from where it was run", func(t *testing.T) {
		w := setup(t)
		runIn(t, w, w.dir, []string{"worktree", "remove", "--yes", "nobody"}, treerigOptions{argv0: "trig"})
		got, ok := readOldPinRun(t, w.record)
		if !ok {
			t.Fatal("the pin was never run")
		}
		if want := []string{"trig", "worktree", "remove", "--yes", "nobody"}; !slices.Equal(got.Args, want) {
			t.Fatalf("argv = %q, want %q", got.Args, want)
		}
		if wd, err := filepath.EvalSymlinks(got.Cwd); err != nil || wd != w.dir {
			t.Fatalf("working directory = %q (%v), want where it was run: %s", got.Cwd, err, w.dir)
		}
	})
}
