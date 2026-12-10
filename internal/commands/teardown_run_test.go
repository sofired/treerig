package commands_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/binstore"
	"github.com/sofired/treerig/internal/commands"
)

// teardownRun runs the hidden `teardown run` as the running build, with
// argv set to what a person would have typed.
func (f *gateFixture) teardownRun(options commands.TeardownRunOptions, argv ...string) error {
	if options.Version == "" {
		options.Version = "0.0.0-dev"
	}
	f.env.Args = append([]string{"trig", "teardown", "run"}, argv...)
	return commands.TeardownRun(context.Background(), f.env, options)
}

// wantPastGate fails unless err is what the removal returns once the gate has
// let it go on: the fixture's working directory is no Git worktree and none was
// named, so the removal stops there. Nil, a refusal or any other error fails.
func (f *gateFixture) wantPastGate(t *testing.T, err error) {
	t.Helper()
	want := "There is no worktree to remove here: " + f.env.Cwd + " is not inside a Git worktree. Name one with 'treerig worktree remove <worktree>'."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v\nwant the removal past the gate: %s", err, want)
	}
}

// A direct `teardown run` is no way around the gate: it goes through
// teardownGate as `worktree remove` does, with the same Env seams, and every
// branch of the gate answers the same (docs/design/teardown.md, "The gate when
// `teardown run` is run directly").
func TestTeardownRunGate(t *testing.T) {
	const thisWorktree = "this worktree"

	t.Run("does nothing when Executable or Exec is not wired", func(t *testing.T) {
		// A development build with no pin would refuse, so the removal's own
		// error past the gate, with no exec, no executable lookup and nothing
		// logged, shows the gate did not run.
		f := newGateFixture(t)
		f.env.Exec = nil
		executables := 0
		f.env.Executable = func() (string, error) { executables++; return f.running, nil }
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes"))
		if executables != 0 || len(f.calls) != 0 || f.logged() != "" {
			t.Fatalf("Executable calls %d, exec calls %v, stderr %q; want the gate untouched", executables, f.calls, f.logged())
		}
		f.env.Exec = func(string, []string, []string) error { t.Fatal("Exec called"); return nil }
		f.env.Executable = nil
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes"))
		if len(f.calls) != 0 || f.logged() != "" {
			t.Fatalf("exec calls %v, stderr %q; want the gate untouched", f.calls, f.logged())
		}
	})

	t.Run("a development build with no pin refuses with remove's text", func(t *testing.T) {
		f := newGateFixture(t)
		wantRefusal(t, f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes"), teardownRefusal(thisWorktree, devNoPin))
		if len(f.calls) != 0 || f.printed() != "" || f.logged() != "" {
			t.Fatalf("calls %v, stdout %q, stderr %q; want nothing", f.calls, f.printed(), f.logged())
		}
		f2 := newGateFixture(t)
		wantRefusal(t, f2.teardownRun(commands.TeardownRunOptions{Identifier: "feature-login"}, "--", "feature-login"),
			teardownRefusal("the worktree feature-login", devNoPin))
	})

	t.Run("a release build with no pin relocates through bin and says nothing", func(t *testing.T) {
		f := newGateFixture(t)
		f.execErr = nil
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true, Version: "0.1.0-rc.3"}, "--yes"))
		hash, herr := binstore.HashFile(f.running)
		if herr != nil {
			t.Fatal(herr)
		}
		if len(f.calls) != 1 || f.calls[0].path != filepath.Join(f.control.BinDir, hash) || strings.Join(f.calls[0].argv, " ") != "trig teardown run --yes" {
			t.Fatalf("exec calls = %+v, want the relocation to bin/ with the caller's argv", f.calls)
		}
		if f.logged() != "" || f.printed() != "" {
			t.Fatalf("stderr %q, stdout %q; want nothing said", f.logged(), f.printed())
		}
	})

	t.Run("a pin wins for every build: the caller's argv is handed to the stored copy, and the notice names the target", func(t *testing.T) {
		for _, version := range []string{"0.0.0-dev", "1.2.3"} {
			f := newGateFixture(t)
			digest := f.pinnedFile(t)
			err := f.teardownRun(commands.TeardownRunOptions{Identifier: "feature-login", Yes: true, Version: version}, "--yes", "--", "feature-login")
			if !errors.Is(err, errExecStopped) || len(f.calls) != 1 {
				t.Fatalf("%s: err = %v, exec calls = %d, want the pinned binary run", version, err, len(f.calls))
			}
			if got := strings.Join(f.calls[0].argv, " "); got != "trig teardown run --yes -- feature-login" {
				t.Fatalf("%s: argv = %q, want the caller's, unchanged", version, got)
			}
			if binstore.Hash(f.calls[0].pathContent) != digest {
				t.Fatalf("%s: the path handed to Exec holds other bytes than the pin", version)
			}
			want := "info: Running the pinned teardown binary " + f.stored(digest) + " (release my-build) to remove the worktree feature-login."
			if !strings.HasPrefix(f.logged(), want) {
				t.Fatalf("%s: stderr = %q, want it to start with %q", version, f.logged(), want)
			}
		}
	})

	t.Run("a pinned child proceeds when the pin names it, says so and does not exec again", func(t *testing.T) {
		f := newGateFixture(t)
		f.asPinnedChild(f.pinnedFile(t))
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes"))
		if len(f.calls) != 0 {
			t.Fatalf("a pinned child exec-ed again: %v", f.calls)
		}
		if want := "info: Running as the pinned teardown binary (version 0.0.0-dev)."; !strings.HasPrefix(f.logged(), want) {
			t.Fatalf("stderr = %q, want it to start with %q", f.logged(), want)
		}
	})

	t.Run("a pinned child refuses --dev-teardown", func(t *testing.T) {
		f := newGateFixture(t)
		f.asPinnedChild(f.pinnedFile(t))
		wantRefusal(t, f.teardownRun(commands.TeardownRunOptions{Yes: true, DevTeardown: true}, "--dev-teardown", "--yes"),
			"Refusing --dev-teardown: this is a pinned teardown binary. Nothing was removed.")
	})

	t.Run("a stored binary the pin no longer names refuses", func(t *testing.T) {
		f := newGateFixture(t)
		digest := f.pinnedFile(t)
		f.asPinnedChild(digest)
		f.releasePin(t, "2.0.0", "another release")
		want := teardownRefusal(thisWorktree, "this teardown binary "+f.stored(digest)+" is not the one the pin names, or the pin was replaced just now. Run this again; if it refuses again, pin it again with `treerig teardown pin --release 2.0.0`.")
		wantRefusal(t, f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes"), want)
	})

	t.Run("a stored binary that fails its hash refuses an invoked build", func(t *testing.T) {
		f := newGateFixture(t)
		digest := f.pinnedFile(t)
		if err := os.WriteFile(f.stored(digest), []byte("other bytes"), 0o700); err != nil {
			t.Fatal(err)
		}
		err := f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes")
		if err == nil || !strings.Contains(err.Error(), "has sha256 "+binstore.Hash([]byte("other bytes"))+", not the pinned "+digest) || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls = %v", err, f.calls)
		}
	})

	t.Run("--dev-teardown warns, relocates through bin and execs the copy with the flag in argv", func(t *testing.T) {
		f := newGateFixture(t)
		f.execErr = nil
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true, DevTeardown: true, Version: "9.9.9"}, "--dev-teardown", "--yes"))
		hash, herr := binstore.HashFile(f.running)
		if herr != nil {
			t.Fatal(herr)
		}
		warning := "warn: Removing with this build's own code (version 9.9.9, sha256 " + hash + "), not a pinned teardown binary: code from this build runs during the removal."
		if first, _, _ := strings.Cut(f.logged(), "\n"); first != warning {
			t.Fatalf("first stderr line = %q\nwant %q", first, warning)
		}
		if len(f.calls) != 1 || f.calls[0].path != filepath.Join(f.control.BinDir, hash) || strings.Join(f.calls[0].argv, " ") != "trig teardown run --dev-teardown --yes" {
			t.Fatalf("exec calls = %+v, want the bin copy with the caller's argv", f.calls)
		}
	})

	t.Run("the relocated --dev-teardown copy is silent and goes on", func(t *testing.T) {
		f := newGateFixture(t)
		content, err := os.ReadFile(f.running)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(f.control.BinDir, 0o700); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(f.control.BinDir, binstore.Hash(content))
		if err := os.WriteFile(bin, content, 0o700); err != nil {
			t.Fatal(err)
		}
		f.env.Executable = func() (string, error) { return bin, nil }
		f.wantPastGate(t, f.teardownRun(commands.TeardownRunOptions{Yes: true, DevTeardown: true}, "--dev-teardown", "--yes"))
		if f.logged() != "" || len(f.calls) != 0 {
			t.Fatalf("stderr %q, exec calls %v; want a silent copy that does not exec again", f.logged(), f.calls)
		}
	})

	t.Run("a bin copy without the flag is never trusted as the pin", func(t *testing.T) {
		f := newGateFixture(t)
		content := teardowntestExecutable("a relocated build")
		bin := filepath.Join(f.control.BinDir, binstore.Hash(content))
		if err := os.MkdirAll(f.control.BinDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, content, 0o700); err != nil {
			t.Fatal(err)
		}
		f.env.Executable = func() (string, error) { return bin, nil }
		err := f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes")
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove this worktree: this is a development build") {
			t.Fatalf("err = %v, want the no-pin refusal", err)
		}
	})

	t.Run("refuses a build that cannot tell which file it is once a pin exists, as remove does", func(t *testing.T) {
		f := newGateFixture(t)
		f.pinnedFile(t)
		f.env.Executable = func() (string, error) { return "", errors.New("no /proc") }
		err := f.teardownRun(commands.TeardownRunOptions{Yes: true}, "--yes")
		if err == nil || !strings.Contains(err.Error(), "could not tell which treerig build this is") || len(f.calls) != 0 {
			t.Fatalf("err = %v, exec calls = %v", err, f.calls)
		}
	})

	t.Run("answers exactly as `worktree remove` does in each setup", func(t *testing.T) {
		setups := map[string]func(f *gateFixture){
			"no pin, development build": func(*gateFixture) {},
			"pin, exec fails":           func(f *gateFixture) { f.pinnedFile(t) },
			"pinned child, pin replaced": func(f *gateFixture) {
				f.asPinnedChild(f.pinnedFile(t))
				f.releasePin(t, "2.0.0", "another release")
			},
			"pinned child with --dev-teardown": func(f *gateFixture) { f.asPinnedChild(f.pinnedFile(t)) },
		}
		for name, setup := range setups {
			dev := strings.HasSuffix(name, "--dev-teardown")
			viaRemove, viaRun := newGateFixture(t), newGateFixture(t)
			setup(viaRemove)
			setup(viaRun)
			// Each fixture has its own scratch directory; the text is compared with its parent directory blanked.
			text := func(f *gateFixture, err error) string {
				shown := "<nil>"
				if err != nil {
					shown = err.Error()
				}
				return strings.ReplaceAll(shown+"\n"+f.logged(), filepath.Dir(f.dir), "<scratch>")
			}
			want := text(viaRemove, viaRemove.remove(commands.RemoveOptions{Yes: true, DevTeardown: dev}))
			got := text(viaRun, viaRun.teardownRun(commands.TeardownRunOptions{Yes: true, DevTeardown: dev}, "--yes"))
			if got != want || len(viaRemove.calls) != len(viaRun.calls) {
				t.Errorf("%s: teardown run says\n%s\nworktree remove says\n%s", name, got, want)
			}
		}
	})
}

