//go:build linux

package osrun

import "golang.org/x/sys/unix"

// stdinIsTerminal reports whether this process's real stdin (fd 0) is a
// terminal — the same TCGETS probe internal/cli/tty_linux.go uses for its
// own stdin check, kept as its own copy here since that package's helper is
// unexported and this one has a different job: deciding whether an
// interactive child gets the terminal's foreground, not whether to draw a
// prompt.
func stdinIsTerminal() bool {
	_, err := unix.IoctlGetTermios(0, unix.TCGETS)
	return err == nil
}

// DiscardInput throws away what was typed on the terminal at fd and not yet
// read, which TCFLSH with TCIFLUSH does to the terminal's input queue. The
// confirmation prompt calls it just before it asks, so a keystroke typed
// ahead cannot answer it. It fails, with ENOTTY, when fd is not a terminal.
func DiscardInput(fd int) error {
	return unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH)
}
