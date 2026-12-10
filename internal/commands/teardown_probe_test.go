package commands_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/run"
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
		{"a crash with exit 1 whose output starts with the prefix is not a 0.1.x release", run.Result{ExitCode: 1, Stdout: "treerig-teardown-runner failed\n"}, func(*gateFixture) string { return "old" }},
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
				if len(f.calls) != 0 {
					t.Fatalf("exec calls %v; a refusal removes nothing and runs nothing", f.calls)
				}
			}
			if len(f.probes) != 1 {
				t.Fatalf("probes = %d, want exactly one per removal", len(f.probes))
			}
		})
	}

	t.Run("a 0.1.x pin is run with the caller's argv less -v and --progress, as before the probe", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.asOldPin()
		f.env.Args = []string{"trig", "worktree", "remove", "-v", "--domain", "acme.localhost", "feature-login"}
		if err := f.remove(commands.RemoveOptions{Identifier: "feature-login", Domain: "acme.localhost"}); !errors.Is(err, errExecStopped) {
			t.Fatal(err)
		}
		if got := strings.Join(f.calls[0].argv, " "); got != "trig worktree remove --domain acme.localhost feature-login" {
			t.Fatalf("argv = %q", got)
		}
	})

	t.Run("a probe that is not answered is never retried or stored: the pin is asked again on the next removal", func(t *testing.T) {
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

	t.Run("a probe that cannot be started reuses the exec's refusals", func(t *testing.T) {
		for _, tc := range []struct {
			code, want string
		}{
			{"EACCES", "could not run the pinned teardown binary %s (permission denied). If the filesystem holding the control home (%s) cannot run programs, remount it with exec, or move the control home with TREERIG_CONTROL_HOME."},
			{"ENOEXEC", "could not run the pinned teardown binary %s (exec format error). If the filesystem holding the control home (%s) cannot run programs, remount it with exec, or move the control home with TREERIG_CONTROL_HOME."},
			{"ENOENT", "could not run the pinned teardown binary %s (no such file or directory). treerig runs the file it verified through /proc/self/fd, and /proc is not available to this process; mount /proc, or run treerig where /proc is available."},
			{"", "could not run the pinned teardown binary %s (failed to spawn). Pin it again with %s."},
		} {
			f := newGateFixture(t)
			f.pinnedFile(t)
			f.probeErr = &run.StartError{Command: "/proc/self/fd/9", Code: tc.code, Detail: "failed to spawn", ExitCode: 126}
			err := f.remove(commands.RemoveOptions{Yes: true})
			second := "`treerig teardown pin --file " + f.file + " --sha256 " + f.digest + " --release my-build`"
			if tc.code != "" {
				second = f.control.ControlHome
			}
			want := tc.want
			if strings.Count(want, "%s") == 2 {
				want = strings.Replace(want, "%s", f.stored(f.digest), 1)
				want = strings.Replace(want, "%s", second, 1)
			} else {
				want = strings.Replace(want, "%s", f.stored(f.digest), 1)
			}
			if tc.code == "" {
				want = strings.Replace(want, "(failed to spawn)", "(`/proc/self/fd/9` could not be started: it failed to spawn)", 1)
			}
			if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove this worktree: could not run the pinned teardown binary "+f.stored(f.digest)) || len(f.calls) != 0 {
				t.Errorf("%q: err = %v, exec calls %v", tc.code, err, f.calls)
				continue
			}
			if tc.code != "" && !strings.Contains(err.Error(), strings.TrimPrefix(want, "could not run the pinned teardown binary "+f.stored(f.digest))) {
				t.Errorf("%q: err = %v\nwant it to contain %q", tc.code, err, want)
			}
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

	t.Run("a contract-1 pin refuses --domain and --label-namespace before the exec", func(t *testing.T) {
		for _, tc := range []struct {
			options commands.RemoveOptions
			detail  string
		}{
			{commands.RemoveOptions{Identifier: "feature-login", Domain: "acme.localhost"}, "`--domain` is not a flag of the pinned teardown binary's removal contract. Name the worktree by its UUID or host."},
			{commands.RemoveOptions{Identifier: "feature-login", LabelNamespace: "dev.example"}, "`--label-namespace` is not a flag of the pinned teardown binary's removal contract. Its label namespace is read from the registration."},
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

// unrecognised is the refusal for a probe answer treerig does not recognise.
func unrecognised(f *gateFixture, how, again string) string {
	return "the pinned teardown binary " + f.stored(f.digest) + " gave an answer to `teardown run --contract` that treerig does not recognise (" + how + "). Pin it again with " + again + "."
}

// cancellingRunner cancels the context as the probe starts and then answers as
// its Runner does.
type cancellingRunner struct {
	run.Runner
	cancel func()
}

// Run cancels, then delegates.
func (r *cancellingRunner) Run(ctx context.Context, spec run.Spec) (run.Result, error) {
	r.cancel()
	return r.Runner.Run(ctx, spec)
}