// Usage errors come first, then the flags that wait for #211, each by name,
// and both before the gate: nothing is removed, nothing is exec-ed and a
// pinned child, which the gate would let through, refuses the same.
func TestTeardownRunArguments(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options commands.TeardownRunOptions
		want    string
	}{
		{"--gone --all --yes", commands.TeardownRunOptions{Gone: true, All: true, Yes: true}, "--gone --all never accepts --yes: it reaches every repository on this machine, so it always asks."},
		{"--all without --gone", commands.TeardownRunOptions{All: true}, "--all needs --gone: add --gone, or leave --all out."},
		{"--all --yes without --gone", commands.TeardownRunOptions{All: true, Yes: true}, "--all needs --gone: add --gone, or leave --all out."},
		{"--gone with a worktree", commands.TeardownRunOptions{Gone: true, Identifier: "feature-login"}, "--gone takes no worktree: it removes the worktrees whose directory Git says is gone."},
		{"--gone --all --yes with --keep-directory", commands.TeardownRunOptions{Gone: true, All: true, Yes: true, KeepDirectory: true}, "--gone --all never accepts --yes: it reaches every repository on this machine, so it always asks."},
		{"--keep-directory", commands.TeardownRunOptions{KeepDirectory: true}, "--keep-directory is not available in this build: this build never removes the worktree's directory."},
		{"--keep-directory --yes", commands.TeardownRunOptions{KeepDirectory: true, Yes: true}, "--keep-directory is not available in this build: this build never removes the worktree's directory."},
		{"--gone", commands.TeardownRunOptions{Gone: true}, "--gone is not available in this build: remove each worktree by name."},
		{"--gone --all", commands.TeardownRunOptions{Gone: true, All: true}, "--gone is not available in this build: remove each worktree by name."},
		{"--gone --keep-directory", commands.TeardownRunOptions{Gone: true, KeepDirectory: true}, "--keep-directory is not available in this build: this build never removes the worktree's directory."},
	} {
		for _, setup := range []string{"no pin", "pinned child"} {
			t.Run(tc.name+", "+setup, func(t *testing.T) {
				f := newGateFixture(t)
				if setup == "pinned child" {
					f.asPinnedChild(f.pinnedFile(t))
				}
				wantRefusal(t, f.teardownRun(tc.options), tc.want)
				if len(f.calls) != 0 || f.printed() != "" || f.logged() != "" {
					t.Fatalf("calls %v, stdout %q, stderr %q; want nothing", f.calls, f.printed(), f.logged())
				}
			})
		}
	}
}

