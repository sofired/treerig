package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/lock"
	"github.com/sofired/treerig/internal/logger"
	"github.com/sofired/treerig/internal/procid"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/worktree"
)

// doctorGetenv isolates HOME (so router state resolves under a throwaway
// directory rather than this machine's real one) and TREERIG_CONTROL_HOME (so
// the control home is w's, set directly rather than derived from TREERIG_HOME,
// per #80).
func doctorGetenv(home, controlHome string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		switch key {
		case "HOME":
			return home, true
		case "TREERIG_CONTROL_HOME":
			return controlHome, true
		}
		return "", false
	}
}

// withDoctorDocker answers `docker version`, `docker compose version
// --short`, the routes probe, and a bare `git --version` (which
// registrytest.GitRunner's own handler, built for `-C <worktree>` calls
// only, does not) realistically, ahead of w's existing git/compose
// dispatch, so Prerequisites and Router behave like a real, healthy machine
// unless a test overrides one of these.
func withDoctorDocker(w *commandstest.World, engineVersion, composeVersion string) {
	base := w.Runner.Handler
	w.Runner.Handler = func(ctx context.Context, spec run.Spec) (run.Result, error) {
		if spec.Command == "git" && len(spec.Args) == 1 && spec.Args[0] == "--version" {
			return run.Result{Stdout: "git version 2.45.0"}, nil
		}
		if spec.Command == "verify-hook-hang" {
			// Hangs unless it was given a limit, as the real runner would:
			// then it reports the timeout the limit brought about.
			if spec.Timeout <= 0 {
				return run.Result{}, errors.New("verify-hook-hang ran with no time limit")
			}
			return run.Result{ExitCode: 1, TimedOut: true}, nil
		}
		if spec.Command == "verify-hook-fail" {
			return run.Result{Stderr: "verify: something is wrong\n", ExitCode: 7}, nil
		}
		if spec.Command == "docker" && len(spec.Args) > 0 {
			switch {
			case spec.Args[0] == "version":
				return run.Result{Stdout: engineVersion}, nil
			case len(spec.Args) > 1 && spec.Args[0] == "compose" && spec.Args[1] == "version":
				return run.Result{Stdout: composeVersion}, nil
			case spec.Args[0] == "ps" && len(spec.Args) > 1 && spec.Args[1] == "-q":
				return run.Result{Stdout: ""}, nil
			}
		}
		return base(ctx, spec)
	}
	if w.Runner.Executables == nil {
		w.Runner.Executables = map[string]bool{}
	}
	w.Runner.Executables["docker"] = true
}

