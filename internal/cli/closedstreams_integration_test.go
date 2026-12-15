//go:build integration

package cli_test

// A closed stdout or stderr, through the real binary: a command that mutates
// finishes the mutation and exits with its own status, and a follower ends,
// with its process group stopped and its locks released.

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

// waitExit waits for cmd to end, failing the test, and killing it, if it has
// not within 30 seconds, and returns its wait status.
func waitExit(t *testing.T, cmd *exec.Cmd) syscall.WaitStatus {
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
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("the command did not end after its output closed")
		return 0
	}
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
			if tc.stdout {
				cmd.Stdout = closedPipe(t)
			}
			if tc.stderr {
				cmd.Stderr = closedPipe(t)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			status := waitExit(t, cmd)
			if !status.Exited() || status.ExitStatus() != 0 {
				t.Fatalf("status = %v, want exit 0", status)
			}
			if got := strings.Join(f.stages(t), " "); got != "prepare seed" {
				t.Fatalf("stages = %q, want the whole lifecycle to have run", got)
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
			if _, err := os.Stat(filepath.Join(f.state, "hung.pid")); err == nil {
				t.Fatal("a Compose child was left hanging")
			}
		})
	}

	t.Run("dev ends with exit 0, its follower gone and both locks released, when stdout closes", func(t *testing.T) {
		f := newUpFixture(t)
		if err := os.WriteFile(filepath.Join(f.state, "logs-chatty"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := f.command(binary, "dev")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		stderr := &syncBuffer{}
		cmd.Stderr = stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			if data, err := os.ReadFile(filepath.Join(f.state, "follower.pid")); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		})
		// `| head -1`: one line read, then nobody is reading.
		if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		follower, _ := strconv.Atoi(waitForFile(t, filepath.Join(f.state, "follower.pid")))
		if err := stdout.Close(); err != nil {
			t.Fatal(err)
		}

		status := waitExit(t, cmd)
		if !status.Exited() || status.ExitStatus() != 0 {
			t.Fatalf("status = %v, want exit 0\n%s", status, stderr.String())
		}
		if alive(follower) {
			t.Fatalf("the follower survived: %d is alive", follower)
		}
		if strings.Contains(stderr.String(), "ERROR") {
			t.Fatalf("a session whose output closed was reported as an error: %q", stderr.String())
		}
		requireReleased(t, f.developmentLock(t))
		requireReleased(t, f.worktreeLock(t))
	})
}
