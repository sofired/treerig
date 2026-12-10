//go:build integration

package cli_test

// The gate's probe through real processes (#210 step 3a, docs/design/teardown.md,
// "The probe"): a small built stand-in for the pin answers `teardown run
// --contract` as each row of the outcome table needs, and records what it was
// run with. Fakes cannot reach the descriptor the probe runs through, the
// environment the child sees, or a probe that outlives its timeout.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/registry/registrytest"
)

// probeStub is the stand-in's source. mode and record are set at build time.
// Run as `teardown run --contract` it appends "probe <cwd> <environment>" to
// record, then answers by mode; run as anything else it appends "run <cwd>
// <argv>" and exits 0. A "flood" or "hang" child writes its pid to record+".pid"
// (and "flood" starts a SIGTERM-ignoring child in its group, whose pid goes to
// record+".child"), so the test can see nothing was left running.
const probeStub = `package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var mode, record string

func note(line string) {
	f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func main() {
	args := os.Args[1:]
	cwd, _ := os.Getwd()
	if len(args) == 1 && args[0] == "sleeper" {
		signal.Ignore(syscall.SIGTERM)
		for {
			time.Sleep(time.Second)
		}
	}
	if len(args) != 3 || args[0] != "teardown" || args[2] != "--contract" {
		note("run " + cwd + " " + strings.Join(os.Args, " "))
		return
	}
	note("probe " + cwd + " " + strings.Join(os.Environ(), " "))
	switch mode {
	case "one":
		fmt.Println("treerig-teardown-run 1")
	case "two":
		fmt.Println("treerig-teardown-run 2")
	case "flood", "hang":
		_ = os.WriteFile(record+".pid", []byte(fmt.Sprint(os.Getpid())), 0o600)
		if mode == "flood" {
			self, _ := os.Executable()
			child := exec.Command(self, "sleeper")
			if err := child.Start(); err != nil {
				os.Exit(3)
			}
			_ = os.WriteFile(record+".child", []byte(fmt.Sprint(child.Process.Pid)), 0o600)
			time.Sleep(200 * time.Millisecond)
			for {
				fmt.Println(strings.Repeat("x", 1000))
			}
		}
		for {
			time.Sleep(time.Second)
		}
	}
}
`

