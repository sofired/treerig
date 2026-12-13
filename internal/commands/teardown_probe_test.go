package commands_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/sofired/treerig/internal/binstore"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/run/fakerun"
)

// probeRefusal is a refusal of the gate for a probe, as the exact message.
func probeRefusal(target, detail string) string { return teardownRefusal(target, detail) }

// The probe decides from the child's stdout and how it ended, and nothing else
// (docs/design/teardown.md, "The probe", outcome table).
func TestTeardownProbe(t *testing.T) {
	const thisWorktree = "this worktree"
	again := func(f *gateFixture) string {
		return "`treerig teardown pin --file " + f.file + " --sha256 " + f.digest + " --release my-build`"
	}
	for _, tc := range []struct {
		name  string
		probe run.Result
		// want is "stable", "old" (a 0.1.x pin: the exec happens) or the
		// refusal's reason and next step (a function of the fixture).
		want func(f *gateFixture) string
	}{
		{"contract 1 takes the stable form", run.Result{Stdout: "treerig-teardown-run 1\n"}, func(*gateFixture) string { return "stable" }},
		{"contract 1 ignores stderr", run.Result{Stdout: "treerig-teardown-run 1\n", Stderr: "noise"}, func(*gateFixture) string { return "stable" }},
		{"a clean exit 1 with no output is a 0.1.x release", run.Result{ExitCode: 1, Stderr: "Error: unknown flag: --contract\n"}, func(*gateFixture) string { return "old" }},
		{"a clean exit 1 with other output is a 0.1.x release", run.Result{ExitCode: 1, Stdout: "usage: treerig\n"}, func(*gateFixture) string { return "old" }},
		{"a higher number is refused as newer", run.Result{Stdout: "treerig-teardown-run 2\n"}, func(*gateFixture) string {
			return "the pinned teardown binary is newer than this treerig (removal contract 2; this build knows 1). Update treerig and run it again, or pin a release this build knows: `treerig teardown pin --release <version>`."
		}},
		{"a higher number is refused whatever the exit code and the lines after it", run.Result{ExitCode: 3, Stdout: "treerig-teardown-run 17\nmore\n"}, func(*gateFixture) string {
			return "the pinned teardown binary is newer than this treerig (removal contract 17; this build knows 1). Update treerig and run it again, or pin a release this build knows: `treerig teardown pin --release <version>`."
		}},
		{"a higher number with exit 1 never takes the 0.1.x path", run.Result{ExitCode: 1, Stdout: "treerig-teardown-run 2\n"}, func(*gateFixture) string {
			return "the pinned teardown binary is newer than this treerig (removal contract 2; this build knows 1). Update treerig and run it again, or pin a release this build knows: `treerig teardown pin --release <version>`."
		}},
		{"a timeout", run.Result{TimedOut: true, ExitCode: 1, Stdout: "treerig-teardown-run 1\n"}, func(f *gateFixture) string {
			return "the pinned teardown binary " + f.stored(f.digest) + " did not answer `teardown run --contract` within 30 seconds, so treerig cannot tell which removal contract it speaks. Nothing was removed, and it is safe to run this again. If it keeps happening, pin it again with " + again(f) + "."
		}},
		{"output past the cap", run.Result{OutputOverflow: true, ExitCode: 1, Stdout: "treerig-teardown-run 1\n"}, func(f *gateFixture) string {
			return unrecognised(f, "it printed more than 4 KB and was stopped", again(f))
		}},
		{"death by a signal, whatever it printed", run.Result{Signal: syscall.SIGSEGV, ExitCode: 139, Stdout: "treerig-teardown-run 2\n"}, func(f *gateFixture) string {
			return unrecognised(f, "it was ended by SIGSEGV", again(f))
		}},
		{"the contract-1 line with another exit code", run.Result{ExitCode: 3, Stdout: "treerig-teardown-run 1\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 3 and printed "treerig-teardown-run 1"`, again(f))
		}},
		{"the contract-1 line with exit 1", run.Result{ExitCode: 1, Stdout: "treerig-teardown-run 1\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 1 and printed "treerig-teardown-run 1"`, again(f))
		}},
		{"the contract-1 line and more lines", run.Result{Stdout: "treerig-teardown-run 1\nextra\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "treerig-teardown-run 1"`, again(f))
		}},
		{"the contract-1 line without its newline", run.Result{Stdout: "treerig-teardown-run 1"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "treerig-teardown-run 1"`, again(f))
		}},
		{"another exit code with no output", run.Result{ExitCode: 2}, func(f *gateFixture) string {
			return unrecognised(f, "it exited with code 2 and printed nothing", again(f))
		}},
		{"an exit 0 with other output", run.Result{Stdout: "hello\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "hello"`, again(f))
		}},
		{"the prefix with a number that is not an integer above 1", run.Result{ExitCode: 1, Stdout: "treerig-teardown-run two\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 1 and printed "treerig-teardown-run two"`, again(f))
		}},
		{"the prefix with zero", run.Result{ExitCode: 1, Stdout: "treerig-teardown-run 0\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 1 and printed "treerig-teardown-run 0"`, again(f))
		}},
		{"the prefix with a leading zero", run.Result{Stdout: "treerig-teardown-run 02\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "treerig-teardown-run 02"`, again(f))
		}},
		{"the prefix with trailing text", run.Result{Stdout: "treerig-teardown-run 2 extra\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "treerig-teardown-run 2 extra"`, again(f))
		}},
		{"a number too large to hold", run.Result{Stdout: "treerig-teardown-run 99999999999999999999999\n"}, func(f *gateFixture) string {
			return unrecognised(f, `it exited with code 0 and printed "treerig-teardown-run 99999999999999999999999"`, again(f))
		}},
		{"output that only resembles the prefix, with exit 1, is a 0.1.x release", run.Result{ExitCode: 1, Stdout: "treerig-teardown-runner failed\n"}, func(*gateFixture) string { return "old" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGateFixture(t)
			f.pinnedFile(t)
			f.probe = tc.probe
			err := f.remove(commands.RemoveOptions{Yes: true})
			want := tc.want(f)
			switch want {
			case "stable", "old":
				if !errors.Is(err, errExecStopped) || len(f.calls) != 1 {
					t.Fatalf("err = %v, exec calls = %d; want the pin run", err, len(f.calls))
				}
				argv := strings.Join(f.calls[0].argv, " ")
				if (want == "stable") != strings.HasPrefix(argv, "trig teardown run") {
					t.Fatalf("argv = %q for the %s form", argv, want)
				}
			default:
				full := probeRefusal(thisWorktree, want)
				if strings.Contains(want, "did not answer") {
					// The timeout's own ending, in place of the template's.
					full = "Refusing to remove " + thisWorktree + ": " + want
				}
				wantRefusal(t, err, full)
				if len(f.calls) != 0 || len(f.chdirs) != 0 {
					t.Fatalf("exec calls %v, chdirs %v; a refusal removes nothing and runs nothing", f.calls, f.chdirs)
				}
			}
			if len(f.probes) != 1 {
				t.Fatalf("probes = %d, want exactly one per removal", len(f.probes))
			}
		})
	}

	t.Run("an answer is never stored: the pin is asked again on the next removal", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		for i := 0; i < 2; i++ {
			if err := f.remove(commands.RemoveOptions{Yes: true}); !errors.Is(err, errExecStopped) {
				t.Fatal(err)
			}
		}
		if len(f.probes) != 2 {
			t.Fatalf("probes = %d, want one per removal", len(f.probes))
		}
	})

	t.Run("a probe that is not answered is not retried within a removal, and is asked again on the next", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.probe = run.Result{TimedOut: true}
		for i := 0; i < 2; i++ {
			err := f.remove(commands.RemoveOptions{Yes: true})
			if err == nil || errors.Is(err, errExecStopped) || !strings.Contains(err.Error(), "did not answer") {
				t.Fatalf("removal %d: err = %v, want the timeout refusal", i+1, err)
			}
		}
		if len(f.probes) != 2 || len(f.calls) != 0 {
			t.Fatalf("probes = %d, exec calls = %d; want one probe per removal and no exec", len(f.probes), len(f.calls))
		}
	})

	t.Run("is run through the verified descriptor with the design's bounds, from the pin store, and never asks --help", func(t *testing.T) {
		f := newGateFixture(t)
		digest := f.pinnedFile(t)
		if err := f.remove(commands.RemoveOptions{Yes: true}); !errors.Is(err, errExecStopped) {
			t.Fatal(err)
		}
		spec := f.probes[0]
		if strings.Join(spec.Args, " ") != "teardown run --contract" {
			t.Fatalf("probe args = %q", spec.Args)
		}
		if runtime.GOOS == "linux" {
			if !strings.HasPrefix(spec.Command, "/proc/self/fd/") || spec.Command != f.calls[0].path {
				t.Fatalf("probe command = %q, exec path = %q; want the same descriptor", spec.Command, f.calls[0].path)
			}
		} else if spec.Command != f.stored(digest) {
			t.Fatalf("probe command = %q", spec.Command)
		}
		if spec.Dir != f.control.TeardownDir || spec.Timeout != 30e9 || spec.OutputLimit != 4096 || spec.KillAfter != 2e9 ||
			!spec.AllowFailure || spec.Input != nil || spec.Output != run.Capture {
			t.Fatalf("probe spec = %+v", spec)
		}
	})

	t.Run("the probe's environment is a named list: no GIT_*, XDG_*, loader or Go variables", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.env.Environ = []string{
			"PATH=/usr/bin", "HOME=/h", "TMPDIR=/t", "LANG=C.UTF-8", "LC_TIME=de_DE", "LC_ALL=de_DE", "LC_COLLATE=x",
			"TREERIG_HOME=/th", "TREERIG_CONTROL_HOME=/tc", "TREERIG_DEBUG=1", "TREERIG_OTHER=1",
			"GIT_DIR=/g", "GIT_OPTIONAL_LOCKS=1", "XDG_CONFIG_HOME=/x", "LD_PRELOAD=/x.so", "DYLD_INSERT_LIBRARIES=/y", "GODEBUG=x=1", "GOFLAGS=-mod=mod", "SECRET=1",
		}
		if err := f.remove(commands.RemoveOptions{Yes: true}); !errors.Is(err, errExecStopped) {
			t.Fatal(err)
		}
		want := "PATH=/usr/bin HOME=/h TMPDIR=/t LANG=C.UTF-8 LC_TIME=de_DE LC_COLLATE=x TREERIG_HOME=/th TREERIG_CONTROL_HOME=/tc LC_ALL=C"
		if got := strings.Join(f.probes[0].Env, " "); got != want {
			t.Fatalf("probe env = %q\nwant       %q", got, want)
		}
		if len(f.probes[0].Env) == 0 {
			t.Fatal("a nil Env would hand the probe this process's own")
		}
	})

	t.Run("a probe that cannot be started reuses the exec's refusals, one wording per cause", func(t *testing.T) {
		const generic = "could not run the pinned teardown binary %s (%s). Pin it again with %s."
		const noexec = "could not run the pinned teardown binary %s (%s). If the filesystem holding the control home (%s) cannot run programs, remount it with exec, or move the control home with TREERIG_CONTROL_HOME."
		const noProc = "could not run the pinned teardown binary %s (no such file or directory). treerig runs the file it verified through /proc/self/fd, and /proc is not available to this process; mount /proc, or run treerig where /proc is available."
		for _, tc := range []struct {
			code, detail string
			want         func(f *gateFixture) string
		}{
			{"EACCES", "is not executable (EACCES).", func(f *gateFixture) string {
				return fmt.Sprintf(noexec, f.stored(f.digest), "permission denied", f.control.ControlHome)
			}},
			{"ENOEXEC", "is not a valid executable (ENOEXEC).", func(f *gateFixture) string {
				return fmt.Sprintf(noexec, f.stored(f.digest), "exec format error", f.control.ControlHome)
			}},
			{"ENOENT", "does not exist (ENOENT).", func(f *gateFixture) string { return fmt.Sprintf(noProc, f.stored(f.digest)) }},
			// A code nothing maps, and no code at all: the generic row, with
			// the start error's own detail.
			{"EPERM", "failed to spawn (operation not permitted).", func(f *gateFixture) string {
				return fmt.Sprintf(generic, f.stored(f.digest), "failed to spawn (operation not permitted)", pinAgainFor(f))
			}},
			{"", "failed to spawn: fork/exec: resource temporarily unavailable.", func(f *gateFixture) string {
				return fmt.Sprintf(generic, f.stored(f.digest), "failed to spawn: fork/exec: resource temporarily unavailable", pinAgainFor(f))
			}},
		} {
			f := newGateFixture(t)
			f.pinnedFile(t)
			f.probeErr = &run.StartError{Command: "/proc/self/fd/9", Code: tc.code, Detail: tc.detail, ExitCode: 126}
			wantRefusal(t, f.remove(commands.RemoveOptions{Yes: true}), teardownRefusal("this worktree", tc.want(f)))
			if len(f.calls) != 0 {
				t.Errorf("%q: exec calls %v", tc.code, f.calls)
			}
		}
	})

	t.Run("a probe that started but would not stop is refused as such, not as a failure to run", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.probeErr = errors.New("The teardown probe left processes running (process group 42) after 5s; stop them with kill -KILL -42.")
		wantRefusal(t, f.remove(commands.RemoveOptions{Yes: true}), "Refusing to remove this worktree: the pinned teardown binary "+f.stored(f.digest)+
			" did not finish `teardown run --contract` cleanly (The teardown probe left processes running (process group 42) after 5s; stop them with kill -KILL -42). Nothing was removed.")
		if len(f.calls) != 0 {
			t.Errorf("exec calls %v", f.calls)
		}
	})

	t.Run("an Env with no arguments is refused before the probe", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.env.Args = nil
		err := f.remove(commands.RemoveOptions{Yes: true})
		if err == nil || !strings.Contains(err.Error(), "this process has no arguments to pass it") || len(f.probes) != 0 || len(f.calls) != 0 {
			t.Fatalf("err = %v, probes %d, exec calls %v; want the refusal before any probe", err, len(f.probes), f.calls)
		}
	})

	t.Run("a cancelled context stops the gate, not a refusal", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		ctx, cancel := context.WithCancelCause(context.Background())
		f.probeErr = errors.New("cancelled")
		f.env.Runner = &cancellingRunner{Runner: f.env.Runner, cancel: func() { cancel(context.Canceled) }}
		err := commands.Remove(ctx, f.env, commands.RemoveOptions{Yes: true, Version: "0.0.0-dev"})
		if !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls %v", err, f.calls)
		}
	})

	t.Run("a signal that lands after the probe answered stops the gate before the exec", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		ctx, cancel := context.WithCancelCause(context.Background())
		f.env.Runner = &cancellingRunner{Runner: f.env.Runner, cancel: func() { cancel(context.Canceled) }, after: true}
		err := commands.Remove(ctx, f.env, commands.RemoveOptions{Yes: true, Version: "0.0.0-dev"})
		if !errors.Is(err, context.Canceled) || len(f.calls) != 0 || len(f.probes) != 1 {
			t.Fatalf("err = %v, exec calls %v, probes %d; want the probe answered and no exec", err, f.calls, len(f.probes))
		}
	})

	t.Run("a contract-1 pin refuses --domain and --label-namespace before the exec", func(t *testing.T) {
		for _, tc := range []struct {
			options commands.RemoveOptions
			detail  string
		}{
			{commands.RemoveOptions{Identifier: "feature-login", Domain: "acme.localhost"}, "the pinned teardown binary does not take `--domain`. Name the worktree by its UUID or host instead."},
			{commands.RemoveOptions{Identifier: "feature-login", LabelNamespace: "dev.example"}, "the pinned teardown binary does not take `--label-namespace`; it reads the label namespace from the registration. Run the removal without it."},
		} {
			f := newGateFixture(t)
			f.pinnedFile(t)
			wantRefusal(t, f.remove(tc.options), teardownRefusal("the worktree feature-login", tc.detail))
			if len(f.calls) != 0 {
				t.Fatalf("exec calls %v", f.calls)
			}
		}
	})

	t.Run("a release build with no pin and the relocated --dev-teardown build still accept both flags, and never probe", func(t *testing.T) {
		f := newGateFixture(t)
		f.execErr = nil
		_ = f.remove(commands.RemoveOptions{Identifier: "x", Domain: "acme.localhost", LabelNamespace: "dev.example", Yes: true, Version: "0.1.0-rc.3"})
		if len(f.probes) != 0 || len(f.calls) != 1 || !strings.Contains(strings.Join(f.calls[0].argv, " "), "worktree remove") {
			t.Fatalf("probes %d, exec calls %+v; want the relocation, with the caller's argv, and no probe", len(f.probes), f.calls)
		}
	})
}

