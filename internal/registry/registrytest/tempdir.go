package registrytest

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TempDir is t.TempDir with its symbolic links resolved. The registry works
// in physical paths, and on macOS the temporary directory lives under /var,
// a symbolic link to /private/var: a fixture built on the unresolved path
// would register one spelling while the code under test looks up the other.
func TempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// SkipInsideRepository skips the test when dir or any directory above it has
// a .git entry, a directory or a file. A case that expects treerig.toml
// discovery to find nothing, or to find no repository, walks up from dir to
// the root of the file system, so it means something else when the temporary
// directory (TMPDIR) sits inside a repository. Call it at the top of such a
// case only.
func SkipInsideRepository(t testing.TB, dir string) {
	t.Helper()
	for current := dir; ; {
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			t.Skipf("TMPDIR %s is inside a Git repository (%s has .git); these cases need a directory outside every repository", dir, current)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return
		}
		current = parent
	}
}

// maxSocketPath is what a Unix domain socket's path can be, with some room
// under the smallest limit (104 bytes on macOS, 108 on Linux).
const maxSocketPath = 100

// PlantUnopenable puts a Unix domain socket at path, a file that cannot be
// opened for reading: open fails with ENXIO (EOPNOTSUPP on macOS), whoever
// runs the test, which a file with its permissions taken away does not do as
// root. A reader that gives a missing file one answer and a file it cannot
// look at another is told the second. The socket is bound in a short
// directory under os.TempDir (under /tmp when that makes the socket's path too
// long for a socket) and renamed into place, since a socket path is limited to
// about a hundred bytes and a test's own is longer, so path must be on the same
// file system as that directory. The test is skipped where a bind is refused,
// as in a sandbox.
func PlantUnopenable(t testing.TB, path string) {
	t.Helper()
	parent := os.TempDir()
	if len(filepath.Join(parent, "s000000000", "s")) > maxSocketPath {
		parent = "/tmp"
	}
	short, err := os.MkdirTemp(parent, "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	bound := filepath.Join(short, "s")
	listener, err := net.Listen("unix", bound)
	if err != nil {
		t.Skipf("cannot bind a Unix domain socket at %s, which the unopenable marker needs: %v", bound, err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(bound, path); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			t.Skipf("cannot move the socket from %s to %s: they are on different file systems, which this machine's temp directories allow: %v", bound, path, err)
		}
		t.Fatalf("cannot move the socket from %s to %s: %v", bound, path, err)
	}
}
