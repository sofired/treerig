package registrytest

import (
	"os"
	"path/filepath"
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
