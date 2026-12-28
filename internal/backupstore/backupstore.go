// Package backupstore is the default place `backup` keeps a bundle, and the
// manifest that records it (docs/design/state.md, "The backup store"): the
// naming of a bundle directory, the manifest's shape and its writer and
// reader. The paths are layout.BackupStore's, and the directories' checks are
// files.SecureBackupDirectories's; a bundle's contents are the hook's.
package backupstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/stateformat"
)

// TimestampLayout names a bundle directory: UTC, sortable, and free of
// characters a file system or a shell objects to.
const TimestampLayout = "20060102T150405Z"

// MaxSameSecond is how many bundles one second can name: the timestamp, then
// the timestamp with -02, -03 and so on up to -99. The suffix has two digits so
// that names sort in time order.
const MaxSameSecond = 99

// maxManifestBytes bounds a manifest: it is a few hundred bytes, and a larger
// file is not one treerig wrote.
const maxManifestBytes = 64 << 10

// Manifest is the record beside a default bundle. It names the bundle and
// where it came from, and nothing about the hook or the bundle's contents.
type Manifest struct {
	Version int `json:"version"`
	// RepositoryID and WorktreeID decide whether a backup is another
	// worktree's; the names alone do not.
	RepositoryID string `json:"repositoryId"`
	WorktreeID   string `json:"worktreeId"`
	// Repository is the main worktree's absolute path and Slug the worktree's
	// slug, as they were at backup time; empty when the repository has no
	// main worktree to name.
	Repository string `json:"repository"`
	Slug       string `json:"slug"`
	// Bundle is the bundle directory's name and TakenAt the time it names
	// (RFC 3339, UTC), so a manifest copied or renamed is told from its own.
	Bundle  string `json:"bundle"`
	TakenAt string `json:"takenAt"`
}

// Create makes the bundle directory for a backup taken at at, 0700, and
// returns its name. The only creation is the Mkdir of the last segment, so a
// name that exists is never reused: it tries the timestamp, then the timestamp
// with -02, -03 and so on to -99, then refuses. A name whose manifest exists
// counts as taken too, so a manifest whose bundle was deleted is never
// replaced by another backup's. The directories above it must be there
// already (files.SecureBackupDirectories).
func Create(store layout.BackupStore, at time.Time) (string, error) {
	stamp := at.UTC().Format(TimestampLayout)
	for n := 1; n <= MaxSameSecond; n++ {
		name := stamp
		if n > 1 {
			name = fmt.Sprintf("%s-%02d", stamp, n)
		}
		switch _, err := os.Lstat(store.Manifest(name)); {
		case err == nil:
			continue
		case !errors.Is(err, fs.ErrNotExist):
			return "", clierr.Wrap(fmt.Sprintf("Could not read %s", store.Manifest(name)), err)
		}
		switch err := os.Mkdir(store.Bundle(name), 0o700); {
		case err == nil:
			return name, nil
		case errors.Is(err, fs.ErrExist):
			continue
		default:
			return "", clierr.Wrap(fmt.Sprintf("Could not create %s", store.Bundle(name)), err)
		}
	}
	return "", clierr.Newf("Could not name a backup under %s: %d backups already exist for %s. Wait a second, or give backup a directory.",
		store.WorktreeDir, MaxSameSecond, at.UTC().Format(TimestampLayout))
}

// Write writes the manifest of the bundle named name, atomically, beside the
// bundle: a stray temporary file is all a kill during the write leaves.
func Write(store layout.BackupStore, name string, manifest Manifest) error {
	manifest.Version = stateformat.BackupManifest
	manifest.Bundle = name
	return files.AtomicJSON(store.Manifest(name), manifest)
}

// Record is what Find found beside a bundle.
type Record struct {
	// Path is the manifest file's path; empty when the bundle is not in the
	// backup store, which has no manifest to look for.
	Path string
	// Manifest is the record, valid when Problem is empty and Path is not.
	Manifest Manifest
	// Problem is why there is no usable manifest: it is missing, could not be
	// read, is not one treerig wrote, or belongs to another bundle. Empty when
	// there is one or the bundle is not in the store.
	Problem string
}

var (
	// bundleName is the one definition of a valid bundle name: the
	// TimestampLayout's shape, then optionally -02 to -99. The package's
	// tests pin it to Create's output and to TimestampLayout.
	bundleName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z(-(0[2-9]|[1-9][0-9]))?$`)
	uuidShape  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// ValidName reports whether name is one Create makes: a UTC timestamp, then
// optionally -02 to -99.
func ValidName(name string) bool { return bundleName.MatchString(name) }

// Find reads the manifest beside bundle, a directory `restore` was given. A
// bundle is in the store when, once its path is resolved, its parent is
// <home>/backups/<UUID> and its name is a timestamp or one with a suffix; any
// other directory has no manifest and gets an empty Record. A manifest that is
// missing, malformed, without a version, or whose bundle or worktree is not
// the directory's own is no record (Problem). One written by a newer treerig is
// refused with stateformat.Newer, so nothing replaces data this build cannot
// describe.
func Find(home, bundle string) (Record, error) {
	resolved, err := filepath.EvalSymlinks(bundle)
	if err != nil {
		return Record{}, nil
	}
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		root = filepath.Clean(home)
	}
	parent := filepath.Dir(resolved)
	name, worktreeID := filepath.Base(resolved), filepath.Base(parent)
	if filepath.Dir(parent) != filepath.Join(root, layout.BackupsDirName) || !uuidShape.MatchString(worktreeID) || !bundleName.MatchString(name) {
		return Record{}, nil
	}
	record := Record{Path: resolved + ".json"}
	data, err := readManifest(record.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		record.Problem = "is missing"
		return record, nil
	case err != nil:
		record.Problem = "could not be read: " + err.Error()
		return record, nil
	}
	verdict, newer := stateformat.JSON(data, stateformat.BackupManifest)
	if verdict == stateformat.FromNewer {
		return Record{}, stateformat.Newer("use", "the backup manifest "+record.Path, newer, stateformat.BackupManifest)
	}
	var manifest Manifest
	switch {
	case verdict != stateformat.Current || json.Unmarshal(data, &manifest) != nil:
		record.Problem = "is not a manifest treerig wrote"
	case manifest.Bundle != name || manifest.WorktreeID != worktreeID:
		record.Problem = "records another bundle"
	default:
		record.Manifest = manifest
	}
	return record, nil
}

// readManifest reads a manifest defensively: opened without following a
// symbolic link and without blocking (so a FIFO swapped in cannot hang the
// open), required to be a regular file by the descriptor itself, and capped.
func readManifest(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, errors.New("a symbolic link")
		}
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifestBytes {
		return nil, errors.New("larger than 64 KiB")
	}
	return data, nil
}

// Describe is the manifest's own account of the bundle, for a message: the
// worktree's slug, its repository when one is recorded (a bare repository has
// none) and when it was taken. The caller makes it printable.
func (m Manifest) Describe() string {
	slug := m.Slug
	if slug == "" {
		slug = "a worktree with no recorded slug"
	}
	where := slug
	if m.Repository != "" {
		where += " in " + m.Repository
	}
	if m.TakenAt == "" {
		return where
	}
	return where + ", taken " + m.TakenAt
}
