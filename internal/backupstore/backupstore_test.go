package backupstore_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/backupstore"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

const worktreeID = "2b41d9d4-ed88-49c1-be9c-5439bdf6a431"

// newStore is a backup store under a fresh treerig root, its directories made.
func newStore(t *testing.T) layout.BackupStore {
	t.Helper()
	store := layout.BackupStoreLayout(registrytest.TempDir(t), worktreeID)
	if err := os.MkdirAll(store.WorktreeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCreateAndWrite(t *testing.T) {
	at := time.Date(2026, 10, 21, 14, 3, 12, 0, time.UTC)

	t.Run("names a bundle by its UTC timestamp, then -2 and on, up to -99", func(t *testing.T) {
		store := newStore(t)
		want := "20261021T140312Z"
		for n := 1; n <= backupstore.MaxSameSecond; n++ {
			if n > 1 {
				want = fmt.Sprintf("20261021T140312Z-%02d", n)
			}
			got, err := backupstore.Create(store, at.In(time.FixedZone("x", 7200)))
			if err != nil || got != want {
				t.Fatalf("Create %d = %q, %v; want %q", n, got, err, want)
			}
			if info, err := os.Stat(store.Bundle(got)); err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("%s: %v, %v", got, info, err)
			}
			if !backupstore.ValidName(got) {
				t.Fatalf("Create made %q, which is not a valid name", got)
			}
		}
		if _, err := backupstore.Create(store, at); err == nil {
			t.Fatal("a 100th bundle in one second was named")
		}
	})

	t.Run("accepts exactly the names Create makes, and the timestamp layout's shape", func(t *testing.T) {
		stamp := at.Format(backupstore.TimestampLayout)
		if _, err := time.Parse(backupstore.TimestampLayout, stamp); err != nil || !backupstore.ValidName(stamp) {
			t.Fatalf("the layout's own output %q is not valid: %v", stamp, err)
		}
		for _, name := range []string{stamp + "-02", stamp + "-09", stamp + "-10", stamp + "-99"} {
			if !backupstore.ValidName(name) {
				t.Errorf("%q is refused", name)
			}
		}
		for _, name := range []string{"", stamp + "-", stamp + "-0", stamp + "-1", stamp + "-01", stamp + "-00", stamp + "-100", stamp + "-2", stamp + ".json", "x" + stamp, "2026102T140312Z"} {
			if backupstore.ValidName(name) {
				t.Errorf("%q is accepted", name)
			}
		}
	})

	t.Run("names are distinct, and only that many directories exist, when many backups share a second", func(t *testing.T) {
		store := newStore(t)
		const n = 20
		names := make(chan string, n)
		var group sync.WaitGroup
		for range n {
			group.Add(1)
			go func() {
				defer group.Done()
				name, err := backupstore.Create(store, at)
				if err != nil {
					t.Error(err)
					return
				}
				names <- name
			}()
		}
		group.Wait()
		close(names)
		seen := map[string]bool{}
		for name := range names {
			if seen[name] {
				t.Errorf("%q was made twice", name)
			}
			seen[name] = true
		}
		entries, err := os.ReadDir(store.WorktreeDir)
		if err != nil || len(entries) != n || len(seen) != n {
			t.Fatalf("%d names, %d directories, %v; want %d of each", len(seen), len(entries), err, n)
		}
	})

	t.Run("writes exactly the keys of the design's example, in its order", func(t *testing.T) {
		store := newStore(t)
		manifest := backupstore.Manifest{
			RepositoryID: "a08b4892-5111-49f1-a47a-5ab988c7f676", WorktreeID: worktreeID,
			Repository: "/home/sam/src/myapp", Slug: "feature-x", TakenAt: "2026-10-21T14:03:12Z",
		}
		if err := backupstore.Write(store, "20261021T140312Z", manifest); err != nil {
			t.Fatal(err)
		}
		want := "{\n" +
			"  \"version\": 1,\n" +
			"  \"repositoryId\": \"a08b4892-5111-49f1-a47a-5ab988c7f676\",\n" +
			"  \"worktreeId\": \"2b41d9d4-ed88-49c1-be9c-5439bdf6a431\",\n" +
			"  \"repository\": \"/home/sam/src/myapp\",\n" +
			"  \"slug\": \"feature-x\",\n" +
			"  \"bundle\": \"20261021T140312Z\",\n" +
			"  \"takenAt\": \"2026-10-21T14:03:12Z\"\n" +
			"}\n"
		if got, err := os.ReadFile(store.Manifest("20261021T140312Z")); err != nil || string(got) != want {
			t.Fatalf("manifest = %q, %v; want %q", got, err, want)
		}
	})

	t.Run("writes a versioned manifest naming the bundle, mode 0600", func(t *testing.T) {
		store := newStore(t)
		if err := backupstore.Write(store, "20261021T140312Z", backupstore.Manifest{WorktreeID: worktreeID, Slug: "x"}); err != nil {
			t.Fatal(err)
		}
		path := store.Manifest("20261021T140312Z")
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), `"version": 1`) || !strings.Contains(string(data), `"bundle": "20261021T140312Z"`) {
			t.Fatalf("manifest = %q, %v", data, err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("mode: %v, %v", info, err)
		}
	})
}

