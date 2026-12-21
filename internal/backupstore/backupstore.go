// Package backupstore is the default place `backup` keeps a bundle, and the
// manifest that records it (docs/design/state.md, "The backup store"): the
// naming of a bundle directory, the manifest's shape and its writer. The paths are layout.BackupStore's, and the directories' checks are
// files.SecureBackupDirectories's; a bundle's contents are the hook's.
package backupstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"time"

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

var (
	// bundleName is the one definition of a valid bundle name: the
	// TimestampLayout's shape, then optionally -02 to -99. The package's
	// tests pin it to Create's output and to TimestampLayout.
	bundleName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z(-(0[2-9]|[1-9][0-9]))?$`)
)

// ValidName reports whether name is one Create makes: a UTC timestamp, then
// optionally -02 to -99.
func ValidName(name string) bool { return bundleName.MatchString(name) }