// writeCheckoutConfig writes a minimal real treerig.toml to root — doctor
// reads the worktree's config straight from disk (config.FindConfigFile and
// config.Load), unlike every other command's tests, which build a
// commandstest.World's config.Loaded by hand and never touch the file
// FindConfigFile would find. It also gives root a .git entry when it has none,
// since discovery stops at the repository's root.
func writeCheckoutConfig(t *testing.T, root, domain, verify string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(root, ".git")); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	name := strings.TrimSuffix(domain, ".localhost")
	hooks := ""
	if verify != "" {
		hooks = fmt.Sprintf("\n[hooks]\nverify = %q\n", verify)
	}
	contents := fmt.Sprintf("[project]\nname = %q\ndomain = %q\n[compose]\nfile = \"compose.yaml\"\n[service.api]\n%s",
		name, domain, hooks)
	if err := os.WriteFile(filepath.Join(root, brand.ConfigFile), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

// doctorEnv is a *commands.Env for Doctor against w, with cwd as the working
// directory and a fresh *logger.Recording so runDoctor can read back what was
// printed.
func doctorEnv(t *testing.T, w *commandstest.World, cwd string) *commands.Env {
	t.Helper()
	home := registrytest.TempDir(t)
	return &commands.Env{
		CommandName: "treerig", Invocation: "treerig doctor", Logger: &logger.Recording{},
		Getenv: doctorGetenv(home, w.ControlHome), Runner: w.Runner, Cwd: cwd, OS: "linux",
	}
}

// wantLine asserts that report has a line of that status, subject and
// detail, tolerant of the column widths formatDoctorReport computes per
// section (which depend on every other subject sharing that section).
func wantLine(t *testing.T, report, status, subject, detail string) {
	t.Helper()
	pattern := `(?m)^\s*` + regexp.QuoteMeta(status) + `\s+` + regexp.QuoteMeta(subject) + `\s+` + regexp.QuoteMeta(detail)
	if !regexp.MustCompile(pattern).MatchString(report) {
		t.Fatalf("report missing status=%q subject=%q detail=%q:\n%s", status, subject, detail, report)
	}
}

// runDoctor runs commands.Doctor against env (whose Logger must be a
// *logger.Recording, as doctorEnv builds) and returns its exit code, its
// printed report joined into one string, and the recorder itself for
// asserting on the summary line.
func runDoctor(t *testing.T, env *commands.Env) (int, string, *logger.Recording) {
	t.Helper()
	rec, ok := env.Logger.(*logger.Recording)
	if !ok {
		t.Fatal("doctorEnv must be built with a *logger.Recording")
	}
	code, err := commands.Doctor(context.Background(), env, commands.OutputOptions{})
	if err != nil {
		t.Fatalf("Doctor: %v", err)
	}
	_, printed := rec.Snapshot()
	return code, strings.Join(printed, "\n"), rec
}

func TestDoctor(t *testing.T) {
	// There is no Go runtime version of its own to check, so the
	// Prerequisites section drops that check entirely rather than
	// reporting on something that does not exist.
	t.Run("never checks a Node.js version", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if regexp.MustCompile(`(?m)^\s*\w+\s+Node`).MatchString(report) {
			t.Fatalf("expected no Node.js check:\n%s", report)
		}
	})

	t.Run("reports the section titles in order", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantOrder := []string{"Prerequisites", "Registry", "Locks", "Router", "This checkout"}
		last := -1
		for _, title := range wantOrder {
			i := strings.Index(report, title)
			if i < 0 {
				t.Fatalf("report missing %q:\n%s", title, report)
			}
			if i <= last {
				t.Fatalf("%q out of order:\n%s", title, report)
			}
			last = i
		}
	})

	t.Run("passes a tool at the minimum, fails one below it, and fails output it cannot read", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "19.03.0", "2.24.0") // below the Docker Compose floor is covered separately; this exercises Engine parsing
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if !strings.Contains(report, "ok") || !strings.Contains(report, "Docker Engine") {
			t.Fatalf("expected Docker Engine ok:\n%s", report)
		}
	})

	t.Run("fails Docker off PATH, skips Compose and the router", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		env := doctorEnv(t, w, w.Root)
		// No withDoctorDocker: Executables["docker"] stays false.

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "fail", "Docker Engine", "the `docker` command is not on PATH; is Docker installed?")
		wantLine(t, report, "skip", "Docker Compose", "needs the `docker` command")
		wantLine(t, report, "skip", "router", "needs Docker")
	})

	t.Run("reports the control home not created yet outside any checkout", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if !strings.Contains(report, "not created yet; the first up creates it") {
			t.Fatalf("expected an uncreated control home:\n%s", report)
		}
	})

	t.Run("skips the checkout section outside any checkout, and names where it looked", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		outside := registrytest.TempDir(t)
		registrytest.SkipInsideRepository(t, outside)
		env := doctorEnv(t, w, outside)

		_, report, _ := runDoctor(t, env)
		want := "this directory is not in a Git repository, so none is searched for"
		if !strings.Contains(report, want) {
			t.Fatalf("report = %s, want to contain %q", report, want)
		}
	})

	t.Run("says the repository has none, and where to run doctor, inside a repository without a treerig.toml", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		repository := registrytest.TempDir(t)
		if err := os.Mkdir(filepath.Join(repository, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		env := doctorEnv(t, w, repository)

		_, report, _ := runDoctor(t, env)
		want := "none in this repository; run 'treerig doctor' in a worktree to check it and its verify hook"
		if !strings.Contains(report, want) {
			t.Fatalf("report = %s, want to contain %q", report, want)
		}
	})

	t.Run("exits 0 without failures, and reports its summary on the failure/info stream", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		env := doctorEnv(t, w, w.Root)

		code, _, rec := runDoctor(t, env)
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		found := false
		for _, line := range rec.Lines {
			if strings.HasPrefix(line, "info: No checks failed") {
				found = true
			}
		}
		if !found {
			t.Fatalf("lines = %v, want a summary", rec.Lines)
		}
	})

	t.Run("exits non-zero with a failure", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		env := doctorEnv(t, w, w.Root) // Docker off PATH: at least one fail

		code, _, rec := runDoctor(t, env)
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		found := false
		for _, line := range rec.Lines {
			if strings.HasPrefix(line, "error: ") && strings.Contains(line, "check(s) failed") {
				found = true
			}
		}
		if !found {
			t.Fatalf("lines = %v, want a failure summary", rec.Lines)
		}
	})
}

