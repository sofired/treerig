//go:build integration

// Package ptytest is the shared machinery for tests that run a program under
// a real pseudo-terminal and play the part of the shell around it: reading
// what it prints without a read deadline (a pty master can't take one on
// macOS), watching its process's wait4 events, and typing Ctrl-C or Ctrl-Z
// at it. internal/run/osrun's interactive tests and internal/cli's `run`
// tests both use it, so the timing hard-won here (see SendTerminalSignal) is
// written down once.
//
// The process under test is always the pty's session leader, started with
// pty.Start or StartQueued, so its pid is also its process group id: every
// function taking a helperPid means that.
package ptytest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"weak"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// pollInterval is how often the waits that have nothing to be woken by (a
// file appearing, a foreground group changing) look again. The waits that do
// have an event, a pty's output or its close, never poll.
const pollInterval = 5 * time.Millisecond

// The deadlines of the waits below.
const (
	readTimeout       = 10 * time.Second
	handoffTimeout    = 2 * time.Second
	fileTimeout       = 10 * time.Second
	transcriptTimeout = 2 * time.Second
)

// output is everything read so far from one pty's master side, filled by
// a single background reader. The master can't take a read deadline on
// macOS, where Go's poller doesn't register terminal devices ("file type does
// not support deadline"), so reads block in their own goroutine and callers
// wait on its changed and done channels against their own timeout instead.
type output struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	err      error
	consumed int
	// changed is closed, and replaced, whenever buf or err changes.
	changed chan struct{}
	// done is closed once the reader has stopped, after err is set.
	done chan struct{}
}

// outputs holds each pty master's output, keyed by a weak pointer to the
// master, so every ReadUntil on one pty shares the one reader that owns its
// bytes and the entry is dropped once the file is garbage.
var outputs sync.Map

// outputOf returns ptmx's output, starting its reader on first use. The
// reader ends on the first failed read: end of file or EIO once every slave
// holder has closed, or an error once ptmx is closed. On darwin the master
// is a blocking fd, so closing ptmx does not unblock a Read already in
// progress; there the reader ends only on the slave side's EOF or EIO. The
// output stays readable after that, since Transcript and later ReadUntils
// still want what was read; outputs is keyed weakly, so its entry goes when
// ptmx is collected and the map never pins a closed file.
func outputOf(ptmx *os.File) *output {
	key := weak.Make(ptmx)
	fresh := &output{changed: make(chan struct{}), done: make(chan struct{})}
	value, loaded := outputs.LoadOrStore(key, fresh)
	out := value.(*output)
	if !loaded {
		runtime.AddCleanup(ptmx, func(k weak.Pointer[os.File]) { outputs.Delete(k) }, key)
		go out.read(ptmx)
	}
	return out
}

// read copies ptmx into o until a read fails, waking waiters after each
// chunk, then closes done.
func (o *output) read(ptmx *os.File) {
	defer close(o.done)
	chunk := make([]byte, 256)
	for {
		n, err := ptmx.Read(chunk)
		o.mu.Lock()
		o.buf.Write(chunk[:n])
		if err != nil {
			o.err = err
		}
		close(o.changed)
		o.changed = make(chan struct{})
		o.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// StartQueued starts cmd as the session leader of a new pty, as pty.Start does
// (the terminal becomes only the streams cmd leaves nil), but first types
// queued on the master side: the terminal already holds it when the process
// begins, so it is waiting in the input queue before the process could have
// asked for anything. A program that discards unread input before it asks a
// question never sees it. It returns the master side, which the caller closes.
func StartQueued(cmd *exec.Cmd, queued string) (*os.File, error) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tty.Close() }()
	if _, err := ptmx.WriteString(queued); err != nil {
		_ = ptmx.Close()
		return nil, err
	}
	if cmd.Stdin == nil {
		cmd.Stdin = tty
	}
	if cmd.Stdout == nil {
		cmd.Stdout = tty
	}
	if cmd.Stderr == nil {
		cmd.Stderr = tty
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid, cmd.SysProcAttr.Setctty = true, true
	if err := cmd.Start(); err != nil {
		_ = ptmx.Close()
		return nil, err
	}
	return ptmx, nil
}

// ReadUntil waits up to 10s for want to appear in ptmx's output after
// whatever an earlier ReadUntil on the same pty already matched.
func ReadUntil(t *testing.T, ptmx *os.File, want string) {
	t.Helper()
	if err := readUntil(ptmx, want, readTimeout); err != nil {
		t.Fatal(err)
	}
}

// readUntil is ReadUntil with its own timeout and an error in place of a
// failed test. It returns when want has arrived, when the pty's reader has
// failed (the process exited and the slave side closed) or when timeout
// passes, and a failure names what was read.
func readUntil(ptmx *os.File, want string, timeout time.Duration) error {
	out := outputOf(ptmx)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		matched, seen, changed, err := out.match(want)
		if matched {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read: %w (saw %q)", err, seen)
		}
		select {
		case <-changed:
		case <-timer.C:
			// Data may have landed while the timer fired: look once more.
			matched, seen, _, err = out.match(want)
			if matched {
				return nil
			}
			if err != nil {
				return fmt.Errorf("read: %w (saw %q)", err, seen)
			}
			return fmt.Errorf("never saw %q, only %q", want, seen)
		}
	}
}

