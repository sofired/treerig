package cli

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"syscall"
)

// closedStreams records that stdout or stderr has no reader any more, once,
// for the whole process: its channel closes on the first dropped write and
// stays closed, which is what a follower selects on (run.WithClosed).
type closedStreams struct {
	once sync.Once
	done chan struct{}
}

// newClosedStreams returns a closedStreams with nothing closed yet.
func newClosedStreams() *closedStreams { return &closedStreams{done: make(chan struct{})} }

// mark closes the channel; every later call does nothing.
func (c *closedStreams) mark() { c.once.Do(func() { close(c.done) }) }

// guard wraps w, one of this process's two standard streams, so that a write
// to a closed pipe (EPIPE) is dropped and reported as written: the command
// carries on, finishes its mutation and exits with its own status, instead of
// failing wherever it happened to be writing. The first such write also
// marks the process's streams closed, and every later write to w is dropped
// without being tried. Any other write error is returned as it is.
//
// EPIPE reaches a write rather than ending the process only because
// lifecycle.Start notifies SIGPIPE (see there); without it, the Go runtime
// kills the process on a broken pipe on fd 1 or 2.
func (c *closedStreams) guard(w io.Writer) io.Writer {
	return &droppingWriter{w: w, streams: c}
}

// droppingWriter is guard's writer.
type droppingWriter struct {
	w       io.Writer
	streams *closedStreams
	dead    atomic.Bool
}

// Write writes p to the stream, or drops it once the stream is closed.
func (d *droppingWriter) Write(p []byte) (int, error) {
	if d.dead.Load() {
		return len(p), nil
	}
	n, err := d.w.Write(p)
	if errors.Is(err, syscall.EPIPE) {
		d.dead.Store(true)
		d.streams.mark()
		return len(p), nil
	}
	return n, err
}

// Fd is the wrapped stream's file descriptor, so the terminal-width probe
// of help still sees a terminal behind the guard. A writer with no
// descriptor, a test's buffer, reports -1, which is no terminal.
func (d *droppingWriter) Fd() uintptr {
	if f, ok := d.w.(interface{ Fd() uintptr }); ok {
		return f.Fd()
	}
	return ^uintptr(0)
}