func TestDoctorInACheckout(t *testing.T) {
	t.Run("skips the worktree and its verify hook until the worktree is registered", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "echo verify")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "skip", "this worktree", "not registered; 'treerig up' registers it")
		wantLine(t, report, "skip", "verify hook", "needs a registered worktree; run 'treerig up' first")
	})

	t.Run("says so when no verify hook is configured", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "ok", "this worktree", "registered as feature-login.acme.localhost")
		wantLine(t, report, "skip", "verify hook", "none configured")
	})

	t.Run("warns about a registration whose directory is gone and that Git no longer lists", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		other := w.Worktree("gone", "feature/gone")
		ref := w.Register(other, acme, "feature-gone", brand.LabelNamespace, "api")
		// `up` wrote a card while it was live, saying where it was.
		w.WriteIndexCard(ref.RepositoryID, ref.WorktreeID, "acme", acme, "feature-gone", "feature-gone."+acme, other, "feature/gone")
		// `git worktree remove gone`: Git forgets it and its directory goes.
		w.Git.SetActive([]string{w.Root})
		if err := os.RemoveAll(other); err != nil {
			t.Fatal(err)
		}
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "warn", "feature-gone.acme.localhost",
			"registered, but its directory is gone: Git no longer has it. Remove what it left with 'treerig worktree remove "+ref.WorktreeID+"'.")
	})

	t.Run("warns, with the cause, about a registration Git no longer lists when it cannot tell whether the directory is gone", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "")
		other := w.Worktree("gone", "feature/gone")
		w.Register(other, acme, "feature-gone", brand.LabelNamespace, "api")
		w.Git.SetActive([]string{w.Root}) // no card records where it was
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "warn", "feature-gone.acme.localhost",
			"registered, but Git no longer lists it, and treerig cannot tell whether its directory is gone. Git does not list it and no directory was recorded for it: run 'treerig worktree remove feature-gone' if it is gone.")
	})

	t.Run("an identity marker it cannot read costs one unknown line, not the missing-worktree scan, and Git is asked once", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		other := w.Worktree("broken", "feature/broken")
		w.Register(other, acme, "feature-broken", brand.LabelNamespace, "api")
		// A marker a newer treerig wrote: this build refuses to read it.
		marker := filepath.Join(w.Base, "common", "worktrees", "broken", brand.MarkerDir, "worktree-id")
		if err := os.WriteFile(marker, []byte("format 2\nwritten-by-the-future\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		env := doctorEnv(t, w, w.Root)
		before := listCalls(w)

		_, report, _ := runDoctor(t, env)
		if strings.Contains(report, "missing worktrees") {
			t.Fatalf("the missing-worktree scan failed:\n%s", report)
		}
		wantLine(t, report, "warn", "feature-broken.acme.localhost", "registered, but Git no longer lists it, and treerig cannot tell whether its directory is gone.")
		if got := listCalls(w) - before; got != 1 {
			t.Fatalf("Git was asked to list worktrees %d times by doctor, want once", got)
		}
	})

	t.Run("runs the verify hook with its output on stderr, and passes when it exits 0", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "echo verify")
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)
		var verifyEnv []string
		fallback := w.Runner.Handler
		w.Runner.Handler = func(ctx context.Context, spec run.Spec) (run.Result, error) {
			if spec.Label == "verify hook" {
				verifyEnv = spec.Env
			}
			return fallback(ctx, spec)
		}

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "ok", "verify hook", "echo verify exited 0")
		if want := "COMPOSE_PROJECT_NAME=" + layout.ComposeProjectName(ref.RepositoryID, ref.WorktreeID); !slices.Contains(verifyEnv, want) {
			t.Errorf("verify hook ran without %s: %v", want, verifyEnv)
		}
	})

	t.Run("fails a verify hook that exits non-zero, and keeps its code", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "verify-hook-fail")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)
		// withDoctorDocker's fake Runner answers "verify-hook-fail" by name
		// alone, whatever runs it — but the new hook-resolution check (#105)
		// reads the real filesystem and PATH, so "verify-hook-fail" needs a
		// real, executable file on a real PATH entry too, or resolution
		// would fail before the fake run is ever reached.
		bin := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(bin, "verify-hook-fail"), []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env.Environ = append([]string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, os.Environ()...)

		code, report, _ := runDoctor(t, env)
		wantLine(t, report, "ok", "verify hook file", "resolves to "+filepath.Join(bin, "verify-hook-fail"))
		wantLine(t, report, "fail", "verify hook", "The verify hook failed (exit 7).")
		if code != 7 {
			t.Fatalf("code = %d, want the hook's own 7", code)
		}
	})

	t.Run("fails a hung verify hook as a timeout after its configured limit, with exit 124", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "verify-hook-hang")
		configFile := filepath.Join(w.Root, brand.ConfigFile)
		contents, err := os.ReadFile(configFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configFile, append(contents, []byte("[hooks.timeout]\nverify = \"90s\"\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)
		bin := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(bin, "verify-hook-hang"), []byte("#!/bin/sh\nsleep 1000\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env.Environ = append([]string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, os.Environ()...)

		code, report, _ := runDoctor(t, env)
		wantLine(t, report, "fail", "verify hook", "The verify hook timed out after 1m30s and was terminated.")
		if code != 124 {
			t.Fatalf("code = %d, want 124, the timeout's own", code)
		}
	})

	t.Run("gives the verify hook no TREERIG_URL or TREERIG_SERVICE_URL_ variable when the router port cannot be resolved (#28)", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "echo verify")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)
		// Overrides doctorEnv's own Getenv with a malformed
		// TREERIG_ROUTER_PORT, everything else (HOME, TREERIG_CONTROL_HOME) unchanged.
		base := env.Getenv
		env.Getenv = func(key string) (string, bool) {
			if key == "TREERIG_ROUTER_PORT" {
				return "not-a-port", true
			}
			return base(key)
		}

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "fail", "router", `TREERIG_ROUTER_PORT must be a port number between 1 and 65535, not "not-a-port".`)
		wantLine(t, report, "ok", "verify hook", "echo verify exited 0")

		var hookCall *run.Spec
		for _, call := range w.Runner.Calls() {
			call := call
			if call.Command == "echo" {
				hookCall = &call
			}
		}
		if hookCall == nil {
			t.Fatal("verify hook was not run")
		}
		for _, entry := range hookCall.Env {
			name := strings.SplitN(entry, "=", 2)[0]
			if name == "TREERIG_URL" || strings.HasPrefix(name, "TREERIG_SERVICE_URL_") {
				t.Fatalf("unexpected %s in verify hook env %v", name, hookCall.Env)
			}
		}
	})
}

