package cli

import (
	"bytes"
	"errors"
	"os"
	"runtime"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// failingWriter fails every write with err.
type failingWriter struct{ err error }

// Write fails with the writer's error.
func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestClosedStreamsGuard(t *testing.T) {
	t.Run("drops a write that finds no reader, reports it written, and marks the streams closed", func(t *testing.T) {
		streams := newClosedStreams()
		w := streams.guard(failingWriter{&os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}})
		if n, err := w.Write([]byte("hello")); n != 5 || err != nil {
			t.Fatalf("Write = %d, %v, want 5, nil", n, err)
		}
		select {
		case <-streams.done:
		default:
			t.Fatal("the streams were not marked closed")
		}
	})

	t.Run("does not try a stream again once it is closed", func(t *testing.T) {
		var buf bytes.Buffer
		d := &droppingWriter{w: &buf, streams: newClosedStreams()}
		d.dead.Store(true)
		if n, err := d.Write([]byte("hello")); n != 5 || err != nil || buf.Len() != 0 {
			t.Fatalf("Write = %d, %v with %q written", n, err, buf.String())
		}
	})

	t.Run("passes every other error on, and does not mark the streams closed", func(t *testing.T) {
		streams := newClosedStreams()
		boom := errors.New("disk full")
		if _, err := streams.guard(failingWriter{boom}).Write([]byte("x")); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
		select {
		case <-streams.done:
			t.Fatal("an unrelated error marked the streams closed")
		default:
		}
	})

	t.Run("writes through while the stream is open", func(t *testing.T) {
		var buf bytes.Buffer
		if _, err := newClosedStreams().guard(&buf).Write([]byte("hello")); err != nil || buf.String() != "hello" {
			t.Fatalf("wrote %q, %v", buf.String(), err)
		}
	})
}

func TestClosedStreamsProbe(t *testing.T) {
	t.Run("finds a pipe whose reader has gone on Linux, and marks the streams closed", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("poll reports a pipe's lost reader on Linux; elsewhere a follower ends at its next write")
		}
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		streams := newClosedStreams()
		streams.guard(w)
		if streams.probe() {
			t.Fatal("a pipe with a reader was found closed")
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		if !streams.probe() {
			t.Fatal("a pipe whose reader closed was not found")
		}
		select {
		case <-streams.done:
		default:
			t.Fatal("the streams were not marked closed")
		}
	})

	t.Run("finds a socket whose peer has gone on Linux", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("poll reports a lost peer on Linux; elsewhere a follower ends at its next write")
		}
		pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		mine := os.NewFile(uintptr(pair[0]), "socket")
		defer mine.Close()
		streams := newClosedStreams()
		streams.guard(mine)
		if streams.probe() {
			t.Fatal("a socket with a peer was found closed")
		}
		if err := unix.Close(pair[1]); err != nil {
			t.Fatal(err)
		}
		if !streams.probe() {
			t.Fatal("a socket whose peer closed was not found")
		}
	})

	t.Run("leaves the descriptor's blocking mode alone", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		streams := newClosedStreams()
		streams.guard(w)
		// Read through SyscallConn: calling Fd() here would itself switch the
		// pipe to blocking mode.
		raw, err := w.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		flags := func() int {
			var got int
			if err := raw.Control(func(fd uintptr) { got, _ = unix.FcntlInt(fd, unix.F_GETFL, 0) }); err != nil {
				t.Fatal(err)
			}
			return got
		}
		before := flags()
		if before&unix.O_NONBLOCK == 0 {
			t.Skip("the pipe is blocking already, so there is nothing to keep")
		}
		streams.probe()
		if after := flags(); after != before {
			t.Fatalf("flags %#x then %#x", before, after)
		}
	})

	t.Run("never finds a regular file, a device or a buffer closed", func(t *testing.T) {
		file, err := os.Create(t.TempDir() + "/out")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer null.Close()
		streams := newClosedStreams()
		streams.guard(file)
		streams.guard(null)
		streams.guard(&bytes.Buffer{})
		if streams.probe() {
			t.Fatal("something that is not a pipe was found closed")
		}
	})
}
