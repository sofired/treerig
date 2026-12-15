package cli

import (
	"bytes"
	"errors"
	"os"
	"syscall"
	"testing"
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
