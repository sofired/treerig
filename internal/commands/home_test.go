package commands_test

// A table-driven pinning test for the refusal home.go's checkedHome adds
// (#80): whatever TREERIG_HOME names, no command may derive a control home or
// a router state directory from it when it is the filesystem root, this
// process's own home directory, or anything above it. Exercised through
// every entry point that reaches resolveControlHome/resolveRouterState
// today (RouterUp, Doctor, ConfigValidate and both branches of
// UnlockGlobal), so a future call site that bypasses them — the gap an
// earlier round of review found and this test closed — would need to newly
// invent its own way past this test too, not just skip the ones already
// here.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/logger"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run"
)

// requireTreerigHomeRefusal fails t unless err is files.AssertSafeHome's own
// refusal, matched by wording rather than merely non-nil: several of these
// entry points can fail for other reasons too, and only this message proves
// TREERIG_HOME is what stopped it.
func requireTreerigHomeRefusal(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a refusal, got nil")
	}
	if !strings.Contains(err.Error(), "Refusing to use") || !strings.Contains(err.Error(), "TREERIG_HOME") {
		t.Fatalf("expected a TREERIG_HOME refusal, got: %v", err)
	}
}

// noRunner fails the test outright if anything ever calls it: none of these
// four entry points should reach a runner at all once TREERIG_HOME is
// refused, so a regression that lets one slip past the refusal and go on to
// touch git or Docker is caught here rather than by whatever that call
// happens to do next.
type noRunner struct{ t *testing.T }

func (n noRunner) Run(context.Context, run.Spec) (run.Result, error) {
	n.t.Helper()
	n.t.Fatal("unexpected Run call: TREERIG_HOME should have been refused before anything ran")
	return run.Result{}, nil
}

func (n noRunner) Which(string) bool {
	n.t.Helper()
	n.t.Fatal("unexpected Which call: TREERIG_HOME should have been refused before anything ran")
	return false
}

func TestTreerigHomeRefusesUnsafeRoots(t *testing.T) {
	// checkedHome (home.go) computes userHome via layout.HomeDir(getenv) —
	// this test's own Getenv, not a direct read of the real environment —
	// and hands it to files.AssertSafeHome; so fakeHome, returned for
	// "HOME" below, is what every case's TREERIG_HOME is checked against, not
	// this machine's real home directory. No t.Setenv is needed for that:
	// as of review round 3, AssertAdoptableControlHome no longer reads the
	// real HOME itself either (files.go's processHomeDir is gone) — it
	// takes userHome as a parameter, the same way AssertSafeHome always
	// has — and this test never reaches it anyway, since checkedHome's own
	// AssertSafeHome check always refuses first.
	fakeHome := registrytest.TempDir(t)

	cases := []struct {
		name string
		home string
	}{
		{"the process's own home directory", fakeHome},
		{"the parent of the process's own home directory", filepath.Dir(fakeHome)},
		{"the filesystem root", string(filepath.Separator)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) (string, bool) {
				switch key {
				case "TREERIG_HOME":
					return tc.home, true
				case "HOME":
					return fakeHome, true
				}
				return "", false
			}

			t.Run("RouterUp", func(t *testing.T) {
				env := &commands.Env{
					CommandName: "treerig", Invocation: "treerig router up",
					Logger: &logger.Recording{}, Getenv: getenv, Runner: noRunner{t},
				}
				requireTreerigHomeRefusal(t, commands.RouterUp(context.Background(), env))
			})

			t.Run("Doctor", func(t *testing.T) {
				env := &commands.Env{
					CommandName: "treerig", Logger: &logger.Recording{}, Getenv: getenv,
					Cwd: registrytest.TempDir(t), Runner: noRunner{t},
				}
				_, err := commands.Doctor(context.Background(), env, commands.OutputOptions{})
				requireTreerigHomeRefusal(t, err)
			})

			t.Run("ConfigValidate", func(t *testing.T) {
				dir := registrytest.TempDir(t)
				config := filepath.Join(dir, "treerig.toml")
				toml := "[project]\nname = \"acme\"\ndomain = \"acme.localhost\"\n[compose]\nfile = \"compose.yaml\"\n"
				if err := os.WriteFile(config, []byte(toml), 0o644); err != nil {
					t.Fatal(err)
				}
				env := &commands.Env{
					CommandName: "treerig", Logger: &logger.Recording{}, Getenv: getenv,
					Cwd: dir, ConfigPath: config, Runner: noRunner{t},
				}
				requireTreerigHomeRefusal(t, commands.ConfigValidate(context.Background(), env))
			})

			t.Run("UnlockGlobal --registry", func(t *testing.T) {
				env := &commands.Env{CommandName: "treerig", Logger: &logger.Recording{}, Getenv: getenv, Runner: noRunner{t}}
				_, err := commands.UnlockGlobal(context.Background(), env, commands.UnlockOptions{Registry: true})
				requireTreerigHomeRefusal(t, err)
			})

			t.Run("UnlockGlobal --router", func(t *testing.T) {
				env := &commands.Env{CommandName: "treerig", Logger: &logger.Recording{}, Getenv: getenv, Runner: noRunner{t}}
				_, err := commands.UnlockGlobal(context.Background(), env, commands.UnlockOptions{Router: true})
				requireTreerigHomeRefusal(t, err)
			})
		})
	}
}