// pinAgainFor is the command that pins f's file pin again.
func pinAgainFor(f *gateFixture) string {
	return "`treerig teardown pin --file " + f.file + " --sha256 " + f.digest + " --release my-build`"
}

// unrecognised is the refusal for a probe answer treerig does not recognise.
func unrecognised(f *gateFixture, how, again string) string {
	return "the pinned teardown binary " + f.stored(f.digest) + " gave an answer to `teardown run --contract` that treerig does not recognise (" + how + "). Pin it again with " + again + "."
}

// cancellingRunner cancels the context as the probe starts (or, with after,
// once it has answered) and otherwise answers as its Runner does.
type cancellingRunner struct {
	run.Runner
	cancel func()
	after  bool
}

// Run cancels, before or after delegating.
func (r *cancellingRunner) Run(ctx context.Context, spec run.Spec) (run.Result, error) {
	if !r.after {
		r.cancel()
		return r.Runner.Run(ctx, spec)
	}
	result, err := r.Runner.Run(ctx, spec)
	r.cancel()
	return result, err
}

// registerWorktree makes slug a worktree this machine has registered, of a
// repository whose main worktree is <dir>/repo, with a treerig.toml there when
// withConfig. It returns the registration's UUID, the worktree's directory and
// the main worktree's.
func (f *gateFixture) registerWorktree(t *testing.T, slug, domain string, withConfig bool) (uuid, root, main string) {
	t.Helper()
	main = filepath.Join(f.dir, "repo")
	common := filepath.Join(main, ".git")
	root = filepath.Join(f.dir, "wt-"+slug)
	for _, dir := range []string{common, filepath.Join(common, "worktrees", "wt-"+slug), root} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if withConfig {
		if err := os.WriteFile(filepath.Join(main, "treerig.toml"), []byte("[project]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.git.Add(root, "feature", common)
	f.log.Lines = nil
	identities := registry.NewIdentityService(root, f.env.Runner, nil)
	identity, err := registrytest.Register(context.Background(), f.control.ControlHome, identities, root, domain, slug, nil, "complete")
	if err != nil {
		t.Fatal(err)
	}
	err = card.WriteIndexCard(f.control.ControlHome, identity.RepositoryID, identity.WorktreeID, card.IndexCard{
		Project: "acme", LabelNamespace: brand.LabelNamespace, Services: []card.IndexService{}, Domain: domain, Slug: slug, Host: slug + "." + domain, Root: root, Branch: "feature", UpdatedAt: "2026-01-01T00:00:00.000Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	return identity.WorktreeID, root, main
}

// A 0.1.x pin gets `worktree remove <uuid>` from the target's main worktree,
// with --config (docs/design/teardown.md, "The 0.1.x fallback").
func TestTeardownGateOldPin(t *testing.T) {
	oldPin := func(f *gateFixture) {
		f.pinnedFile(t)
		f.probe = run.Result{ExitCode: 1, Stderr: "Error: unknown flag: --contract\n"}
	}

	t.Run("resolves a registered worktree to its UUID, runs from its main worktree with --config, and keeps only --yes and --label-namespace", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		uuid, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.env.Args = []string{"trig", "worktree", "remove", "--domain", "acme.localhost", "-v", "feature-login"}
		f.env.Verbose = true
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login", Domain: "acme.localhost", LabelNamespace: "dev.example", Yes: true})
		if !errors.Is(err, errExecStopped) || len(f.calls) != 1 {
			t.Fatalf("err = %v, exec calls %d", err, len(f.calls))
		}
		want := "trig worktree remove --yes --label-namespace dev.example --config " + filepath.Join(main, "treerig.toml") + " " + uuid
		if got := strings.Join(f.calls[0].argv, " "); got != want {
			t.Fatalf("argv = %q\nwant   %q", got, want)
		}
		if len(f.chdirs) != 1 || f.chdirs[0] != main {
			t.Fatalf("chdirs = %v, want the main worktree %s", f.chdirs, main)
		}
	})

	t.Run("a --config the user gave wins, made absolute against the original working directory", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		uuid, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.env.ConfigPath = "conf/treerig.toml"
		_ = f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		if got, want := strings.Join(f.calls[0].argv, " "), "trig worktree remove --config "+filepath.Join(f.dir, "conf", "treerig.toml")+" "+uuid; got != want || f.chdirs[0] != main {
			t.Fatalf("argv = %q (chdirs %v), want %q from %s", got, f.chdirs, want, main)
		}
	})

	t.Run("with no name, the worktree it runs in", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		uuid, root, main := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.env.Cwd = root
		_ = f.remove(commands.RemoveOptions{Yes: true})
		if len(f.calls) != 1 || !strings.HasSuffix(strings.Join(f.calls[0].argv, " "), " "+uuid) || f.chdirs[0] != main {
			t.Fatalf("exec calls %+v, chdirs %v", f.calls, f.chdirs)
		}
	})

	t.Run("--domain narrows a slug registered under two domains, and is then dropped", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		first, _, _ := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		// A second worktree of another repository, same slug, other domain.
		f.dir = filepath.Join(f.dir, "other")
		if err := os.MkdirAll(f.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		second, _, _ := f.registerWorktree(t, "feature-login", "other.localhost", true)
		f.env.Cwd = f.dir
		for domain, want := range map[string]string{"acme.localhost": first, "other.localhost": second} {
			f.calls = nil
			_ = f.remove(commands.RemoveOptions{Identifier: "feature-login", Domain: domain})
			if len(f.calls) != 1 || slices.Contains(f.calls[0].argv, "--domain") || !strings.HasSuffix(strings.Join(f.calls[0].argv, " "), " "+want) {
				t.Fatalf("--domain %s: exec calls %+v, want UUID %s and no --domain", domain, f.calls, want)
			}
		}
	})

	t.Run("an unregistered target goes through as typed, from where it was run, with --config as it was", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		f.env.ConfigPath = "t.toml"
		_ = f.remove(commands.RemoveOptions{Identifier: "nobody", Domain: "acme.localhost", Yes: true})
		if got, want := strings.Join(f.calls[0].argv, " "), "trig worktree remove --yes --domain acme.localhost --config t.toml nobody"; got != want || len(f.chdirs) != 0 {
			t.Fatalf("argv = %q (chdirs %v), want %q", got, f.chdirs, want)
		}
		f2 := newGateFixture(t)
		oldPin(f2)
		_ = f2.remove(commands.RemoveOptions{Identifier: "-odd"})
		if got := strings.Join(f2.calls[0].argv, " "); got != "trig worktree remove -- -odd" {
			t.Fatalf("argv = %q", got)
		}
	})

	t.Run("refuses, giving the pin command, when the main worktree has no treerig.toml and no --config was given", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		_, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", false)
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		want := teardownRefusal("the worktree feature-login", "this pin is from a 0.1.x release, which reads a treerig.toml, and the main worktree "+main+" has none. Pass --config <file>, or pin a newer release with "+pinCommand+".")
		wantRefusal(t, err, want)
		if len(f.calls) != 0 {
			t.Fatalf("exec calls %v", f.calls)
		}
	})

	t.Run("refuses when the main worktree cannot be found", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		_, root, _ := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.git.Forget(root)
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove the worktree feature-login: this pin is from a 0.1.x release, which runs from the repository's main worktree, and treerig cannot find the main worktree of the worktree feature-login (the directory recorded for it cannot be read: ") ||
			!strings.HasSuffix(err.Error(), "). Pin a newer release with "+pinCommand+". Nothing was removed.") || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls %v", err, f.calls)
		}
	})

	t.Run("refuses when the repository has no main worktree, saying so", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		_, root, _ := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.git.Add(root, "feature", filepath.Join(f.dir, "bare.git"))
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		want := teardownRefusal("the worktree feature-login", "this pin is from a 0.1.x release, which runs from the repository's main worktree, and treerig cannot find the main worktree of the worktree feature-login (its repository has none: it is bare, or keeps its git directory elsewhere). Pin a newer release with "+pinCommand+".")
		wantRefusal(t, err, want)
		if len(f.calls) != 0 {
			t.Fatalf("exec calls %v", f.calls)
		}
	})

	t.Run("a treerig.toml that is a directory is no treerig.toml", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		_, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", false)
		if err := os.Mkdir(filepath.Join(main, "treerig.toml"), 0o755); err != nil {
			t.Fatal(err)
		}
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		wantRefusal(t, err, teardownRefusal("the worktree feature-login", "this pin is from a 0.1.x release, which reads a treerig.toml, and the main worktree "+main+" has none. Pass --config <file>, or pin a newer release with "+pinCommand+"."))
		if len(f.calls) != 0 {
			t.Fatalf("exec calls %v", f.calls)
		}
	})

	t.Run("an ambiguous name is refused, not passed on as an unregistered one", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.dir = filepath.Join(f.dir, "other")
		if err := os.MkdirAll(f.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f.registerWorktree(t, "feature-login", "other.localhost", true)
		f.env.Cwd = f.dir
		err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove the worktree feature-login: ") || !strings.HasSuffix(err.Error(), ". Pin a newer release with "+pinCommand+". Nothing was removed.") || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls %v; want a refusal that gives the pin command and runs nothing", err, f.calls)
		}
	})

	t.Run("a worktree whose record is corrupt is refused, not passed on as unregistered", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		uuid, _, _ := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		records, _ := filepath.Glob(filepath.Join(f.control.ControlHome, "repositories", "*", "worktrees", uuid+".json"))
		if len(records) != 1 {
			t.Fatalf("records = %v", records)
		}
		if err := os.WriteFile(records[0], []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{uuid, "feature-login"} {
			err := f.remove(commands.RemoveOptions{Identifier: name})
			if err == nil || !strings.Contains(err.Error(), "an unreadable record") || len(f.calls) != 0 {
				t.Fatalf("%s: err = %v, exec calls %v; want a refusal that runs nothing", name, err, f.calls)
			}
		}
	})

	t.Run("with --config, a bare removal is of the repository the config names, not the one it is run in", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.dir = filepath.Join(f.dir, "other")
		if err := os.MkdirAll(f.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		second, root, main := f.registerWorktree(t, "feature-api", "other.localhost", true)
		config := filepath.Join(root, "treerig.toml")
		if err := os.WriteFile(config, []byte("[project]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// Run from the first repository's directory.
		f.env.Cwd = filepath.Join(filepath.Dir(f.dir), "wt-feature-login")
		f.env.ConfigPath = config
		_ = f.remove(commands.RemoveOptions{Yes: true})
		want := "trig worktree remove --yes --config " + config + " " + second
		if len(f.calls) != 1 || strings.Join(f.calls[0].argv, " ") != want || len(f.chdirs) != 1 || f.chdirs[0] != main {
			t.Fatalf("exec calls %+v, chdirs %v; want %q from %s", f.calls, f.chdirs, want, main)
		}
	})

	t.Run("a Git that fails for the working directory is an error, not an unregistered worktree", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		inner := f.env.Runner
		f.env.Runner = &fakerun.Runner{Handler: func(ctx context.Context, spec run.Spec) (run.Result, error) {
			if spec.Command == "git" && slices.Contains(spec.Args, "--show-toplevel") {
				return run.Result{ExitCode: 128, Stderr: "fatal: detected dubious ownership in repository\n"}, nil
			}
			return inner.Run(ctx, spec)
		}}
		err := f.remove(commands.RemoveOptions{Yes: true})
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove this worktree: ") || !strings.HasSuffix(err.Error(), " Nothing was removed.") || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls %v; want a refusal that runs nothing", err, f.calls)
		}
	})

	t.Run("sets the homes the pin would read against its new directory to the absolute ones the gate used, and PWD", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			environ []string
			want    []string
		}{
			{"a relative TREERIG_HOME", []string{"TREERIG_HOME=rel/home", "KEEP=1"}, []string{"KEEP=1", "TREERIG_HOME=%home", "PWD=%main"}},
			{"an empty TREERIG_CONTROL_HOME", []string{"TREERIG_CONTROL_HOME=", "KEEP=1"}, []string{"KEEP=1", "TREERIG_CONTROL_HOME=%control", "PWD=%main"}},
			{"neither set", []string{"KEEP=1", "PWD=/elsewhere"}, []string{"KEEP=1", "PWD=%main"}},
		} {
			f := newGateFixture(t)
			oldPin(f)
			_, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", true)
			// The gate resolves the homes from Getenv (the fixture's absolute
			// ones); the child's environment is what Environ holds.
			f.env.Environ = tc.environ
			_ = f.remove(commands.RemoveOptions{Identifier: "feature-login"})
			if len(f.calls) != 1 {
				t.Fatalf("%s: exec calls %v", tc.name, f.calls)
			}
			got := f.calls[0].envv
			want := make([]string, len(tc.want))
			for i, w := range tc.want {
				w = strings.ReplaceAll(w, "%main", main)
				w = strings.ReplaceAll(w, "%home", filepath.Dir(f.control.ControlHome))
				want[i] = strings.ReplaceAll(w, "%control", f.control.ControlHome)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: env = %q, want %q", tc.name, got, want)
			}
		}
	})

	t.Run("a corrupt registration is an error, not an unregistered worktree", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		_, root, _ := f.registerWorktree(t, "feature-login", "acme.localhost", true)
		f.env.Cwd = root
		records, _ := filepath.Glob(filepath.Join(f.control.ControlHome, "repositories", "*", "worktrees", "*.json"))
		if len(records) != 1 {
			t.Fatalf("records = %v", records)
		}
		if err := os.WriteFile(records[0], []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := f.remove(commands.RemoveOptions{Yes: true})
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove this worktree: ") || !strings.HasSuffix(err.Error(), " Nothing was removed.") || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls %v; want a refusal that runs nothing", err, f.calls)
		}
	})

	t.Run("refuses before saying it is running the pin when it cannot change directory", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			chdir func(string) error
			want  func(main string) string
		}{
			{"no Chdir", nil, func(main string) string {
				return "the worktree feature-login: could not run the pinned teardown binary %s from " + main + " (this process cannot change its working directory). Pin a newer release with " + pinCommand + "."
			}},
			{"a failing Chdir", func(string) error { return syscall.EACCES }, func(main string) string {
				return "the worktree feature-login: could not change into " + main + " to run the pinned teardown binary (permission denied). Check that the directory exists and that you can enter it, or pin a newer release with " + pinCommand + "."
			}},
		} {
			f := newGateFixture(t)
			oldPin(f)
			_, _, main := f.registerWorktree(t, "feature-login", "acme.localhost", true)
			f.env.Chdir = tc.chdir
			err := f.remove(commands.RemoveOptions{Identifier: "feature-login"})
			want := "Refusing to remove " + strings.Replace(tc.want(main), "%s", f.stored(f.digest), 1) + " Nothing was removed."
			wantRefusal(t, err, want)
			if len(f.calls) != 0 || strings.Contains(f.logged(), "Running the pinned") {
				t.Errorf("%s: exec calls %v, stderr %q; want no exec and no notice", tc.name, f.calls, f.logged())
			}
		}
	})

	t.Run("a pin labelled 0.1.0, 0.1.0-rc.3 or 1.0.0 takes the same path: the probe reads the binary, never the label", func(t *testing.T) {
		for _, label := range []string{"0.1.0", "0.1.0-rc.3", "1.0.0"} {
			f := newGateFixture(t)
			f.releasePin(t, label, "an old build "+label)
			f.probe = run.Result{ExitCode: 1}
			_ = f.remove(commands.RemoveOptions{Identifier: "nobody", Yes: true})
			if len(f.calls) != 1 || strings.Join(f.calls[0].argv, " ") != "trig worktree remove --yes nobody" || f.calls[0].pathContent == nil || binstore.Hash(f.calls[0].pathContent) != binstore.Hash([]byte("an old build "+label)) {
				t.Errorf("%s: exec calls %+v", label, f.calls)
			}
		}
	})

	t.Run("says so first, as it does for the stable form, with no guess about a treerig.toml", func(t *testing.T) {
		f := newGateFixture(t)
		digest := f.pinnedFile(t)
		f.probe = run.Result{ExitCode: 1}
		_ = f.remove(commands.RemoveOptions{Identifier: "nobody", Version: "1.3.0"})
		want := "info: Running the pinned teardown binary " + f.stored(digest) + " (release my-build) to remove the worktree nobody."
		if f.logged() != want {
			t.Fatalf("stderr = %q, want %q", f.logged(), want)
		}
	})

	t.Run("a run by a person of `teardown run` takes the same path", func(t *testing.T) {
		f := newGateFixture(t)
		oldPin(f)
		f.env.Args = []string{"trig", "teardown", "run", "--yes", "--", "nobody"}
		_ = f.teardownRun(commands.TeardownRunOptions{Identifier: "nobody", Yes: true}, "--yes", "--", "nobody")
		if len(f.calls) != 1 || strings.Join(f.calls[0].argv, " ") != "trig worktree remove --yes nobody" {
			t.Fatalf("exec calls %+v", f.calls)
		}
	})
}