// match looks for want in the output not yet consumed and, on a hit,
// consumes through it. Otherwise it returns the unread text, the reader's
// error if it has stopped, and the channel that closes on the next change.
func (o *output) match(want string) (matched bool, seen string, changed <-chan struct{}, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	unread := o.buf.Bytes()[o.consumed:]
	if i := bytes.Index(unread, []byte(want)); i >= 0 {
		o.consumed += i + len(want)
		return true, "", nil, nil
	}
	return false, string(unread), o.changed, o.err
}

// WaitFile polls for path to exist with non-blank content, returning it
// trimmed — the same synchronisation internal/cli's own signal integration
// tests use for a background helper's marker files.
func WaitFile(t *testing.T, path string) string {
	t.Helper()
	content, err := waitFile(path, fileTimeout)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// waitFile is WaitFile with its own timeout and an error in place of a
// failed test. A file that exists but is blank at the deadline is reported
// with what it held.
func waitFile(path string, timeout time.Duration) (string, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		content, err := readMarker(path)
		if err == nil {
			return content, nil
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			// One last look, in case the file landed as the timer fired.
			if content, err = readMarker(path); err == nil {
				return content, nil
			}
			return "", err
		}
	}
}

// readMarker returns path's trimmed content, or an error saying why it is
// not there yet: unreadable, or blank.
func readMarker(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s never appeared (last read: %w)", path, err)
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return "", fmt.Errorf("%s never appeared with content (saw %q)", path, data)
	}
	return content, nil
}

// StartHelperWatch reaps the helper process's own next wait4(WUNTRACED)
// event — exited, ended by a signal, or merely stopped — the same call
// runForegroundChild makes for an interactive child, and delivers it on the
// returned channel. The test plays the role of the real shell that would
// otherwise be doing this for treerig itself. Wait4 has no timeout of its
// own, so every caller bounds its own wait externally; a goroutine left
// blocked in it past a failed assertion is the same trade the rest of this
// package's tests already make (see osrun_test.go's own "skips the
// SIGKILL" comment) — harmless in a test binary that is about to exit.
func StartHelperWatch(pid int) <-chan unix.WaitStatus {
	events := make(chan unix.WaitStatus, 1)
	go func() {
		for {
			var status unix.WaitStatus
			wpid, err := unix.Wait4(pid, &status, unix.WUNTRACED, nil)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil || wpid == pid {
				events <- status
				return
			}
		}
	}()
	return events
}

// WaitHelperEvent bounds StartHelperWatch's event at 10s, failing the test
// if none arrives.
func WaitHelperEvent(t *testing.T, pid int) unix.WaitStatus {
	t.Helper()
	select {
	case status := <-StartHelperWatch(pid):
		return status
	case <-time.After(10 * time.Second):
		t.Fatalf("never reaped an event for %d", pid)
		return unix.WaitStatus(0)
	}
}

// WaitForegroundHandoff polls the pty's foreground process group (TIOCGPGRP
// on the master) until it is something other than helperPid — treerig's own
// group — and returns that value, understood to be the interactive child's
// own pgid. It is a direct assertion that the handoff itself happened, kept
// separate from SendTerminalSignal's write-retries: those exist for a host
// timing race in delivering a signal to an already-correct foreground group
// (see SendTerminalSignal's own doc), not to paper over treerig being slow,
// or wrong, about making that group the foreground in the first place —
// that must fail loudly and promptly, here, rather than be absorbed by a
// handful of retried writes.
func WaitForegroundHandoff(t *testing.T, ptmx *os.File, helperPid int) int {
	t.Helper()
	fg, err := waitForeground(ptmx, helperPid, handoffTimeout)
	if err != nil {
		t.Fatal(err)
	}
	return fg
}

// waitForeground is WaitForegroundHandoff with its own timeout and an error
// in place of a failed test.
func waitForeground(ptmx *os.File, helperPid int, timeout time.Duration) (int, error) {
	fd := int(ptmx.Fd())
	// ptmx is not used past this line: keep it alive so its finalizer cannot
	// close fd while liveForeground still reads it.
	defer runtime.KeepAlive(ptmx)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if fg := liveForeground(fd, helperPid); fg != 0 {
			return fg, nil
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			// One last look, in case the handoff landed as the timer fired.
			if fg := liveForeground(fd, helperPid); fg != 0 {
				return fg, nil
			}
			fg, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
			return 0, fmt.Errorf("terminal foreground pgid never left treerig's own group %d (last saw %d, err=%v)", helperPid, fg, err)
		}
	}
}

