package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

// discoveryTOML is a config file that loads.
const discoveryTOML = `
[project]
name = "acme"
domain = "acme.localhost"

[compose]
file = "docker/compose.yaml"
`

func TestConfigDiscovery(t *testing.T) {
	// repo makes a repository root in a fresh directory: a .git directory, or
	// a .git file as a linked worktree and a submodule have.
	repo := func(t *testing.T, gitFile bool) string {
		t.Helper()
		root := registrytest.TempDir(t)
		markGit(t, root, gitFile)
		return root
	}
	wantFound := func(t *testing.T, start, want string) {
		t.Helper()
		found, ok, err := config.FindConfigFile(start)
		if err != nil || !ok || found != want {
			t.Fatalf("config.FindConfigFile(%s) = (%q, %v, %v), want (%q, true, nil)", start, found, ok, err, want)
		}
	}
	wantNone := func(t *testing.T, start string) {
		t.Helper()
		found, ok, err := config.FindConfigFile(start)
		if err != nil || ok || found != "" {
			t.Fatalf("config.FindConfigFile(%s) = (%q, %v, %v), want none", start, found, ok, err)
		}
	}

	t.Run("walks upward from a nested directory to the config file at the repository root", func(t *testing.T) {
		root := repo(t, false)
		nested := filepath.Join(root, "apps", "api", "src")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		file := writeConfigIn(t, root)

		wantFound(t, nested, file)

		loaded, err := config.LoadNearest(nested)
		if err != nil {
			t.Fatalf("LoadNearest: %v", err)
		}
		if loaded.File != file {
			t.Errorf("loaded.File = %q, want %q", loaded.File, file)
		}
		if loaded.Root != root {
			t.Errorf("loaded.Root = %q, want %q", loaded.Root, root)
		}
	})

	t.Run("finds the file in a monorepo's root from two levels down, and prefers a nearer one", func(t *testing.T) {
		root := repo(t, false)
		file := writeConfigIn(t, root)
		deep := filepath.Join(root, "packages", "web")
		if err := os.MkdirAll(deep, 0o755); err != nil {
			t.Fatal(err)
		}
		wantFound(t, deep, file)
		nearer := writeConfigIn(t, filepath.Join(root, "packages"))
		wantFound(t, deep, nearer)
	})

	t.Run("checks the directory that has the .git entry before stopping there", func(t *testing.T) {
		for _, gitFile := range []bool{false, true} {
			root := repo(t, gitFile)
			wantFound(t, root, writeConfigIn(t, root))
		}
	})

	t.Run("stops at a .git file, as a linked worktree and a submodule have, and not at the outer repository", func(t *testing.T) {
		outer := repo(t, false)
		writeConfigIn(t, outer)
		for _, name := range []string{"worktree", "submodule"} {
			inner := filepath.Join(outer, name)
			if err := os.MkdirAll(filepath.Join(inner, "src"), 0o755); err != nil {
				t.Fatal(err)
			}
			markGit(t, inner, true)
			wantNone(t, filepath.Join(inner, "src"))
			own := writeConfigIn(t, inner)
			wantFound(t, filepath.Join(inner, "src"), own)
		}
	})

	t.Run("does not find a file in a parent of the repository", func(t *testing.T) {
		parent := registrytest.TempDir(t)
		writeConfigIn(t, parent)
		root := filepath.Join(parent, "repo")
		if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		markGit(t, root, false)
		wantNone(t, filepath.Join(root, "src"))
	})

	t.Run("finds nothing outside any repository, even with a file in the directory itself", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		registrytest.SkipInsideRepository(t, dir)
		writeConfigIn(t, dir)
		wantNone(t, dir)
	})

	t.Run("does not treat a bare repository as one: it has no .git entry, so nothing is found", func(t *testing.T) {
		bare := registrytest.TempDir(t)
		registrytest.SkipInsideRepository(t, bare)
		for _, name := range []string{"objects", "refs"} {
			if err := os.Mkdir(filepath.Join(bare, name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(bare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeConfigIn(t, bare)
		wantNone(t, bare)
	})

	t.Run("ignores a treerig.toml that is not a regular file", func(t *testing.T) {
		root := repo(t, false)
		if err := os.Mkdir(filepath.Join(root, "treerig.toml"), 0o755); err != nil {
			t.Fatal(err)
		}
		wantNone(t, root)
	})

	t.Run("resolves a symbolic link to the working directory first", func(t *testing.T) {
		root := repo(t, false)
		file := writeConfigIn(t, root)
		target := filepath.Join(root, "apps", "api")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(registrytest.TempDir(t), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		wantFound(t, link, file)
	})

	t.Run("ignores GIT_DIR and GIT_CEILING_DIRECTORIES", func(t *testing.T) {
		root := repo(t, false)
		file := writeConfigIn(t, root)
		nested := filepath.Join(root, "a", "b")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		elsewhere := registrytest.TempDir(t)
		t.Setenv("GIT_DIR", filepath.Join(elsewhere, ".git"))
		t.Setenv("GIT_CEILING_DIRECTORIES", root)
		wantFound(t, nested, file)

		outside := registrytest.TempDir(t)
		registrytest.SkipInsideRepository(t, outside)
		writeConfigIn(t, outside)
		t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
		wantNone(t, outside)
	})

	t.Run("fails with one sentence when the repository has no config file", func(t *testing.T) {
		root := repo(t, false)
		_, err := config.LoadNearest(root)
		if err == nil {
			t.Fatal("LoadNearest: expected an error, got none")
		}
		if !clierr.Expected(err) {
			t.Errorf("LoadNearest error is not a CliError-equivalent: %v", err)
		}
		want := "No treerig.toml in this repository. Run 'treerig init' at its root, or pass --config <path>."
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("fails with a different sentence outside any repository", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		registrytest.SkipInsideRepository(t, dir)
		_, err := config.LoadNearest(dir)
		if err == nil {
			t.Fatal("LoadNearest: expected an error, got none")
		}
		if !clierr.Expected(err) {
			t.Errorf("LoadNearest error is not a CliError-equivalent: %v", err)
		}
		want := "This directory is not in a Git repository, so no treerig.toml is searched for. Run 'treerig init' in a repository, or pass --config <path>."
		if err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})
}

// markGit gives dir a .git entry: a directory, or a file as a linked worktree
// and a submodule have.
func markGit(t *testing.T, dir string, asFile bool) {
	t.Helper()
	git := filepath.Join(dir, ".git")
	if asFile {
		if err := os.WriteFile(git, []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.Mkdir(git, 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeConfigIn writes a loadable treerig.toml into dir, creating it, and
// returns the file's path.
func writeConfigIn(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "treerig.toml")
	if err := os.WriteFile(file, []byte(discoveryTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestConfigDiscoveryEdges(t *testing.T) {
	t.Run("a symbolic link to another repository stops at that repository's boundary", func(t *testing.T) {
		outer := registrytest.TempDir(t)
		markGit(t, outer, false)
		writeConfigIn(t, outer)
		// The target is its own repository without a file, inside the outer
		// one's tree; the link sits in the outer repository, next to its file.
		target := registrytest.TempDir(t)
		markGit(t, target, false)
		link := filepath.Join(outer, "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		found, ok, err := config.FindConfigFile(link)
		if err != nil || ok || found != "" {
			t.Fatalf("FindConfigFile(%s) = (%q, %v, %v), want none", link, found, ok, err)
		}
		if _, inRepository, err := config.Discover(link); err != nil || !inRepository {
			t.Fatalf("Discover(%s): inRepository = %v, err = %v, want true", link, inRepository, err)
		}
	})

	t.Run("accepts a symbolic link to a regular file and skips a dangling one", func(t *testing.T) {
		root := registrytest.TempDir(t)
		markGit(t, root, false)
		target := writeConfigIn(t, filepath.Join(root, "shared"))
		sub := filepath.Join(root, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(sub, "treerig.toml")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		found, ok, err := config.FindConfigFile(sub)
		if err != nil || !ok || found != link {
			t.Fatalf("FindConfigFile = (%q, %v, %v), want (%q, true, nil)", found, ok, err, link)
		}

		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		found, ok, err = config.FindConfigFile(sub)
		if err != nil || ok || found != "" {
			t.Fatalf("with a dangling link: FindConfigFile = (%q, %v, %v), want none", found, ok, err)
		}
	})

	t.Run("walks a start directory that does not exist as spelled", func(t *testing.T) {
		root := registrytest.TempDir(t)
		markGit(t, root, false)
		file := writeConfigIn(t, root)
		found, ok, err := config.FindConfigFile(filepath.Join(root, "not", "there"))
		if err != nil || !ok || found != file {
			t.Fatalf("FindConfigFile = (%q, %v, %v), want (%q, true, nil)", found, ok, err, file)
		}
	})

	t.Run("returns an error, not not-found, when the start directory cannot be resolved", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads every directory")
		}
		root := registrytest.TempDir(t)
		markGit(t, root, false)
		locked := filepath.Join(root, "locked")
		inner := filepath.Join(locked, "inner")
		if err := os.MkdirAll(inner, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		found, ok, err := config.FindConfigFile(inner)
		if err == nil {
			t.Fatalf("FindConfigFile = (%q, %v, nil), want an error", found, ok)
		}
	})

	t.Run("returns an error, not not-found, when a treerig.toml cannot be read", func(t *testing.T) {
		// A link to itself fails os.Stat with ELOOP, which is neither not-found
		// nor not-a-directory, so the walk's own error branch answers.
		root := registrytest.TempDir(t)
		markGit(t, root, false)
		if err := os.Symlink("treerig.toml", filepath.Join(root, "treerig.toml")); err != nil {
			t.Fatal(err)
		}
		found, ok, err := config.FindConfigFile(root)
		if err == nil || !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("FindConfigFile = (%q, %v, %v), want an ELOOP error", found, ok, err)
		}
	})

	t.Run("counts an empty stray .git directory as a repository", func(t *testing.T) {
		parent := registrytest.TempDir(t)
		writeConfigIn(t, parent)
		stray := filepath.Join(parent, "stray")
		if err := os.MkdirAll(filepath.Join(stray, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		found, ok, err := config.FindConfigFile(stray)
		if err != nil || ok || found != "" {
			t.Fatalf("FindConfigFile = (%q, %v, %v), want none", found, ok, err)
		}
		if _, inRepository, _ := config.Discover(stray); !inRepository {
			t.Error("Discover: inRepository = false, want true")
		}
	})
}
