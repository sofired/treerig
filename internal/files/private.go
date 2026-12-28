package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/text"
)

// euid is the effective user id the treerig root's owner is compared with; a
// variable only so a test can stand in for another user.
var euid = os.Geteuid

// foreignOwner is the user id that owns info, and true, when that is not uid.
// An info that carries no owner, one not read from the operating system, has
// none to compare.
func foreignOwner(info os.FileInfo, uid int) (owner int, foreign bool) {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != uid {
		return int(stat.Uid), true
	}
	return 0, false
}

// writableByOthers reports whether info's group or others can write it.
func writableByOthers(info os.FileInfo) bool {
	return info.Mode().Perm()&0o022 != 0
}

// modeBits is mode as the number `ls` and chmod use, special bits included
// (1777 for a sticky directory anyone can write), not just its permissions.
func modeBits(mode os.FileMode) uint32 {
	bits := uint32(mode.Perm())
	if mode&os.ModeSetuid != 0 {
		bits |= 0o4000
	}
	if mode&os.ModeSetgid != 0 {
		bits |= 0o2000
	}
	if mode&os.ModeSticky != 0 {
		bits |= 0o1000
	}
	return bits
}

// reasonOf is err's system error without the path an *fs.PathError names, for
// a message that names the path once.
func reasonOf(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// NotPrivate says what keeps info, a file or directory, from being private to
// the user whose effective user id is uid, in words that finish "<path> ...":
// "is owned by uid 0, not by you (uid 1000)" or "can be written by its group
// or others (mode 0775)". It is "" when uid owns it and neither its group nor
// others can write it.
//
// Whoever can write a file or directory can swap what it holds after treerig
// has checked it, so this is the test for anything treerig trusts on the
// strength of a check: the teardown pin store (teardown.CheckOwnership), the
// treerig root (AssertSafeHome) and the settings file (ReadPrivateFile) share
// it. It is strict about the sticky bit: a directory its group or others can
// write is refused with or without it. The bit stops them renaming or
// removing entries they do not own, as in /tmp, but not creating the ones
// treerig has not made yet, and treerig reads some of those back, such as the
// root's settings.toml. An info that carries no owner, one not read from the
// operating system, is judged by its mode alone.
func NotPrivate(info os.FileInfo, uid int) string {
	if owner, foreign := foreignOwner(info, uid); foreign {
		return fmt.Sprintf("is owned by uid %d, not by you (uid %d)", owner, uid)
	}
	if writableByOthers(info) {
		return fmt.Sprintf("can be written by its group or others (mode %04o)", info.Mode().Perm())
	}
	return ""
}

// assertPrivateRoot refuses the treerig root at resolved (already canonical)
// when it exists and another user owns it or could write it, saying what is
// wrong and what to do. A root that does not exist yet is accepted: treerig
// creates it owner-only.
//
// Only the root is checked, not the directories above it. Their modes are the
// machine's and the user's to choose (a home directory a group can write is
// common under a umask of 002), and refusing them would turn away roots that
// are sound in practice. A writer above the root can still replace it, which
// this does not close; docs/trust-model.md says what the directories above
// need. A private root inside a sticky, world-writable directory such as /tmp
// is accepted all the same.
//
// The rule is NotPrivate's, but the words are the root's own, and what is
// written decides before who owns it: /tmp is a root-owned directory anyone
// can write, and "owned by another user" would send a user to chown it. A
// writable directory is a shared one, and the way out is a directory of one's
// own, not a chmod or a chown of this one. Only when nobody else can write it
// is a foreign owner the finding, and then the likely causes are running
// treerig through sudo, or having once done so.
func assertPrivateRoot(resolved string) error {
	info, err := os.Stat(resolved)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		// The reason is the "caused by" line's, not repeated here.
		return clierr.Wrap(fmt.Sprintf("Refusing to use %s as %s: %s could not check its owner and mode. Point %s elsewhere.",
			resolved, brand.HomeEnv, brand.Name, brand.HomeEnv), err)
	}
	uid := euid()
	owner, foreign := foreignOwner(info, uid)
	mode := modeBits(info.Mode())
	sticky := info.Mode()&os.ModeSticky != 0
	switch {
	case writableByOthers(info) && sticky:
		whose := ""
		if foreign {
			whose = fmt.Sprintf(", owned by uid %d", owner)
		}
		return clierr.Newf("Refusing to use %s as %s: it is a shared directory (mode %04o%s), so another user could plant files in it that %s reads. "+
			"Point %s at a private directory of your own inside it, such as %s.",
			resolved, brand.HomeEnv, mode, whose, brand.Name, brand.HomeEnv, filepath.Join(resolved, brand.Name+"-"+strconv.Itoa(uid)))
	case writableByOthers(info) && foreign:
		// Without the sticky bit another user can rename a directory made in
		// it away, so a private one inside is no answer.
		return clierr.Newf("Refusing to use %s as %s: it can be written by its group or others (mode %04o, owned by uid %d), so another user could swap or plant what %s keeps there. "+
			"Point %s at a directory you own.",
			resolved, brand.HomeEnv, mode, owner, brand.Name, brand.HomeEnv)
	case writableByOthers(info):
		return clierr.Newf("Refusing to use %s as %s: it can be written by its group or others (mode %04o), so another user could swap or plant what %s keeps there. "+
			"Run chmod go-w %s, or point %s elsewhere.",
			resolved, brand.HomeEnv, mode, brand.Name, text.ShellQuote(resolved), brand.HomeEnv)
	case foreign && uid == 0:
		return clierr.Newf("Refusing to use %s as %s: it is owned by uid %d, not by you (uid %d), so its owner could swap what %s keeps there. "+
			"If you are running %s through sudo, run it as yourself, or point %s at a directory you own.",
			resolved, brand.HomeEnv, owner, uid, brand.Name, brand.Name, brand.HomeEnv)
	case foreign:
		return foreignRootRefusal(resolved, owner, uid)
	}
	// Fail closed: a condition NotPrivate refuses that no case above words
	// is still a refusal.
	if problem := NotPrivate(info, uid); problem != "" {
		return clierr.Newf("Refusing to use %s as %s: it %s. Point %s at a directory you own.", resolved, brand.HomeEnv, problem, brand.HomeEnv)
	}
	return nil
}

