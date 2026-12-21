package layout_test

import (
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/layout"
)

const (
	repository = "a08b4892-5111-49f1-a47a-5ab988c7f676"
	worktree   = "2b41d9d4-ed88-49c1-be9c-5439bdf6a431"
)

// mapGetenv adapts a map to layout.Getenv, so tests can fix an environment
// without touching the process's real one.
func mapGetenv(values map[string]string) layout.Getenv {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestHomeResolution(t *testing.T) {
	t.Run("prefers an explicit override, then TREERIG_HOME, then the default", func(t *testing.T) {
		withEnv := mapGetenv(map[string]string{brand.HomeEnv: "/env/home"})

		got, err := layout.ResolveHome(withEnv, "/explicit")
		if err != nil || got != "/explicit" {
			t.Fatalf("got %q, %v", got, err)
		}

		got, err = layout.ResolveHome(withEnv, "")
		if err != nil || got != "/env/home" {
			t.Fatalf("got %q, %v", got, err)
		}

		got, err = layout.ResolveHome(mapGetenv(nil), "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasSuffix(got, brand.DefaultHomeDir) {
			t.Fatalf("expected a path ending in %s, got %q", brand.DefaultHomeDir, got)
		}
	})
}

func TestControlHomeResolution(t *testing.T) {
	t.Run("prefers an explicit override, then TREERIG_CONTROL_HOME, then <treerig root>/control-home", func(t *testing.T) {
		withEnv := mapGetenv(map[string]string{brand.ControlHomeEnv: "/env/control"})

		got, err := layout.ResolveControlHome(withEnv, "/explicit")
		if err != nil || got != "/explicit" {
			t.Fatalf("got %q, %v", got, err)
		}

		got, err = layout.ResolveControlHome(withEnv, "")
		if err != nil || got != "/env/control" {
			t.Fatalf("got %q, %v", got, err)
		}

		got, err = layout.ResolveControlHome(mapGetenv(map[string]string{brand.HomeEnv: "/env/home"}), "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := filepath.Join("/env/home", brand.ControlHomeDirName); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}

		got, err = layout.ResolveControlHome(mapGetenv(nil), "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wantSuffix := filepath.Join(brand.DefaultHomeDir, brand.ControlHomeDirName)
		if !strings.HasSuffix(got, wantSuffix) {
			t.Fatalf("expected a path ending in %s, got %q", wantSuffix, got)
		}
	})

	t.Run("an empty TREERIG_CONTROL_HOME resolves to the current directory, like Node's path.resolve('')", func(t *testing.T) {
		withEnv := mapGetenv(map[string]string{brand.ControlHomeEnv: "", brand.HomeEnv: "/should/not/matter"})

		got, err := layout.ResolveControlHome(withEnv, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cwd, err := layout.PhysicalWd()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != cwd {
			t.Fatalf("got %q, want the cwd %q", got, cwd)
		}
	})
}

// collectPathFields walks a layout struct (including its embedded structs)
// and returns every string field's value, regardless of which layer of the
// (embedding-composed) layout struct declared it.
func collectPathFields(v reflect.Value, out map[string]string) {
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		fv := v.Field(i)
		switch fv.Kind() {
		case reflect.Struct:
			collectPathFields(fv, out)
		case reflect.String:
			out[field.Name] = fv.String()
		}
	}
}

func TestBackupStoreLayout(t *testing.T) {
	t.Run("derives the default bundle, its manifest and their directories from the treerig root", func(t *testing.T) {
		s := layout.BackupStoreLayout("/root", worktree)
		for got, want := range map[string]string{
			s.Home:                           "/root",
			s.Dir:                            filepath.Join("/root", "backups"),
			s.WorktreeDir:                    filepath.Join("/root", "backups", worktree),
			s.Bundle("20261021T140312Z"):     filepath.Join("/root", "backups", worktree, "20261021T140312Z"),
			s.Manifest("20261021T140312Z-2"): filepath.Join("/root", "backups", worktree, "20261021T140312Z-2.json"),
		} {
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		}
	})
}

func TestWorktreeLayout(t *testing.T) {
	// A bundle under a worktree's home is counted by `remove`'s plan and
	// deleted with the home: renaming the directory strands both.
	t.Run("keeps bundles under a worktree's home in its backups directory", func(t *testing.T) {
		l := layout.WorktreeLayout("/control", repository, worktree)
		if layout.BackupsDirName != "backups" {
			t.Fatalf("BackupsDirName = %q, want backups", layout.BackupsDirName)
		}
		if want := filepath.Join("/control", "repositories", repository, "instances", worktree, "backups"); l.BackupsDir != want {
			t.Fatalf("BackupsDir = %q, want %q", l.BackupsDir, want)
		}
	})

	t.Run("keeps every path inside the control home", func(t *testing.T) {
		l := layout.WorktreeLayout("/control", repository, worktree)
		paths := map[string]string{}
		collectPathFields(reflect.ValueOf(l), paths)
		if len(paths) == 0 {
			t.Fatalf("expected at least one path field")
		}
		for name, value := range paths {
			relative, err := filepath.Rel("/control", value)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				t.Fatalf("%s = %q is outside the control home (relative: %q)", name, value, relative)
			}
		}
	})

	t.Run("separates locks from state so lock directories can be tiny and long-lived", func(t *testing.T) {
		l := layout.WorktreeLayout("/control", repository, worktree)
		if want := filepath.Join("/control", "locks", "worktrees", repository, worktree); l.LockPath != want {
			t.Fatalf("LockPath = %q, want %q", l.LockPath, want)
		}
		if want := l.LockPath + ".dev"; l.DevelopmentLockPath != want {
			t.Fatalf("DevelopmentLockPath = %q, want %q", l.DevelopmentLockPath, want)
		}
		if want := filepath.Join("/control", "repositories", repository, "instances", worktree); l.Home != want {
			t.Fatalf("Home = %q, want %q", l.Home, want)
		}
		if want := filepath.Join("/control", "repositories", repository, "worktrees", worktree+".json"); l.RecordPath != want {
			t.Fatalf("RecordPath = %q, want %q", l.RecordPath, want)
		}
		if want := filepath.Join("/control", "repositories", repository, "worktrees", worktree+".removing"); l.RemovalPath != want {
			t.Fatalf("RemovalPath = %q, want %q", l.RemovalPath, want)
		}
		if want := filepath.Join("/control", "repositories", repository, "instances", ".deleting-"+worktree); l.QuarantinePath != want {
			t.Fatalf("QuarantinePath = %q, want %q", l.QuarantinePath, want)
		}
	})
}

func TestDerivedNames(t *testing.T) {
	t.Run("produces a stable, short, prefixed Compose project name", func(t *testing.T) {
		name := layout.ComposeProjectName(repository, worktree)
		if again := layout.ComposeProjectName(repository, worktree); name != again {
			t.Fatalf("expected a stable name, got %q then %q", name, again)
		}
		pattern := regexp.MustCompile("^" + brand.Name + "-[0-9a-f]{24}$")
		if !pattern.MatchString(name) {
			t.Fatalf("name %q does not match %s", name, pattern)
		}
		if other := layout.ComposeProjectName(repository, "other"); other == name {
			t.Fatalf("expected a different worktree to produce a different name")
		}
	})

	t.Run("routes a worktree under the project domain", func(t *testing.T) {
		if got := layout.WorktreeHost("feature-login", "acme.localhost"); got != "feature-login.acme.localhost" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestSharedLayout(t *testing.T) {
	t.Run("names the shared project from the repository alone, as a storage name", func(t *testing.T) {
		name := layout.SharedProjectName(repository)
		if again := layout.SharedProjectName(repository); again != name {
			t.Fatalf("not stable: %q then %q", name, again)
		}
		if !regexp.MustCompile("^" + brand.Name + "-shared-[0-9a-f]{24}$").MatchString(name) {
			t.Fatalf("name %q has the wrong shape", name)
		}
		if other := layout.SharedProjectName("another"); other == name {
			t.Fatal("two repositories share a project name")
		}
		// Pinned: a change here strands every running shared service, so it
		// is a migration. sha256("shared:" + repository), first 24 hex.
		if want := "treerig-shared-" + "c2bb8b3b64ebd849cac0bd0c"; name != want {
			t.Fatalf("SharedProjectName = %q, want %q", name, want)
		}
	})

	t.Run("never collides with a worktree's project, whatever its ID", func(t *testing.T) {
		if layout.SharedProjectName(repository) == layout.ComposeProjectName(repository, worktree) {
			t.Fatal("the shared project is a worktree's project")
		}
		if strings.HasPrefix(layout.ComposeProjectName(repository, worktree), brand.SharedProjectPrefix) {
			t.Fatal("a worktree project carries the shared prefix")
		}
	})

	t.Run("places records, the override and the lock apart from every worktree path", func(t *testing.T) {
		l := layout.SharedLayout("/control", repository)
		for got, want := range map[string]string{
			l.Dir:                   filepath.Join("/control", "repositories", repository, "shared"),
			l.RecordPath("mailpit"): filepath.Join("/control", "repositories", repository, "shared", "mailpit.json"),
			l.OverridePath:          filepath.Join("/control", "repositories", repository, "shared", "treerig.override.yaml"),
			l.LockDir:               filepath.Join("/control", "locks", "shared"),
			l.LockPath:              filepath.Join("/control", "locks", "shared", repository),
		} {
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		}
		w := layout.WorktreeLayout("/control", repository, worktree)
		if strings.HasPrefix(l.LockPath, w.WorktreeLocksDir) || strings.HasPrefix(l.Dir, w.RegistryDir) {
			t.Error("a shared path is under a worktree directory")
		}
	})
}

// TestTeardownLayout pins the teardown pin's paths: a storage contract
// (docs/design/teardown.md), apart from the bin directory.
func TestTeardownLayout(t *testing.T) {
	t.Run("the pin and its binaries live under teardown/ in the control home, not bin/", func(t *testing.T) {
		l := layout.ControlLayout("/ctl")
		if l.TeardownDir != filepath.Join("/ctl", "teardown") {
			t.Errorf("TeardownDir = %q", l.TeardownDir)
		}
		if l.PinPath != filepath.Join("/ctl", "teardown", "pin.json") {
			t.Errorf("PinPath = %q", l.PinPath)
		}
		for got, want := range map[string]string{
			l.CosignHome:    filepath.Join("/ctl", "teardown", "cosign"),
			l.CosignTUFRoot: filepath.Join("/ctl", "teardown", "cosign", "tuf"),
			l.CosignTmp:     filepath.Join("/ctl", "teardown", "cosign", "tmp"),
		} {
			if got != want {
				t.Errorf("cosign directory = %q, want %q", got, want)
			}
		}
		if l.TeardownDir == l.BinDir {
			t.Error("the teardown directory is the bin directory")
		}
	})
}