// `teardown run --contract` removes nothing, so it answers in every gate
// setup, a development build with no pin included, where the removing form
// refuses. It prints one line, logs nothing, execs nothing and leaves the
// control home as it found it.
func TestTeardownContract(t *testing.T) {
	setups := map[string]func(f *gateFixture){
		"a development build with no pin": func(*gateFixture) {},
		"a release build with no pin":     func(*gateFixture) {},
		"a build with a pin":              func(f *gateFixture) { f.pinnedFile(t) },
		"the pinned child":                func(f *gateFixture) { f.asPinnedChild(f.pinnedFile(t)) },
		"a pinned child whose pin was replaced": func(f *gateFixture) {
			f.asPinnedChild(f.pinnedFile(t))
			f.releasePin(t, "2.0.0", "another release")
		},
		"a build that cannot tell which file it is": func(f *gateFixture) {
			f.pinnedFile(t)
			f.env.Executable = func() (string, error) { return "", errors.New("no /proc") }
		},
		"seams not wired": func(f *gateFixture) { f.env.Exec, f.env.Executable = nil, nil },
	}
	for name, setup := range setups {
		t.Run(name, func(t *testing.T) {
			f := newGateFixture(t)
			setup(f)
			f.env.Args = []string{"trig", "teardown", "run", "--contract"}
			before := fileListing(t, f.home)
			commands.TeardownContract(f.env)
			if f.printed() != "treerig-teardown-run 1" || f.logged() != "" || len(f.calls) != 0 {
				t.Fatalf("stdout %q, stderr %q, exec calls %v; want the one line and nothing else", f.printed(), f.logged(), f.calls)
			}
			if after := fileListing(t, f.home); after != before {
				t.Fatalf("the treerig home changed:\n%s\nwas\n%s", after, before)
			}
		})
	}
}

// fileListing is every path under dir with its mode and size, for comparing
// before and after.
func fileListing(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s %v %d %v", path, info.Mode(), info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
