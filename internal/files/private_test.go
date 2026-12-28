package files_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

// makeRootWithMode creates a directory under a fresh temporary directory and
// sets its mode exactly, so the process's umask cannot change it.
func makeRootWithMode(t *testing.T, mode os.FileMode) string {
	t.Helper()
	root := filepath.Join(registrytest.TempDir(t), "root")
	requireNoError(t, os.Mkdir(root, 0o700))
	requireNoError(t, os.Chmod(root, mode))
	return root
}

// shownMode is root's mode as it is on disk, permissions and the setuid,
// setgid and sticky bits, in the form a refusal shows it, for a case where the
// file system may drop a bit the test asked for: macOS clears setgid on a
// directory whose group the user is not in.
func shownMode(t *testing.T, root string) string {
	t.Helper()
	info, err := os.Stat(root)
	requireNoError(t, err)
	bits := uint32(info.Mode().Perm())
	if info.Mode()&os.ModeSetuid != 0 {
		bits |= 0o4000
	}
	if info.Mode()&os.ModeSetgid != 0 {
		bits |= 0o2000
	}
	if info.Mode()&os.ModeSticky != 0 {
		bits |= 0o1000
	}
	return fmt.Sprintf("%04o", bits)
}

func TestAssertSafeHomeRequiresAPrivateRoot(t *testing.T) {
	userHome := registrytest.TempDir(t)

	t.Run("accepts a root only its owner can write", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o700, 0o750, 0o755} {
			requireNoError(t, files.AssertSafeHome(makeRootWithMode(t, mode), userHome))
		}
	})

	t.Run("accepts a root that does not exist yet", func(t *testing.T) {
		requireNoError(t, files.AssertSafeHome(filepath.Join(registrytest.TempDir(t), "not", "yet"), userHome))
	})

	t.Run("accepts a private root under a sticky, world-writable directory, made or not", func(t *testing.T) {
		shared := registrytest.TempDir(t)
		requireNoError(t, os.Chmod(shared, 0o777|os.ModeSticky))
		root := filepath.Join(shared, "x")
		requireNoError(t, files.AssertSafeHome(root, userHome))
		requireNoError(t, os.Mkdir(root, 0o700))
		requireNoError(t, files.AssertSafeHome(root, userHome))
	})

	t.Run("refuses a root its group or others can write, naming the full mode and the chmod that fixes it", func(t *testing.T) {
		// "" reads the mode back from disk: macOS may clear the setgid bit.
		for _, tc := range []struct {
			mode  os.FileMode
			shown string
		}{
			{0o770, "0770"}, {0o707, "0707"}, {0o777, "0777"}, {0o775, "0775"}, {0o775 | os.ModeSetgid, ""},
		} {
			root := makeRootWithMode(t, tc.mode)
			shown := tc.shown
			if shown == "" {
				shown = shownMode(t, root)
			}
			err := files.AssertSafeHome(root, userHome)
			requireErrorContains(t, err, "Refusing to use "+root+" as TREERIG_HOME: it can be written by its group or others (mode "+shown+")")
			requireErrorContains(t, err, "Run chmod go-w '"+root+"', or point TREERIG_HOME elsewhere.")
		}
	})

	t.Run("refuses a sticky root its group or others can write as a shared directory, with no chmod", func(t *testing.T) {
		for _, tc := range []struct {
			mode  os.FileMode
			shown string
		}{
			{0o770 | os.ModeSticky, "1770"}, {0o777 | os.ModeSticky, "1777"},
		} {
			root := makeRootWithMode(t, tc.mode)
			err := files.AssertSafeHome(root, userHome)
			requireErrorContains(t, err, "Refusing to use "+root+" as TREERIG_HOME: it is a shared directory (mode "+tc.shown+")")
			requireErrorContains(t, err, fmt.Sprintf("Point TREERIG_HOME at a private directory of your own inside it, such as %s.", filepath.Join(root, fmt.Sprintf("treerig-%d", os.Geteuid()))))
			if strings.Contains(err.Error(), "chmod") {
				t.Fatalf("a sticky root is shared, not fixed with a chmod, yet the refusal suggests one: %v", err)
			}
		}
	})

	t.Run("refuses a link to a root its group can write, naming where it leads", func(t *testing.T) {
		target := makeRootWithMode(t, 0o770)
		link := filepath.Join(registrytest.TempDir(t), "link")
		requireNoError(t, os.Symlink(target, link))
		requireErrorContains(t, files.AssertSafeHome(link, userHome), "Refusing to use "+target+" as TREERIG_HOME: it can be written by its group")
	})

	t.Run("refuses a root another user owns, pointing elsewhere and never taking it over", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("the test's own root is owned by uid 0, which is the sudo case")
		}
		root := makeRootWithMode(t, 0o700)
		other := os.Geteuid() + 1
		defer files.SetEuidForTest(other)()
		err := files.AssertSafeHome(root, userHome)
		requireErrorContains(t, err, fmt.Sprintf("Refusing to use %s as TREERIG_HOME: it is owned by uid %d, not by you (uid %d), so its owner could swap or plant what treerig keeps there. ", root, os.Geteuid(), other))
		requireErrorContains(t, err, "Point TREERIG_HOME at a directory you own; a new root starts empty. Do not take this one over: what it holds is its owner's.")
		for _, advice := range []string{"chmod", "chown", "sudo"} {
			if strings.Contains(err.Error(), advice) {
				t.Fatalf("a root another user owns gets no %s advice: what it holds may be planted: %v", advice, err)
			}
		}
	})

	t.Run("sends a user whose root an earlier sudo run left owned by root to a new one, naming no chown", func(t *testing.T) {
		err := files.ForeignRootRefusalForTest("/home/you/.treerig", 0, 1000)
		requireErrorContains(t, err, "Refusing to use /home/you/.treerig as TREERIG_HOME: it is owned by uid 0, not by you (uid 1000), so root could swap what treerig keeps there. ")
		requireErrorContains(t, err, "An earlier run through sudo leaves a root so. Point TREERIG_HOME at a directory you own; a new root starts empty. ")
		requireErrorContains(t, err, "Changing this one's owner back would make all it holds yours, a teardown pin among them: docs/troubleshooting.md says when that is safe.")
		if strings.Contains(err.Error(), "chown") {
			t.Fatalf("a root-owned root gets no chown to run: what it holds may have been planted while others could write it: %v", err)
		}
	})

	t.Run("tells root running treerig through sudo to run it as itself, not to chown", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("the directory made here would be owned by uid 0, the user this stands in for")
		}
		root := makeRootWithMode(t, 0o700)
		defer files.SetEuidForTest(0)()
		err := files.AssertSafeHome(root, userHome)
		requireErrorContains(t, err, fmt.Sprintf("it is owned by uid %d, not by you (uid 0), so its owner could swap what treerig keeps there. If you are running treerig through sudo, run it as yourself, or point TREERIG_HOME at a directory you own.", os.Geteuid()))
		if strings.Contains(err.Error(), "chown") || strings.Contains(err.Error(), "chmod") {
			t.Fatalf("root is not to chown a user's directory to itself: %v", err)
		}
	})

	t.Run("calls a sticky directory another user owns shared, as /tmp is, never to be chowned", func(t *testing.T) {
		root := makeRootWithMode(t, 0o777|os.ModeSticky)
		other := os.Geteuid() + 1
		defer files.SetEuidForTest(other)()
		err := files.AssertSafeHome(root, userHome)
		requireErrorContains(t, err, fmt.Sprintf("Refusing to use %s as TREERIG_HOME: it is a shared directory (mode 1777, owned by uid %d), so another user could plant files in it that treerig reads.", root, os.Geteuid()))
		requireErrorContains(t, err, "Point TREERIG_HOME at a private directory of your own inside it, such as "+filepath.Join(root, fmt.Sprintf("treerig-%d", other))+".")
		for _, advice := range []string{"chown", "chmod", "sudo"} {
			if strings.Contains(err.Error(), advice) {
				t.Fatalf("a shared directory is not fixed with %s: %v", advice, err)
			}
		}
	})

	t.Run("sends a writable directory another user owns, without the sticky bit, to one of the user's own", func(t *testing.T) {
		root := makeRootWithMode(t, 0o777)
		other := os.Geteuid() + 1
		defer files.SetEuidForTest(other)()
		err := files.AssertSafeHome(root, userHome)
		requireErrorContains(t, err, fmt.Sprintf("it can be written by its group or others (mode 0777, owned by uid %d)", os.Geteuid()))
		requireErrorContains(t, err, "Point TREERIG_HOME at a directory you own.")
		for _, advice := range []string{"chown", "chmod", "inside it"} {
			if strings.Contains(err.Error(), advice) {
				t.Fatalf("another user's writable directory is not fixed by %q: %v", advice, err)
			}
		}
	})

	t.Run("refuses a root it cannot check, with the cause for the caused-by line and not in the message", func(t *testing.T) {
		file := filepath.Join(registrytest.TempDir(t), "file")
		requireNoError(t, os.WriteFile(file, nil, 0o600))
		err := files.AssertSafeHome(filepath.Join(file, "root"), userHome)
		requireErrorContains(t, err, "as TREERIG_HOME: treerig could not check its owner and mode. Point TREERIG_HOME elsewhere.")
		if strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("the reason is the caused-by line's, yet the message repeats it: %v", err)
		}
		if !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("the refusal should wrap the system's error, got: %v", err)
		}
	})

	t.Run("still refuses the home directory first, whatever its mode", func(t *testing.T) {
		requireNoError(t, os.Chmod(userHome, 0o777))
		requireErrorContains(t, files.AssertSafeHome(userHome, userHome), "it is your home directory. Point TREERIG_HOME elsewhere.")
	})
}