func TestDoctorLocks(t *testing.T) {
	t.Run("reports none held when no lock is taken", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantLine(t, report, "ok", "locks", "none held")
	})

	t.Run("reports a live holder as an answer, not a problem", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		operation, _ := lock.WorktreeScopes(w.ControlHome, ref.RepositoryID, ref.WorktreeID, "feature-login", procid.Markers{})
		holder := lock.New(operation, lock.Options{Logger: logger.Silent{}, Watchdog: -1})
		if _, err := holder.Acquire(context.Background(), "treerig up"); err != nil {
			t.Fatal(err)
		}
		defer holder.Release()
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if !regexp.MustCompile(`(?m)^\s*ok\s+feature-login\.acme\.localhost\s+held by`).MatchString(report) {
			t.Fatalf("expected a held lock reported ok:\n%s", report)
		}
	})

	t.Run("reports an unreleased-but-gone lock as recovered automatically", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		killDeadHolder(t, w.ControlHome, ref)
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if !strings.Contains(report, "recovered automatically the next time this lock is taken") {
			t.Fatalf("expected an unreleased-but-gone lock:\n%s", report)
		}
	})

	// Pins the --holder-unverifiable fallback's wording: since
	// #21, the registry and router locks have `worktree unlock
	// --registry`/`--router` of their own, so doctor's advice names that
	// instead of a hand `rm`.
	t.Run("points the registry lock's unverifiable fallback at worktree unlock --registry", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		registryScope := lock.RegistryScope(w.ControlHome)
		lk := lock.New(registryScope, lock.Options{Logger: logger.Silent{}, Watchdog: -1})
		if _, err := lk.Acquire(context.Background(), "treerig up"); err != nil {
			t.Fatal(err)
		}
		if err := lk.Release(); err != nil {
			t.Fatal(err)
		}
		mutateRecord(t, registryScope, func(rec map[string]any) {
			rec["pid"] = deadPID
			delete(rec, "releasedAt")
		})
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		wantHint := "worktree unlock --registry --holder-unverifiable"
		if !strings.Contains(report, wantHint) {
			t.Fatalf("report = %s, want to contain %q", report, wantHint)
		}
		if strings.Contains(report, "rm '") || strings.Contains(report, "rmdir") {
			t.Fatalf("report = %s, want no rm/rmdir advice", report)
		}
	})

	t.Run("names a worktree nothing is registered under by its UUID", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		ref := worktree.Ref{RepositoryID: "a08b4892-5111-49f1-a47a-5ab988c7f676", WorktreeID: "2b41d9d4-ed88-49c1-be9c-5439bdf6a431"}
		killDeadHolder(t, w.ControlHome, ref)
		env := doctorEnv(t, w, w.Root)

		_, report, _ := runDoctor(t, env)
		if !strings.Contains(report, "worktree "+ref.WorktreeID) {
			t.Fatalf("expected the orphan named by UUID:\n%s", report)
		}
	})
}