// writeProjectConfig writes a minimal treerig.toml into a fresh directory and
// returns the directory and the file.
func writeProjectConfig(t *testing.T) (dir, config string) {
	t.Helper()
	dir = registrytest.TempDir(t)
	config = filepath.Join(dir, "treerig.toml")
	toml := "[project]\nname = \"acme\"\ndomain = \"acme.localhost\"\n[compose]\nfile = \"compose.yaml\"\n"
	if err := os.WriteFile(config, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, config
}

// TestTreerigHomeMustBePrivateToYou pins files.AssertSafeHome's check of the
// root's owner and mode through the commands that reach it: a root its group
// or others can write, sticky bit or not, is refused by `up` and `backup`
// before they write anything, with the fix named, while the default root and a
// private root under a sticky, world-writable directory such as /tmp keep
// working.
func TestTreerigHomeMustBePrivateToYou(t *testing.T) {
	fakeHome := registrytest.TempDir(t)
	getenvFor := func(root string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			switch {
			case key == "HOME":
				return fakeHome, true
			case key == "TREERIG_HOME" && root != "":
				return root, true
			}
			return "", false
		}
	}

	// A sticky root is refused too: other users could still create a
	// settings.toml in it, which treerig reads.
	for _, tc := range []struct {
		mode os.FileMode
		want []string
	}{
		{0o770, []string{"it can be written by its group or others (mode 0770)", "Run chmod go-w "}},
		{0o777 | os.ModeSticky, []string{"it is a shared directory (mode 1777)", "Point TREERIG_HOME at a private directory of your own inside it"}},
	} {
		t.Run("up and backup refuse a root of mode "+tc.mode.String()+", before writing anything", func(t *testing.T) {
			root := registrytest.TempDir(t)
			if err := os.Chmod(root, tc.mode); err != nil {
				t.Fatal(err)
			}
			dir, config := writeProjectConfig(t)
			env := &commands.Env{
				CommandName: "treerig", Invocation: "treerig", Logger: &logger.Recording{},
				Getenv: getenvFor(root), Cwd: dir, ConfigPath: config, Runner: noRunner{t},
			}
			for name, run := range map[string]func() error{
				"up":     func() error { return commands.Up(context.Background(), env, commands.UpOptions{}) },
				"backup": func() error { return commands.Backup(context.Background(), env, commands.BackupOptions{}) },
			} {
				t.Run(name, func(t *testing.T) {
					err := run()
					requireTreerigHomeRefusal(t, err)
					for _, want := range tc.want {
						if !strings.Contains(err.Error(), want) {
							t.Fatalf("the refusal should say %q, got: %v", want, err)
						}
					}
					entries, readErr := os.ReadDir(root)
					if readErr != nil {
						t.Fatal(readErr)
					}
					if len(entries) != 0 {
						t.Fatalf("%s wrote %d entries into the refused root", name, len(entries))
					}
				})
			}
		})
	}

	t.Run("up refuses a settings.toml its group can write, before using any of it", func(t *testing.T) {
		root := registrytest.TempDir(t)
		if err := os.Chmod(root, 0o700); err != nil {
			t.Fatal(err)
		}
		settingsFile := filepath.Join(root, "settings.toml")
		if err := os.WriteFile(settingsFile, []byte("[router]\nport = 8080\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(settingsFile, 0o660); err != nil {
			t.Fatal(err)
		}
		dir, config := writeProjectConfig(t)
		env := &commands.Env{
			CommandName: "treerig", Invocation: "treerig", Logger: &logger.Recording{},
			Getenv: getenvFor(root), Cwd: dir, ConfigPath: config, Runner: noRunner{t},
		}
		err := commands.Up(context.Background(), env, commands.UpOptions{})
		if err == nil || !strings.Contains(err.Error(), "Refusing to read "+settingsFile+": it can be written by its group or others (mode 0660)") {
			t.Fatalf("expected the settings file to be refused, got: %v", err)
		}
	})

	accepted := map[string]func(t *testing.T) string{
		"the default ~/.treerig, which does not exist yet": func(*testing.T) string { return "" },
		"a root that does not exist yet under a sticky, world-writable directory": func(t *testing.T) string {
			shared := registrytest.TempDir(t)
			if err := os.Chmod(shared, 0o777|os.ModeSticky); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(shared, "x")
		},
		"a private root under a sticky, world-writable directory": func(t *testing.T) string {
			shared := registrytest.TempDir(t)
			if err := os.Chmod(shared, 0o777|os.ModeSticky); err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(shared, "x")
			if err := os.Mkdir(root, 0o700); err != nil {
				t.Fatal(err)
			}
			return root
		},
	}
	for name, makeRoot := range accepted {
		t.Run("accepts "+name, func(t *testing.T) {
			dir, config := writeProjectConfig(t)
			env := &commands.Env{
				CommandName: "treerig", Logger: &logger.Recording{}, Getenv: getenvFor(makeRoot(t)),
				Cwd: dir, ConfigPath: config, Runner: noRunner{t},
			}
			if err := commands.ConfigValidate(context.Background(), env); err != nil {
				t.Fatalf("expected the root to be accepted, got: %v", err)
			}
		})
	}
}