// foreignRootRefusal is the refusal of a root that only its owner, another
// user, can write. Whoever could write it could have planted what it holds, a
// teardown pin and its binary among them, and taking those over would make
// them pass treerig's own ownership checks, so the way out it gives is a new
// root. A root owned by root is what an earlier run through sudo leaves, and
// can be taken back, but only once its history and its pin are checked, which
// docs/troubleshooting.md walks through; the message names no chown to run
// without them.
func foreignRootRefusal(resolved string, owner, uid int) error {
	if owner == 0 {
		return clierr.Newf("Refusing to use %s as %s: it is owned by uid 0, not by you (uid %d), so root could swap what %s keeps there. "+
			"An earlier run through sudo leaves a root so. Point %s at a directory you own; a new root starts empty. "+
			"Changing this one's owner back would make all it holds yours, a teardown pin among them: docs/troubleshooting.md says when that is safe.",
			resolved, brand.HomeEnv, uid, brand.Name, brand.HomeEnv)
	}
	return clierr.Newf("Refusing to use %s as %s: it is owned by uid %d, not by you (uid %d), so its owner could swap or plant what %s keeps there. "+
		"Point %s at a directory you own; a new root starts empty. Do not take this one over: what it holds is its owner's.",
		resolved, brand.HomeEnv, owner, uid, brand.Name, brand.HomeEnv)
}

// ReadPrivateFile reads path, a file whose contents treerig acts on, such as
// settings.toml, refusing one that is not private to the user whose effective
// user id is uid (NotPrivate's rule), a symbolic link, a file that is not a
// regular one, or one of more than limit bytes. A file another user created
// while the directory holding it was writable stays theirs after the directory
// is fixed, so the directory's own check does not vouch for what is in it.
//
// What is checked is what is read: the file is opened without following a
// link, without waiting on a pipe, and its owner and mode are those of the
// descriptor, so a swap between the check and the read cannot slip past it. A
// path that does not exist gives the system's error, which errors.Is reports
// as fs.ErrNotExist; every other failure is an expected one, with the file
// named, and carries its reason in its message.
func ReadPrivateFile(path string, uid int, limit int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		// O_NOFOLLOW fails a link in the last element; a loop further up the
		// path fails the same way, and is a plain read failure.
		if linked, lstatErr := os.Lstat(path); lstatErr == nil && linked.Mode()&os.ModeSymlink != 0 {
			return nil, clierr.Newf("Refusing to read %s: it is a symbolic link. Replace it with a regular file of your own.", path)
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		return nil, clierr.Newf("Could not read %s: %s", path, reasonOf(err))
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, clierr.Newf("Could not read %s: %s", path, reasonOf(err))
	}
	if !info.Mode().IsRegular() {
		return nil, clierr.Newf("Refusing to read %s: it is not a regular file. Replace it with a regular file of your own.", path)
	}
	if owner, foreign := foreignOwner(info, uid); foreign {
		return nil, clierr.Newf("Refusing to read %s: it is owned by uid %d, not by you (uid %d), so its owner could have written what %s would act on. "+
			"Delete it if you did not write it. If you did, check that it says only what you wrote before you change its owner back to you with chown.",
			path, owner, uid, brand.Name)
	}
	if writableByOthers(info) {
		return nil, clierr.Newf("Refusing to read %s: it can be written by its group or others (mode %04o), so another user could have changed what %s would act on. "+
			"If you wrote it, check that it says only what you wrote, then run chmod go-w %s; otherwise delete it.",
			path, info.Mode().Perm(), brand.Name, text.ShellQuote(path))
	}
	tooLarge := clierr.Newf("Refusing to read %s: it is larger than %d bytes.", path, limit)
	if info.Size() > limit {
		return nil, tooLarge
	}
	// A file can grow after the size above was read; the read is bounded too.
	contents, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, clierr.Newf("Could not read %s: %s", path, reasonOf(err))
	}
	if int64(len(contents)) > limit {
		return nil, tooLarge
	}
	return contents, nil
}