// TestTheRootAndThePinStoreShareOneRule pins that AssertSafeHome and the
// predicate teardown.CheckOwnership uses answer alike for every mode, the
// sticky bit included, and for a directory another user owns.
func TestTheRootAndThePinStoreShareOneRule(t *testing.T) {
	userHome := registrytest.TempDir(t)
	uid := os.Geteuid()
	for _, mode := range []os.FileMode{
		0o700, 0o755, 0o770, 0o707, 0o777,
		0o700 | os.ModeSticky, 0o770 | os.ModeSticky, 0o777 | os.ModeSticky,
	} {
		t.Run(mode.String(), func(t *testing.T) {
			root := makeRootWithMode(t, mode)
			info, err := os.Stat(root)
			requireNoError(t, err)
			private := mode.Perm()&0o022 == 0
			if got := files.NotPrivate(info, uid) == ""; got != private {
				t.Fatalf("NotPrivate says private = %v, want %v", got, private)
			}
			if got := files.AssertSafeHome(root, userHome) == nil; got != private {
				t.Fatalf("AssertSafeHome accepts = %v, want %v", got, private)
			}
		})
	}

	t.Run("another user's directory", func(t *testing.T) {
		root := makeRootWithMode(t, 0o700)
		info, err := os.Stat(root)
		requireNoError(t, err)
		other := uid + 1
		defer files.SetEuidForTest(other)()
		want := fmt.Sprintf("is owned by uid %d, not by you (uid %d)", uid, other)
		if got := files.NotPrivate(info, other); got != want {
			t.Fatalf("NotPrivate = %q, want %q", got, want)
		}
		requireErrorContains(t, files.AssertSafeHome(root, userHome), "it "+want)
	})
}