func TestFind(t *testing.T) {
	t.Run("gives no record to a directory outside the store, whatever sits beside it", func(t *testing.T) {
		store := newStore(t)
		elsewhere := filepath.Join(registrytest.TempDir(t), "20261021T140312Z")
		for _, dir := range []string{elsewhere, filepath.Join(store.Dir, "20261021T140312Z"), filepath.Join(store.Dir, "not-a-uuid", "20261021T140312Z"), store.Bundle("manual"), filepath.Join(store.WorktreeDir, "missing")} {
			if err := os.MkdirAll(dir, 0o700); err != nil && !strings.HasSuffix(dir, "missing") {
				t.Fatal(err)
			}
			if err := os.WriteFile(dir+".json", []byte(`{"version": 9}`), 0o600); err != nil {
				t.Fatal(err)
			}
			record, err := backupstore.Find(store.Home, dir)
			if err != nil || record != (backupstore.Record{}) {
				t.Errorf("%s: record = %+v, %v; want none", dir, record, err)
			}
		}
	})

	t.Run("finds the manifest of a bundle reached through a symbolic link", func(t *testing.T) {
		store := newStore(t)
		if err := os.Mkdir(store.Bundle("20261021T140312Z-02"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := backupstore.Write(store, "20261021T140312Z-02", backupstore.Manifest{WorktreeID: worktreeID, Slug: "x"}); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(registrytest.TempDir(t), "link")
		if err := os.Symlink(store.Bundle("20261021T140312Z-02"), link); err != nil {
			t.Fatal(err)
		}
		record, err := backupstore.Find(store.Home, link)
		if err != nil || record.Problem != "" || record.Manifest.Slug != "x" || record.Path != store.Manifest("20261021T140312Z-02") {
			t.Fatalf("record = %+v, %v", record, err)
		}
	})

	t.Run("calls a manifest that is a symbolic link no record", func(t *testing.T) {
		store := newStore(t)
		if err := os.Mkdir(store.Bundle("20261021T140312Z"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := backupstore.Write(store, "20261021T140312Z", backupstore.Manifest{WorktreeID: worktreeID}); err != nil {
			t.Fatal(err)
		}
		real := filepath.Join(registrytest.TempDir(t), "m.json")
		if err := os.Rename(store.Manifest("20261021T140312Z"), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, store.Manifest("20261021T140312Z")); err != nil {
			t.Fatal(err)
		}
		record, err := backupstore.Find(store.Home, store.Bundle("20261021T140312Z"))
		if err != nil || record.Problem == "" {
			t.Fatalf("record = %+v, %v; want no record", record, err)
		}
	})
}
