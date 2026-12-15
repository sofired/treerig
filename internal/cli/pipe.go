package cli

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"
)

// closedStreams records that stdout or stderr has no reader any more, once,
// for the whole process: its channel closes on the first dropped write and
// stays closed, which is what a follower selects on (run.WithClosed).
type closedStreams struct {
	once sync.Once
	done chan struct{}

	mu      sync.Mutex
	writers []*droppingWriter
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
//
// EPIPE is matched as the Unix errno it is, like the rest of this build.
func (c *closedStreams) guard(w io.Writer) io.Writer {
	d := &droppingWriter{w: w, streams: c}
	c.mu.Lock()
	c.writers = append(c.writers, d)
	c.mu.Unlock()
	return d
}

// probe looks at the guarded streams now, without writing, and reports
// whether any has no reader: a pipe whose reader has exited or closed its
// end, or a socket whose peer has. A stream found so is marked closed, as a
// dropped write would. On Linux a pipe's write end reports it to poll as
// POLLERR once the last reader is gone. A terminal, a regular file and a
// device are never closed, whatever poll says of them: only a pipe or a
// socket can lose its reader, and a terminal's hangup is the session's own
// signals' business. Where poll does not report it (macOS has not been
// verified to), probe finds nothing and the dropped write is what ends a
// follower.
func (c *closedStreams) probe() bool {
	select {
	case <-c.done:
		return true
	default:
	}
	c.mu.Lock()
	writers := append([]*droppingWriter(nil), c.writers...)
	c.mu.Unlock()
	for _, d := range writers {
		if d.dead.Load() || d.readerGone() {
			d.dead.Store(true)
			c.mark()
			return true
		}
	}
	return false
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

// noFd is what Fd reports for a stream with no file descriptor, which is
// never a terminal.
const noFd = ^uintptr(0)

// Fd is the wrapped stream's file descriptor, for help's terminal-width probe
// alone: reading it can switch the descriptor to blocking mode, which the
// closed-reader probe avoids by going through SyscallConn. A writer with no
// descriptor, a test's buffer, reports noFd.
func (d *droppingWriter) Fd() uintptr {
	if f, ok := d.w.(interface{ Fd() uintptr }); ok {
		return f.Fd()
	}
	return noFd
}

// readerGone reports whether the stream is a pipe or a socket that poll says
// has lost its reader or peer. A writer with no descriptor, or any other kind
// of file, is not. It reaches the descriptor through SyscallConn, which
// leaves the file's blocking mode alone.
func (d *droppingWriter) readerGone() bool {
	conn, ok := d.w.(syscall.Conn)
	if !ok {
		return false
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	gone := false
	_ = raw.Control(func(fd uintptr) {
		var st unix.Stat_t
		if err := unix.Fstat(int(fd), &st); err != nil {
			return
		}
		if kind := st.Mode & unix.S_IFMT; kind != unix.S_IFIFO && kind != unix.S_IFSOCK {
			return
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
		n, err := unix.Poll(fds, 0)
		gone = err == nil && n > 0 && fds[0].Revents&(unix.POLLERR|unix.POLLHUP) != 0
	})
	return gone
}