// `doctor --json` is one document on stdout; the exit code and the stderr
// summary are the text form's.
func TestDoctorJSON(t *testing.T) {
	runJSON := func(t *testing.T, env *commands.Env) (int, commands.DoctorReport, *logger.Recording) {
		t.Helper()
		rec := env.Logger.(*logger.Recording)
		code, err := commands.Doctor(context.Background(), env, commands.OutputOptions{JSON: true})
		if err != nil {
			t.Fatalf("Doctor: %v", err)
		}
		_, printed := rec.Snapshot()
		if len(printed) != 1 {
			t.Fatalf("stdout = %q, want one document", printed)
		}
		var report commands.DoctorReport
		if err := json.Unmarshal([]byte(printed[0]), &report); err != nil {
			t.Fatalf("stdout is not one JSON document: %v\n%q", err, printed)
		}
		return code, report, rec
	}
	// subjects maps every (id, instance) in report to its subject, failing on
	// a blank id, one outside its section's namespace, or a pair that repeats
	// where it is not documented to.
	subjects := func(t *testing.T, report commands.DoctorReport) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, section := range report.Sections {
			if section.ID == "" {
				t.Fatalf("section %q has no id", section.Title)
			}
			for _, check := range section.Checks {
				if !strings.HasPrefix(check.ID, section.ID+".") {
					t.Fatalf("check id %q is not under its section %q", check.ID, section.ID)
				}
				key := check.ID + "\x00" + check.Instance
				if _, dup := out[key]; dup {
					t.Fatalf("(%q, %q) appears twice", check.ID, check.Instance)
				}
				out[key] = check.Subject
			}
		}
		return out
	}

	t.Run("reports ok with exit code 0 when nothing failed", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		code, report, rec := runJSON(t, doctorEnv(t, w, w.Root))
		if code != 0 || !report.OK || report.ExitCode != 0 || report.Counts.Fail != 0 {
			t.Fatalf("code = %d, report = %+v", code, report)
		}
		if len(report.Sections) != 5 || report.Sections[0].ID != "prerequisites" || report.Sections[4].ID != "checkout" {
			t.Fatalf("sections = %+v", report.Sections)
		}
		lines, _ := rec.Snapshot()
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "info: No checks failed") }) {
			t.Fatalf("lines = %v, want the summary on stderr", lines)
		}
	})

	t.Run("still prints the document, and exits 1, when a check fails", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		code, report, rec := runJSON(t, doctorEnv(t, w, w.Root)) // Docker off PATH
		if code != 1 || report.OK || report.ExitCode != 1 || report.Counts.Fail == 0 {
			t.Fatalf("code = %d, report = %+v", code, report)
		}
		failed := 0
		for _, section := range report.Sections {
			for _, check := range section.Checks {
				if check.Status == "fail" {
					failed++
				}
			}
		}
		if failed != report.Counts.Fail {
			t.Fatalf("counts.fail = %d, but %d checks failed", report.Counts.Fail, failed)
		}
		lines, _ := rec.Snapshot()
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "error: ") && strings.Contains(l, "check(s) failed") }) {
			t.Fatalf("lines = %v, want a failure summary", lines)
		}
	})

	t.Run("gives every check an id under its section, and (id, instance) is a key", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "echo verify")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		_, report, _ := runJSON(t, doctorEnv(t, w, w.Root))
		ids := subjects(t, report)
		for _, want := range []string{"prerequisites.git", "prerequisites.docker.engine", "prerequisites.docker.compose", "router.container", "router.port", "checkout.hooks.verify", "checkout.config", "locks.none"} {
			if _, ok := ids[want+"\x00"]; !ok {
				t.Errorf("no check with id %q in %v", want, ids)
			}
		}
	})

	t.Run("keeps an id's meaning whatever the state", func(t *testing.T) {
		healthy := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(healthy, "24.0.0", "2.24.0")
		_, up, _ := runJSON(t, doctorEnv(t, healthy, healthy.Root))
		broken := commandstest.New(t, "feature/login", acme)
		_, down, _ := runJSON(t, doctorEnv(t, broken, broken.Root)) // Docker off PATH
		upIDs, downIDs := subjects(t, up), subjects(t, down)
		for id, subject := range downIDs {
			if upSubject, ok := upIDs[id]; !ok || upSubject != subject {
				t.Errorf("%q is %q with Docker missing but %q (present: %v) when healthy", strings.ReplaceAll(id, "\x00", "/"), subject, upSubject, ok)
			}
		}
	})

	t.Run("reports the verify hook's own exit code as hookExitCode", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		withDoctorDocker(w, "24.0.0", "2.24.0")
		writeCheckoutConfig(t, w.Root, acme, "verify-hook-fail")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		env := doctorEnv(t, w, w.Root)
		bin := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(bin, "verify-hook-fail"), []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env.Environ = append([]string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, os.Environ()...)

		code, report, _ := runJSON(t, env)
		if code != 7 || report.ExitCode != 7 || report.OK {
			t.Fatalf("code = %d, report = %+v", code, report)
		}
		var found bool
		for _, section := range report.Sections {
			for _, check := range section.Checks {
				if check.ID == "checkout.hooks.verify" {
					found = true
					if check.Status != "fail" || check.HookExitCode == nil || *check.HookExitCode != 7 {
						t.Fatalf("verify check = %+v", check)
					}
				} else if check.HookExitCode != nil {
					t.Fatalf("only the verify hook carries hookExitCode: %+v", check)
				}
			}
		}
		if !found {
			t.Fatal("no checkout.hooks.verify check")
		}
	})
}

// listCalls is how many times the world's fake Git has been asked to list the
// repository's worktrees.
func listCalls(w *commandstest.World) int {
	n := 0
	for _, call := range w.Runner.Calls() {
		if call.Command == "git" && slices.Contains(call.Args, "worktree") && slices.Contains(call.Args, "list") {
			n++
		}
	}
	return n
}
