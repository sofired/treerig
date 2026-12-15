//go:build integration

package cli_test

// A closed stdout or stderr, through the real binary: a command that mutates
// finishes the mutation and exits with its own status, and a follower ends,
// with its process group stopped and its locks released. What notices a
// reader that closed while a follower is quiet is a look at the descriptors,
// which Linux answers; on macOS a follower ends at its next write, so the
// tests that depend on the look are Linux's alone.

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// closedPipe returns the write end of a pipe whose read end is already
// closed, as a command sees stdout or stderr after `| head` has exited.
func closedPipe(t *testing.T) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// readPid reads the pid file at path, failing the test on a file that is
// there but holds no pid. ok is false for a file that is not there.
func readPid(t *testing.T, path string) (pid int, ok bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		t.Fatalf("%s holds %q, not a pid", path, data)
	}
	return pid, true
}

// looseRead is readPid for a cleanup, where a file that is missing, empty or
// not a pid just means there is nothing to kill.
func looseRead(path string) (pid int, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
	return pid, err == nil && pid > 0
}

// killFollowers kills the fake follower's group and its grandchild, whatever
// of them is still alive.
func killFollowers(t *testing.T, f upFixture) {
	t.Helper()
	if pid, ok := looseRead(filepath.Join(f.state, "follower.pid")); ok && alive(pid) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	if pid, ok := looseRead(filepath.Join(f.state, "hung.pid")); ok && alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// requireGone fails the test if the process whose pid file is named in state
// is still alive. A file that is not there fails it too, unless optional.
func requireGone(t *testing.T, f upFixture, name string) {
	t.Helper()
	pid, ok := readPid(t, filepath.Join(f.state, name))
	if !ok {
		t.Fatalf("%s was never written", name)
	}
	if alive(pid) {
		t.Fatalf("%s: process %d is still alive", name, pid)
	}
}

// waitExit waits for cmd to end and returns its wait status. After 30
// seconds it kills the fake follower's group and the command, so nothing is
// left behind, and fails the test.
func waitExit(t *testing.T, cmd *exec.Cmd, f upFixture) syscall.WaitStatus {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return cmd.ProcessState.Sys().(syscall.WaitStatus)
	case <-time.After(30 * time.Second):
		killFollowers(t, f)
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("the command did not end after its output closed")
		return 0
	}
}

// startFollowing starts `treerig dev` with SIGPIPE as the test asks for it
// and the fake follower of the given kind, reads the first line of stdout
// (the first thing `| head -1` would read) and waits for the follower to be
// running. The read end of stdout is the returned reader, for the test to
// close. It registers a cleanup that kills only what is still alive after a
// failure or a leak.
func startFollowing(t *testing.T, f upFixture, binary, kind string, sigpipeIgnored bool) (cmd *exec.Cmd, stdout io.ReadCloser, stderr *syncBuffer) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.state, kind), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd = f.command(binary, "dev")
	if sigpipeIgnored {
		// An ignored signal stays ignored across exec, so treerig starts with
		// SIGPIPE ignored, as a parent that ignored it would leave it.
		cmd = f.command("/bin/sh", "-c", `trap '' PIPE; exec "$0" dev`, binary)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr = &syncBuffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() || alive(cmd.Process.Pid) {
			_ = cmd.Process.Kill()
		}
		killFollowers(t, f)
	})
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, filepath.Join(f.state, "follower.pid"))
	waitForFile(t, filepath.Join(f.state, "hung.pid"))
	return cmd, out, stderr
}

