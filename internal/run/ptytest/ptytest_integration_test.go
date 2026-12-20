//go:build integration

package ptytest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// startShell runs script under a pty and returns its master side, closed
// and reaped when the test ends.
func startShell(t *testing.T, script string) *os.File {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	ptmx, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ptmx.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return ptmx
}

func TestReadUntil(t *testing.T) {
	t.Run("returns once the output arrives, in order", func(t *testing.T) {
		ptmx := startShell(t, "echo one; echo two; exec sleep 30")
		if err := readUntil(ptmx, "one", 10*time.Second); err != nil {
			t.Fatal(err)
		}
		if err := readUntil(ptmx, "two", 10*time.Second); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("fails at its deadline and prints what it did read", func(t *testing.T) {
		ptmx := startShell(t, "echo partial; exec sleep 30")
		start := time.Now()
		err := readUntil(ptmx, "never", 300*time.Millisecond)
		if err == nil {
			t.Fatal("readUntil succeeded for output that never came")
		}
		if elapsed := time.Since(start); elapsed < 300*time.Millisecond || elapsed > 5*time.Second {
			t.Errorf("failed after %v, want about the 300ms deadline", elapsed)
		}
		if !strings.Contains(err.Error(), `never saw "never"`) || !strings.Contains(err.Error(), "partial") {
			t.Errorf("error = %q, want the wanted text and what was read", err)
		}
	})

	t.Run("fails promptly when the process exits first", func(t *testing.T) {
		ptmx := startShell(t, "echo bye")
		start := time.Now()
		err := readUntil(ptmx, "never", 30*time.Second)
		if err == nil || !strings.Contains(err.Error(), "read:") || !strings.Contains(err.Error(), "bye") {
			t.Fatalf("err = %v, want a read failure naming %q", err, "bye")
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Errorf("took %v to notice the exit", elapsed)
		}
	})
}

func TestTranscript(t *testing.T) {
	t.Run("returns everything once the program has exited", func(t *testing.T) {
		ptmx := startShell(t, "echo first; echo last")
		if got := Transcript(ptmx); !strings.Contains(got, "first") || !strings.Contains(got, "last") {
			t.Errorf("Transcript = %q, want both lines", got)
		}
	})
}

func TestWaitFile(t *testing.T) {
	t.Run("returns the trimmed content once it is written", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "marker")
		timer := time.AfterFunc(50*time.Millisecond, func() {
			_ = os.WriteFile(path, []byte("  42\n"), 0o600)
		})
		defer timer.Stop()
		got, err := waitFile(path, 10*time.Second)
		if err != nil || got != "42" {
			t.Fatalf("waitFile = %q, %v; want 42", got, err)
		}
	})

	t.Run("fails at its deadline naming the file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "absent")
		_, err := waitFile(path, 100*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("err = %v, want one naming %s", err, path)
		}
	})
}

func TestWaitForeground(t *testing.T) {
	t.Run("fails at its deadline naming the group it never left", func(t *testing.T) {
		ptmx := startShell(t, "exec sleep 30")
		// The shell, now sleep, leads the terminal's foreground group, so
		// naming it as the helper leaves nothing else to hand off to.
		pgid, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPGRP)
		if err != nil {
			t.Fatal(err)
		}
		_, err = waitForeground(ptmx, pgid, 100*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "never left") {
			t.Fatalf("err = %v, want a handoff failure", err)
		}
	})
}