// writeFileWithMode writes contents to a new file in a fresh directory and
// sets its mode exactly, so the process's umask cannot change it.
func writeFileWithMode(t *testing.T, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(registrytest.TempDir(t), "settings.toml")
	requireNoError(t, os.WriteFile(path, []byte("[router]\nport = 8080\n"), 0o600))
	requireNoError(t, os.Chmod(path, mode))
	return path
}

// readLimit is the size cap the tests read under, well above what they write.
const readLimit = 1 << 10

func TestReadPrivateFile(t *testing.T) {
	uid := os.Geteuid()

	t.Run("reads a file only its owner can write", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o600, 0o644, 0o640} {
			got, err := files.ReadPrivateFile(writeFileWithMode(t, mode), uid, readLimit)
			requireNoError(t, err)
			if string(got) != "[router]\nport = 8080\n" {
				t.Fatalf("read %q", got)
			}
		}
	})

	t.Run("reports a missing file as one", func(t *testing.T) {
		_, err := files.ReadPrivateFile(filepath.Join(registrytest.TempDir(t), "settings.toml"), uid, readLimit)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("got %v, want a missing-file error", err)
		}
	})

	t.Run("refuses a file its group or others can write, naming the file, the mode and the fix", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o660, 0o606, 0o666, 0o664} {
			path := writeFileWithMode(t, mode)
			_, err := files.ReadPrivateFile(path, uid, readLimit)
			requireErrorContains(t, err, fmt.Sprintf("Refusing to read %s: it can be written by its group or others (mode %04o)", path, mode))
			requireErrorContains(t, err, "If you wrote it, check that it says only what you wrote, then run chmod go-w '"+path+"'; otherwise delete it.")
		}
	})

	t.Run("refuses a file another user owns, naming the owner and the fix", func(t *testing.T) {
		path := writeFileWithMode(t, 0o600)
		_, err := files.ReadPrivateFile(path, uid+1, readLimit)
		requireErrorContains(t, err, fmt.Sprintf("Refusing to read %s: it is owned by uid %d, not by you (uid %d)", path, uid, uid+1))
		requireErrorContains(t, err, "Delete it if you did not write it. If you did, check that it says only what you wrote before you change its owner back to you with chown.")
	})

	t.Run("refuses a symbolic link, even to a file that would pass, with no second line for a cause", func(t *testing.T) {
		target := writeFileWithMode(t, 0o600)
		link := filepath.Join(registrytest.TempDir(t), "settings.toml")
		requireNoError(t, os.Symlink(target, link))
		_, err := files.ReadPrivateFile(link, uid, readLimit)
		requireErrorContains(t, err, "Refusing to read "+link+": it is a symbolic link.")
		if errors.Is(err, fs.ErrNotExist) || errors.Unwrap(err) != nil {
			t.Fatalf("a link is a refusal with nothing to add, got: %v (cause %v)", err, errors.Unwrap(err))
		}
	})

	t.Run("refuses a link to nothing as a link, not as a missing file", func(t *testing.T) {
		link := filepath.Join(registrytest.TempDir(t), "settings.toml")
		requireNoError(t, os.Symlink(filepath.Join(filepath.Dir(link), "gone"), link))
		_, err := files.ReadPrivateFile(link, uid, readLimit)
		requireErrorContains(t, err, "it is a symbolic link")
	})

	t.Run("reports a loop above the file as a failed read, not as a link", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
		requireNoError(t, os.Symlink(second, first))
		requireNoError(t, os.Symlink(first, second))
		path := filepath.Join(first, "settings.toml")
		_, err := files.ReadPrivateFile(path, uid, readLimit)
		requireErrorContains(t, err, "Could not read "+path+": too many levels of symbolic links")
	})

	t.Run("names the path once when it cannot open the file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a file whatever its mode")
		}
		path := writeFileWithMode(t, 0)
		_, err := files.ReadPrivateFile(path, uid, readLimit)
		if err == nil || err.Error() != "Could not read "+path+": permission denied" || errors.Unwrap(err) != nil {
			t.Fatalf("got %v, want the path once and no cause line", err)
		}
	})

	t.Run("refuses what is not a regular file", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		requireErrorContains(t, readErr(files.ReadPrivateFile(dir, uid, readLimit)), "Refusing to read "+dir+": it is not a regular file. Replace it with a regular file of your own.")
	})

	t.Run("refuses a pipe without waiting on it", func(t *testing.T) {
		fifo := filepath.Join(registrytest.TempDir(t), "fifo")
		requireNoError(t, syscall.Mkfifo(fifo, 0o600))
		done := make(chan error, 1)
		go func() { done <- readErr(files.ReadPrivateFile(fifo, uid, readLimit)) }()
		select {
		case err := <-done:
			requireErrorContains(t, err, "Refusing to read "+fifo+": it is not a regular file.")
		case <-time.After(10 * time.Second):
			t.Fatal("reading a pipe with no writer blocked")
		}
	})

	t.Run("refuses a file past the limit, whatever it holds", func(t *testing.T) {
		path := writeFileWithMode(t, 0o600)
		_, err := files.ReadPrivateFile(path, uid, 8)
		requireErrorContains(t, err, "Refusing to read "+path+": it is larger than 8 bytes.")
		_, err = files.ReadPrivateFile(path, uid, int64(len("[router]\nport = 8080\n")))
		requireNoError(t, err)
	})
}

// readErr is the error of a read that returned contents too, for a test that
// asserts on the error alone.
func readErr(_ []byte, err error) error { return err }