// buildProbeStub builds the stand-in in mode and pins it, as release label,
// in the scratch root dir with invoked. It returns the file that records what
// the stand-in was run with.
func buildProbeStub(t *testing.T, invoked, dir, mode string) (record string) {
	t.Helper()
	record = filepath.Join(registrytest.TempDir(t), "record")
	source := filepath.Join(registrytest.TempDir(t), "main.go")
	if err := os.WriteFile(source, []byte(probeStub), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(registrytest.TempDir(t), "stub")
	build := exec.Command("go", "build", "-ldflags", "-X main.mode="+mode+" -X main.record="+record, "-o", stub, source)
	build.Dir = filepath.Dir(source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v\n%s", err, output)
	}
	// Registered before any run can fail an assertion: whatever the stand-in
	// started (the flood probe, its SIGTERM-ignoring child) is killed at the end.
	t.Cleanup(func() {
		for _, name := range []string{".pid", ".child"} {
			if raw, err := os.ReadFile(record + name); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	})
	pin := runTreerig(t, invoked, dir, []string{"teardown", "pin", "--file", stub, "--sha256", fileSHA256(t, stub), "--release", "stub-label", "--yes"}, treerigOptions{})
	if pin.Code != 0 {
		t.Fatalf("pin = %+v", pin)
	}
	return record
}

// recorded is the stand-in's record, one entry per run.
func recorded(t *testing.T, record string) []string {
	t.Helper()
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// wantGone fails unless the process whose pid the file holds is gone.
func wantGone(t *testing.T, pidFile, what string) {
	t.Helper()
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	// An orphan is reaped by init a moment after it dies.
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: pid %d is still there", what, pid)
		}
	}
}

func TestTeardownProbe(t *testing.T) {
	invoked := buildVersioned(t, "invoked-9.9.9")
	pinned := buildVersioned(t, "pinned-test")

	t.Run("a pin that answers contract 1 gets the probe through the descriptor, in the pin store, with a named environment, then the stable argv", func(t *testing.T) {
		dir := scratchTeardownRoot(t)
		record := buildProbeStub(t, invoked, dir, "one")
		opts := treerigOptions{argv0: "trig", env: map[string]string{
			"GIT_DIR": "/nowhere", "XDG_CONFIG_HOME": "/nowhere", "LD_PRELOAD": "/nowhere.so", "GODEBUG": "x=1", "SECRET_TOKEN": "s3cret", "LC_TIME": "de_DE.UTF-8",
		}}
		result := runTreerig(t, invoked, dir, []string{"worktree", "remove", "--yes", "--progress", "plain", "-v", "feature-login"}, opts)
		if result.Code != 0 || result.Stdout != "" {
			t.Fatalf("remove = %+v", result)
		}
		lines := recorded(t, record)
		if len(lines) != 2 {
			t.Fatalf("record = %q, want the probe and the run", lines)
		}
		probe, run := lines[0], lines[1]
		teardownDir := filepath.Join(dir, "control-home", "control-home", "teardown")
		if !strings.HasPrefix(probe, "probe "+teardownDir+" ") {
			t.Errorf("probe = %q, want it run from the pin store %s", probe, teardownDir)
		}
		for _, bad := range []string{"GIT_DIR=", "XDG_CONFIG_HOME=", "LD_PRELOAD=", "GODEBUG=", "SECRET_TOKEN="} {
			if strings.Contains(probe, bad) {
				t.Errorf("probe environment holds %s: %q", bad, probe)
			}
		}
		for _, want := range []string{"LC_ALL=C", "LC_TIME=de_DE.UTF-8", "TREERIG_HOME=" + filepath.Join(dir, "control-home"), "PATH="} {
			if !strings.Contains(probe, want) {
				t.Errorf("probe environment lacks %s: %q", want, probe)
			}
		}
		if want := "run " + dir + " trig teardown run --yes -v -- feature-login"; run != want {
			t.Errorf("run = %q\nwant  %q", run, want)
		}
	})

	t.Run("a pin answering treerig-teardown-run 2 is refused as newer, and nothing else is run", func(t *testing.T) {
		dir := scratchTeardownRoot(t)
		record := buildProbeStub(t, invoked, dir, "two")
		result := runTreerig(t, invoked, dir, []string{"worktree", "remove", "--yes"}, treerigOptions{})
		want := "[treerig] ERROR: Refusing to remove this worktree: the pinned teardown binary is newer than this treerig (removal contract 2; this build knows 1). Update treerig and run it again, or pin a release this build knows: `treerig teardown pin --release <version>`. Nothing was removed.\n"
		if result.Code != 1 || result.Stdout != "" || result.Stderr != want {
			t.Fatalf("remove = %+v\nwant stderr %q", result, want)
		}
		if lines := recorded(t, record); len(lines) != 1 || !strings.HasPrefix(lines[0], "probe ") {
			t.Fatalf("record = %q, want the probe alone", lines)
		}
	})

	t.Run("a probe that floods its output is refused, and nothing it started is left running", func(t *testing.T) {
		dir := scratchTeardownRoot(t)
		record := buildProbeStub(t, invoked, dir, "flood")
		result := runTreerig(t, invoked, dir, []string{"worktree", "remove", "--yes"}, treerigOptions{timeout: 60 * time.Second})
		if result.Code != 1 || result.Stdout != "" || !strings.Contains(result.Stderr, "gave an answer to `teardown run --contract` that treerig does not recognise (it printed more than 4 KB and was stopped). Pin it again with ") ||
			!strings.HasSuffix(result.Stderr, "Nothing was removed.\n") {
			t.Fatalf("remove = %+v", result)
		}
		wantGone(t, record+".pid", "the probe")
		wantGone(t, record+".child", "the SIGTERM-ignoring child it started")
		if lines := recorded(t, record); len(lines) != 1 {
			t.Fatalf("record = %q, want the probe alone", lines)
		}
	})

	t.Run("a build pinned to a real build takes the stable form: its flags the contract does not declare are refused", func(t *testing.T) {
		dir := scratchTeardownRoot(t)
		if pin := runTreerig(t, pinned, dir, []string{"teardown", "pin", "--file", pinned, "--sha256", fileSHA256(t, pinned), "--release", "pinned-label", "--yes"}, treerigOptions{}); pin.Code != 0 {
			t.Fatalf("pin = %+v", pin)
		}
		for _, c := range []struct{ flag, reason string }{
			{"--domain", "the pinned teardown binary does not take `--domain`. Name the worktree by its UUID or host instead."},
			{"--label-namespace", "the pinned teardown binary does not take `--label-namespace`; it reads the label namespace from the registration. Run the removal without it."},
		} {
			result := runTreerig(t, invoked, dir, []string{"worktree", "remove", c.flag, "dev.example", "--yes", "feature-login"}, treerigOptions{})
			want := "[treerig] ERROR: Refusing to remove the worktree feature-login: " + c.reason + " Nothing was removed.\n"
			if result.Code != 1 || result.Stdout != "" || result.Stderr != want {
				t.Errorf("%s = %+v\nwant stderr %q", c.flag, result, want)
			}
		}
	})
}
