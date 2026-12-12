package registry_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/stateformat"
)

func TestRemovalMarker(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*registry.Store, string) {
		t.Helper()
		controlHome := claimedHome(t)
		writeMinimalRecord(t, controlHome, repoA, wtA, "feature-login", acmeDomain, "complete")
		return registry.NewStore(controlHome, repoA), controlHome
	}

	t.Run("is absent until a removal starts, and then says so", func(t *testing.T) {
		store, controlHome := setup(t)
		if removing, err := store.Removing(wtA); err != nil || removing {
			t.Fatalf("Removing = %v, %v; want false before any removal", removing, err)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		if removing, err := store.Removing(wtA); err != nil || !removing {
			t.Fatalf("Removing = %v, %v; want true once marked", removing, err)
		}
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "format 1\n" {
			t.Fatalf("marker = %q, want its format line alone", data)
		}
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("marker mode = %v, %v; want 0600", info.Mode().Perm(), err)
		}
		requireRegistryFree(t, controlHome)
	})

	t.Run("leaves the registration untouched, and a scan of the registry still reads it", func(t *testing.T) {
		store, _ := setup(t)
		before, err := os.ReadFile(store.RecordPath(wtA))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(store.RecordPath(wtA))
		if err != nil || string(before) != string(after) {
			t.Fatalf("the record changed: %v\n%s\n%s", err, before, after)
		}
		records, problems, err := store.Scan()
		if err != nil || len(records) != 1 || len(problems) != 0 {
			t.Fatalf("Scan = %v, %v, %v; the marker is not a record", records, problems, err)
		}
	})

	t.Run("is idempotent", func(t *testing.T) {
		store, _ := setup(t)
		for range 2 {
			if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("goes with the registration when removal completes", func(t *testing.T) {
		store, _ := setup(t)
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		if removed, err := store.Remove(ctx, wtA, "feature-login", testWriter); err != nil || !removed {
			t.Fatalf("Remove = %v, %v", removed, err)
		}
		if removing, err := store.Removing(wtA); err != nil || removing {
			t.Fatalf("Removing = %v, %v; the marker should be gone", removing, err)
		}
	})

	t.Run("is dropped by a removal that finds the registration already gone", func(t *testing.T) {
		store, _ := setup(t)
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(store.RecordPath(wtA)); err != nil {
			t.Fatal(err)
		}
		if removed, err := store.Remove(ctx, wtA, "feature-login", testWriter); err != nil || removed {
			t.Fatalf("Remove = %v, %v; there was no registration to remove", removed, err)
		}
		if removing, _ := store.Removing(wtA); removing {
			t.Fatal("an orphaned marker survived")
		}
	})

	t.Run("is taken away by clearing, which does not mind there being none", func(t *testing.T) {
		store, _ := setup(t)
		if err := store.ClearRemoving(ctx, wtA, testWriter); err != nil {
			t.Fatal(err)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		if err := store.ClearRemoving(ctx, wtA, testWriter); err != nil {
			t.Fatal(err)
		}
		if removing, _ := store.Removing(wtA); removing {
			t.Fatal("the marker survived clearing")
		}
	})

	t.Run("refuses to mark a registration another slug now owns, writing nothing", func(t *testing.T) {
		store, _ := setup(t)
		if err := store.MarkRemoving(ctx, wtA, "someone-else", testWriter); err == nil {
			t.Fatal("expected a refusal")
		}
		if removing, _ := store.Removing(wtA); removing {
			t.Fatal("a marker was written")
		}
	})

	t.Run("refuses to mark a worktree that is not registered", func(t *testing.T) {
		store, _ := setup(t)
		if err := store.MarkRemoving(ctx, wtB, "feature-login", testWriter); err == nil {
			t.Fatal("expected a refusal")
		}
	})

	t.Run("refuses a marker of a newer format, and neither rewrites nor clears it", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		newer := "format 2\nsomething a newer treerig added\n"
		if err := os.WriteFile(file, []byte(newer), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := store.Removing(wtA)
		if !errors.Is(err, stateformat.ErrNewer) {
			t.Fatalf("Removing: %v, want the newer-format refusal", err)
		}
		want := "Refusing to use the removal marker " + file + ": it is format 2, written by a newer treerig, and this build reads format 1. Upgrade treerig, then run this again."
		if err == nil || err.Error() != want {
			t.Fatalf("Removing: %v\nwant: %s", err, want)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); !errors.Is(err, stateformat.ErrNewer) {
			t.Fatalf("MarkRemoving: %v, want the newer-format refusal", err)
		}
		if err := store.ClearRemoving(ctx, wtA, testWriter); !errors.Is(err, stateformat.ErrNewer) {
			t.Fatalf("ClearRemoving: %v, want the newer-format refusal", err)
		}
		if data, _ := os.ReadFile(file); string(data) != newer {
			t.Fatalf("the newer marker was changed: %q", data)
		}
	})

	t.Run("is not deleted, nor is the registration, when it is of a newer format", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.WriteFile(file, []byte("format 2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		removed, err := store.Remove(ctx, wtA, "feature-login", testWriter)
		if !errors.Is(err, stateformat.ErrNewer) || removed {
			t.Fatalf("Remove = %v, %v; want the newer-format refusal", removed, err)
		}
		if _, statErr := os.Stat(store.RecordPath(wtA)); statErr != nil {
			t.Fatalf("the registration went: %v", statErr)
		}
		if data, _ := os.ReadFile(file); string(data) != "format 2\n" {
			t.Fatalf("the newer marker was changed: %q", data)
		}
	})

	t.Run("reports the registration gone, with the marker named, when only the marker cannot be deleted", func(t *testing.T) {
		store, controlHome := setup(t)
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		store.FailMarkerRemoval(errors.New("disk on fire"))
		removed, err := store.Remove(ctx, wtA, "feature-login", testWriter)
		if !removed || err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "disk on fire") {
			t.Fatalf("Remove = %v, %v; want removed with an error naming the marker", removed, err)
		}
		if _, statErr := os.Stat(store.RecordPath(wtA)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("the registration is still there: %v", statErr)
		}
		// Nothing needs the marker once no registration names it: the next
		// Remove, with the deletion working, takes it away.
		fresh := registry.NewStore(controlHome, repoA)
		if removed, err := fresh.Remove(ctx, wtA, "feature-login", testWriter); err != nil || removed {
			t.Fatalf("second Remove = %v, %v; want no registration and no error", removed, err)
		}
		if removing, _ := fresh.Removing(wtA); removing {
			t.Fatal("the orphaned marker survived the second Remove")
		}
	})

	t.Run("does not take a file with no version, or an unknown one, for a marker", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		for _, contents := range []string{"", "removing\n", "format 0\n", "format one\n", "format 1\nextra\n"} {
			if err := os.WriteFile(file, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			removing, err := store.Removing(wtA)
			if err == nil || removing || errors.Is(err, stateformat.ErrNewer) || !strings.Contains(err.Error(), file) {
				t.Fatalf("%q: Removing = %v, %v; want an error naming the file", contents, removing, err)
			}
		}
	})

	t.Run("does not follow a symbolic link", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		target := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.WriteFile(target, []byte("format 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, file); err != nil {
			t.Fatal(err)
		}
		if removing, err := store.Removing(wtA); err == nil || removing {
			t.Fatalf("Removing = %v, %v; want a refusal", removing, err)
		}
	})

	// withinASecond runs f and fails the test, not the suite, if it blocks.
	withinASecond := func(t *testing.T, f func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { defer close(done); f() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("reading the marker blocked")
		}
	}

	t.Run("refuses a FIFO without blocking on it", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := syscall.Mkfifo(file, 0o600); err != nil {
			t.Fatalf("cannot plant a FIFO: %v", err)
		}
		withinASecond(t, func() {
			// A FIFO is not a symbolic link, so the refusal must not say it is.
			if removing, err := store.Removing(wtA); err == nil || removing || !strings.Contains(err.Error(), "must be a regular file") || strings.Contains(err.Error(), "symbolic link") {
				t.Errorf("Removing = %v, %v; want a refusal that names no symbolic link", removing, err)
			}
		})
	})

	t.Run("refuses a marker longer than a marker can be, as malformed", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.WriteFile(file, []byte("format 1\n"+strings.Repeat("x", 1<<20)), 0o600); err != nil {
			t.Fatal(err)
		}
		removing, err := store.Removing(wtA)
		if err == nil || removing || errors.Is(err, stateformat.ErrNewer) || !strings.Contains(err.Error(), "is not in a format") {
			t.Fatalf("Removing = %v, %v; want the malformed refusal", removing, err)
		}
	})

	t.Run("clears only a marker that reads as current, and leaves any other alone", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		for _, contents := range []string{"garbage\n", "format 2\n", ""} {
			if err := os.WriteFile(file, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := store.ClearRemoving(ctx, wtA, testWriter); err == nil {
				t.Fatalf("%q: ClearRemoving = nil, want a refusal", contents)
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != contents {
				t.Fatalf("%q: the marker was touched: %q, %v", contents, data, err)
			}
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.WriteFile(target, []byte("format 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, file); err != nil {
			t.Fatal(err)
		}
		if err := store.ClearRemoving(ctx, wtA, testWriter); err == nil {
			t.Fatal("ClearRemoving of a symbolic link = nil, want a refusal")
		}
		if _, err := os.Lstat(file); err != nil {
			t.Fatalf("the link was deleted: %v", err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err != nil {
			t.Fatal(err)
		}
		if err := store.ClearRemoving(ctx, wtA, testWriter); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a current marker survived clearing: %v", err)
		}
	})

	t.Run("lets an explicit removal clear a marker that is no marker this build wrote, and says so", func(t *testing.T) {
		for _, c := range []struct {
			name  string
			plant func(t *testing.T, file, outside string)
		}{
			{"garbage", func(t *testing.T, file, _ string) {
				if err := os.WriteFile(file, []byte("not a marker\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
			{"an unknown format", func(t *testing.T, file, _ string) {
				if err := os.WriteFile(file, []byte("format 0\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
			{"a symbolic link", func(t *testing.T, file, outside string) {
				if err := os.Symlink(outside, file); err != nil {
					t.Fatal(err)
				}
			}},
			{"a FIFO", func(t *testing.T, file, _ string) {
				if err := syscall.Mkfifo(file, 0o600); err != nil {
					t.Fatalf("cannot plant a FIFO: %v", err)
				}
			}},
		} {
			t.Run(c.name, func(t *testing.T) {
				store, controlHome := setup(t)
				file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
				outside := filepath.Join(t.TempDir(), "outside")
				if err := os.WriteFile(outside, []byte("format 1\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				c.plant(t, file, outside)

				var removed bool
				var err error
				withinASecond(t, func() { removed, err = store.Remove(ctx, wtA, "feature-login", testWriter) })
				var cleared *registry.ClearedMarker
				if !removed || !errors.As(err, &cleared) || cleared.File != file {
					t.Fatalf("Remove = %v, %v; want the registration removed with a *ClearedMarker naming %s", removed, err, file)
				}
				if _, statErr := os.Lstat(file); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("the marker path survived: %v", statErr)
				}
				if _, statErr := os.Stat(store.RecordPath(wtA)); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("the registration survived: %v", statErr)
				}
				if data, readErr := os.ReadFile(outside); readErr != nil || string(data) != "format 1\n" {
					t.Fatalf("what the link pointed at was touched: %q, %v", data, readErr)
				}
			})
		}
	})

	t.Run("begins an explicit removal over a marker nothing can use, and still refuses a newer one", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.WriteFile(file, []byte("garbage\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err == nil {
			t.Fatal("MarkRemoving replaced a marker it cannot use")
		}
		cleared, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter)
		if err != nil || cleared == nil || cleared.File != file {
			t.Fatalf("BeginRemoval = %+v, %v; want the garbage marker reported as cleared", cleared, err)
		}
		if removing, err := store.Removing(wtA); err != nil || !removing {
			t.Fatalf("Removing = %v, %v; want a current marker now", removing, err)
		}
		if again, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter); err != nil || again != nil {
			t.Fatalf("BeginRemoval over a current marker = %+v, %v", again, err)
		}
		if err := os.WriteFile(file, []byte("format 2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter); !errors.Is(err, stateformat.ErrNewer) {
			t.Fatalf("BeginRemoval over a newer marker: %v", err)
		}
		if data, _ := os.ReadFile(file); string(data) != "format 2\n" {
			t.Fatalf("the newer marker was changed: %q", data)
		}
	})

	t.Run("carries on over a marker it cannot look at, saying so, and still refuses it everywhere else", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		registrytest.PlantUnopenable(t, file)
		if _, err := os.Lstat(file); err != nil {
			t.Fatal(err)
		}

		if err := store.CheckRemovable(wtA); err != nil {
			t.Fatalf("CheckRemovable refused a marker it cannot look at: %v", err)
		}
		// Nothing but an explicit removal recovers: Removing, MarkRemoving
		// and ClearRemoving (what `up` uses) keep refusing.
		if _, err := store.Removing(wtA); err == nil {
			t.Fatal("Removing read a marker it cannot open")
		}
		if err := store.MarkRemoving(ctx, wtA, "feature-login", testWriter); err == nil {
			t.Fatal("MarkRemoving replaced a marker it cannot look at")
		}
		if err := store.ClearRemoving(ctx, wtA, testWriter); err == nil {
			t.Fatal("ClearRemoving deleted a marker it cannot look at")
		}

		cleared, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter)
		if err != nil || cleared == nil || cleared.File != file {
			t.Fatalf("BeginRemoval = %+v, %v; want the unreadable marker reported as replaced", cleared, err)
		}
		if !strings.Contains(cleared.Error(), "Could not read the removal marker") {
			t.Fatalf("the warning does not say the marker could not be read: %q", cleared.Error())
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != registry.RemovalMarkerContents() {
			t.Fatalf("marker = %q, %v; want a current one", data, err)
		}
	})

	t.Run("refuses, and touches nothing, when the marker fails to read for a reason that may pass", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.WriteFile(file, []byte(registry.RemovalMarkerContents()), 0o600); err != nil {
			t.Fatal(err)
		}
		store.FailMarkerRead(&os.PathError{Op: "read", Path: file, Err: syscall.EIO})

		if err := store.CheckRemovable(wtA); !errors.Is(err, syscall.EIO) {
			t.Fatalf("CheckRemovable = %v, want the I/O error", err)
		}
		if _, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter); !errors.Is(err, syscall.EIO) {
			t.Fatalf("BeginRemoval = %v, want the I/O error", err)
		}
		if removed, err := store.Remove(ctx, wtA, "feature-login", testWriter); removed || !errors.Is(err, syscall.EIO) {
			t.Fatalf("Remove = %v, %v; want it refused with the I/O error", removed, err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != registry.RemovalMarkerContents() {
			t.Fatalf("the marker was changed: %q, %v", data, err)
		}
		if found, _ := store.Find(wtA); found == nil {
			t.Fatal("the registration was deleted")
		}
	})

	t.Run("deletes a marker it cannot look at with the registration, and says so", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		registrytest.PlantUnopenable(t, file)

		removed, err := store.Remove(ctx, wtA, "feature-login", testWriter)
		var cleared *registry.ClearedMarker
		if !removed || !errors.As(err, &cleared) || cleared.File != file || !strings.Contains(err.Error(), "Could not read the removal marker") {
			t.Fatalf("Remove = %v, %v; want the registration gone and the unreadable marker reported", removed, err)
		}
		if _, statErr := os.Lstat(file); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("the marker survived: %v", statErr)
		}
		if found, _ := store.Find(wtA); found != nil {
			t.Fatalf("still registered: %+v", found)
		}
	})

	// leftovers is what AtomicWrite would leave beside the marker if it failed.
	leftovers := func(t *testing.T, file string) []string {
		t.Helper()
		found, err := filepath.Glob(file + ".tmp.*")
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	t.Run("begins an explicit removal over an empty directory at the marker's place", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.Mkdir(file, 0o700); err != nil {
			t.Fatal(err)
		}
		cleared, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter)
		if err != nil || cleared == nil || cleared.File != file {
			t.Fatalf("BeginRemoval = %+v, %v; want the directory cleared", cleared, err)
		}
		if removing, err := store.Removing(wtA); err != nil || !removing {
			t.Fatalf("Removing = %v, %v; want a current marker now", removing, err)
		}
		if left := leftovers(t, file); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
	})

	t.Run("refuses a directory with something in it, and leaves it and nothing else behind", func(t *testing.T) {
		store, controlHome := setup(t)
		file := filepath.Join(controlHome, "repositories", repoA, "worktrees", wtA+".removing")
		if err := os.MkdirAll(filepath.Join(file, "keep"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := store.BeginRemoval(ctx, wtA, "feature-login", testWriter)
		if err == nil || !strings.Contains(err.Error(), "Delete it by hand") || !strings.HasSuffix(err.Error(), file) {
			t.Fatalf("BeginRemoval = %v; want a refusal naming the directory", err)
		}
		if _, statErr := os.Stat(filepath.Join(file, "keep")); statErr != nil {
			t.Fatalf("what was in the directory went: %v", statErr)
		}
		if left := leftovers(t, file); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
	})
}