// SendTerminalSignal writes b — a control character the pty's line
// discipline turns into a signal for its foreground process group, such as
// Ctrl-C or Ctrl-Z — and returns once helperPid has answered with a wait4
// event, retrying the write if none arrives within a short interval.
//
// The retry is load-bearing, not defensive filler: on this host, a byte
// written this way can be lost if it lands in the narrow window right
// after the foreground child's own fork+exec of what it runs next — this
// reproduces identically with no treerig code involved at all (a bare
// pty.Start(exec.Command("sh", "-c", "echo ready; cat")), Ctrl-C written
// the instant "ready" is read, loses the byte on a clean host too;
// https://github.com/sofired/treerig/issues/104). It is a characteristic of
// this kernel/shell/scheduling combination reacting to a signal-generating
// byte sent immediately after the previous command's own fork, not a treerig
// defect — a human pressing Ctrl-C or Ctrl-Z is never this fast, and once
// the signal is actually delivered, treerig's own handling of it (proven by
// the rest of this file) is correct. Retrying the write is how a real
// terminal emulator's own user would "solve" the same race by construction
// (they cannot type faster than this).
//
// The budget below is wider than the kernel-level race itself needs (tens
// of milliseconds is typically enough) because this test binary runs under
// -race, and a -race binary's process exit itself lags os.Exit by about a
// second — measured here directly, on the helper this retry is waiting on:
// attempts tight enough for the race alone (10 × 50 ms) reproducibly
// starved before that unrelated exit latency had even elapsed once, and the
// observed ceiling across repeated runs was about 1.12 s. Nothing to do
// with host contention or load; the race detector's own bookkeeping on
// process exit. WaitForegroundHandoff, above, is what actually keeps this
// loud rather than silently generous: a slow or wrong handoff in treerig's
// own code fails there, promptly, before this retry ever runs.
//
// A write is repeated only while the child's group still holds the
// terminal. Once treerig has taken it back, the child has already had the
// signal, and a further byte would go to treerig's own group instead: under
// -race treerig takes about a second to exit, so a byte written in that
// window used to interrupt treerig itself, killing it with SIGINT on macOS.
// From then on this only waits for the helper's own event.
func SendTerminalSignal(t *testing.T, ptmx *os.File, helperPid int, b byte) unix.WaitStatus {
	t.Helper()
	events := StartHelperWatch(helperPid)
	const attempts = 60
	const perAttempt = 50 * time.Millisecond
	for i := 0; i < attempts; i++ {
		if i > 0 && !ChildHoldsTerminal(ptmx, helperPid) {
			select {
			case status := <-events:
				return status
			case <-time.After(10 * time.Second):
				t.Fatalf("byte %#x reached %d's child, but %d never reported an event", b, helperPid, helperPid)
				return unix.WaitStatus(0)
			}
		}
		if _, err := ptmx.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
		select {
		case status := <-events:
			return status
		case <-time.After(perAttempt):
		}
	}
	t.Fatalf("byte %#x had no effect on %d after %d attempts (%s total)", b, helperPid, attempts, attempts*perAttempt)
	return unix.WaitStatus(0)
}

// ChildHoldsTerminal reports whether the pty's foreground process group is
// still some live group other than treerig's own (helperPid): the interactive
// child's. No group at all, an error, or a group nobody is left in means no
// one holds it any more, which also means the child's group has gone. The
// last matters on macOS, which does not report 0 for a terminal whose
// foreground group has emptied but a placeholder (NO_PID, 100000) that names
// no group: taken at face value, it would have the caller keep typing at a
// terminal treerig is about to take back.
func ChildHoldsTerminal(ptmx *os.File, helperPid int) bool {
	return liveForeground(int(ptmx.Fd()), helperPid) != 0
}

// liveForeground is the pty's foreground process group when it is a group
// other than helperPid that still has a member, and 0 otherwise.
func liveForeground(fd, helperPid int) int {
	fg, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil || fg <= 0 || fg == helperPid {
		return 0
	}
	if errors.Is(unix.Kill(-fg, 0), unix.ESRCH) {
		return 0
	}
	return fg
}

// Transcript is everything ptmx's reader has collected so far, consumed by a
// ReadUntil or not, for a failure message: what the program printed is what
// names the signal or error behind an unexpected exit status. Called once
// the program has exited, it first waits (up to 2s) for the reader to see the
// slave side close, so the last line is not lost to a read still in flight.
func Transcript(ptmx *os.File) string {
	out := outputOf(ptmx)
	timer := time.NewTimer(transcriptTimeout)
	defer timer.Stop()
	select {
	case <-out.done:
	case <-timer.C:
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.buf.String()
}