func TestClosedStreamsThroughTheBinary(t *testing.T) {
	binary := buildBinary(t)

	for _, tc := range []struct {
		name           string
		stdout, stderr bool // whether that stream is closed
	}{
		{"stderr", false, true},
		{"stdout", true, false},
		{"stdout and stderr", true, true},
	} {
		t.Run("up finishes, with its locks released and nothing left running, when "+tc.name+" is closed", func(t *testing.T) {
			f := newUpFixture(t)
			cmd := f.command(binary, "up")
			open := &syncBuffer{}
			if tc.stdout {
				cmd.Stdout = closedPipe(t)
			} else {
				cmd.Stdout = open
			}
			if tc.stderr {
				cmd.Stderr = closedPipe(t)
			} else {
				cmd.Stderr = open
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			status := waitExit(t, cmd, f)
			if !status.Exited() || status.ExitStatus() != 0 {
				t.Fatalf("status = %v, want exit 0\nthe open stream said: %q", status, open.String())
			}
			if got := strings.Join(f.stages(t), " "); got != "prepare seed" {
				t.Fatalf("stages = %q, want the whole lifecycle to have run\nthe open stream said: %q", got, open.String())
			}
			started := 0
			for _, call := range f.calls(t) {
				if strings.Contains(call, " up ") && !strings.Contains(call, "--project-name treerig-router ") {
					started++
				}
			}
			if started != 1 {
				t.Fatalf("worktree starts = %d, want 1", started)
			}
			requireReleased(t, f.worktreeLock(t))
			requireGone(t, f, "up.pid") // no orphaned Compose child
		})
	}

	t.Run("up finishes when a hook writes a great deal to a closed stderr: hook output is shown through a writer that drops errors", func(t *testing.T) {
		f := newUpFixture(t)
		if err := os.WriteFile(filepath.Join(f.state, "hook-noisy"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := f.command(binary, "up")
		open := &syncBuffer{}
		cmd.Stdout = open
		cmd.Stderr = closedPipe(t)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		status := waitExit(t, cmd, f)
		if !status.Exited() || status.ExitStatus() != 0 {
			t.Fatalf("status = %v, want exit 0\nstdout: %q", status, open.String())
		}
		if got := strings.Join(f.stages(t), " "); got != "prepare seed" {
			t.Fatalf("stages = %q, want both hooks to have run to the end", got)
		}
		requireReleased(t, f.worktreeLock(t))
	})

	// A follower that writes, with SIGPIPE as default and as ignored, and one
	// that is quiet. The first ends by its own death of SIGPIPE wherever it
	// runs; the others end by treerig's look at its descriptors, which only
	// Linux answers.
	for _, tc := range []struct {
		name, kind     string
		sigpipeIgnored bool
		linuxOnly      bool
	}{
		{"writes", "logs-chatty", false, false},
		{"writes, with SIGPIPE ignored from the start", "logs-chatty", true, true},
		{"writes one line and then nothing", "logs-quiet", false, true},
	} {
		t.Run("dev ends with exit 0, its follower's group gone and both locks released, when stdout closes on a follower that "+tc.name, func(t *testing.T) {
			if tc.linuxOnly && runtime.GOOS != "linux" {
				t.Skip("the descriptors are looked at only where poll reports a pipe's lost reader (Linux); elsewhere a follower ends at its next write")
			}
			f := newUpFixture(t)
			cmd, stdout, stderr := startFollowing(t, f, binary, tc.kind, tc.sigpipeIgnored)
			if err := stdout.Close(); err != nil { // `head -1` exits
				t.Fatal(err)
			}

			status := waitExit(t, cmd, f)
			if !status.Exited() || status.ExitStatus() != 0 {
				t.Fatalf("status = %v, want exit 0\n%s", status, stderr.String())
			}
			requireGone(t, f, "follower.pid")
			requireGone(t, f, "hung.pid") // the SIGINT-ignoring grandchild: the group was stopped
			if strings.Contains(stderr.String(), "ERROR") {
				t.Fatalf("a session whose output closed was reported as an error: %q", stderr.String())
			}
			want := "The development session of feature-login.acme.localhost ended (its output closed)."
			if !strings.Contains(stderr.String(), want) {
				t.Fatalf("stderr = %q, want %q", stderr.String(), want)
			}
			requireReleased(t, f.developmentLock(t))
			requireReleased(t, f.worktreeLock(t))
		})
	}
}
