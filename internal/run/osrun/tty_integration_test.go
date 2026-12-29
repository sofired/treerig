//go:build integration

package osrun

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// readableWithin reports whether a read of f would find something to read
// within timeout, which select(2) answers for a terminal on Linux and macOS
// alike.
func readableWithin(t *testing.T, f *os.File, timeout time.Duration) bool {
	t.Helper()
	conn, err := f.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	ready := false
	deadline := time.Now().Add(timeout)
	if err := conn.Control(func(fd uintptr) {
		for {
			var set unix.FdSet
			set.Set(int(fd))
			wait := unix.NsecToTimeval(max(time.Until(deadline), 0).Nanoseconds())
			n, err := unix.Select(int(fd)+1, &set, nil, nil, &wait)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil {
				t.Errorf("select: %v", err)
			}
			ready = n > 0
			return
		}
	}); err != nil {
		t.Fatal(err)
	}
	return ready
}

func TestDiscardInput(t *testing.T) {
	t.Run("throws away what was typed and not yet read, on a real terminal", func(t *testing.T) {
		master, slave, err := pty.Open()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = master.Close(); _ = slave.Close() })
		if _, err := master.WriteString("y\n"); err != nil {
			t.Fatal(err)
		}
		// The line has to arrive first, or an empty queue would pass for a flushed one.
		if !readableWithin(t, slave, 5*time.Second) {
			t.Fatal("the typed line never reached the terminal's input queue")
		}
		conn, err := slave.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var flushErr error
		if err := conn.Control(func(fd uintptr) { flushErr = DiscardInput(int(fd)) }); err != nil {
			t.Fatal(err)
		}
		if flushErr != nil {
			t.Fatalf("DiscardInput: %v", flushErr)
		}
		if readableWithin(t, slave, 200*time.Millisecond) {
			t.Fatal("the typed line was still there after DiscardInput")
		}
		// Typed after the flush, a line is still read.
		if _, err := master.WriteString("n\n"); err != nil {
			t.Fatal(err)
		}
		if !readableWithin(t, slave, 5*time.Second) {
			t.Fatal("a line typed after DiscardInput never arrived")
		}
	})

	t.Run("fails on a descriptor that is not a terminal", func(t *testing.T) {
		file, err := os.CreateTemp(t.TempDir(), "not-a-terminal")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		if err := DiscardInput(int(file.Fd())); err == nil {
			t.Fatal("DiscardInput succeeded on a regular file")
		}
	})
}
