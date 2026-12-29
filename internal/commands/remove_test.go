package commands_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/worktree"
	"github.com/sofired/treerig/internal/worktreestate"
)

const acme = "acme.localhost"

// ns takes value's address, for the *string fields (LabelNamespace and the
// like) tests need a pointer literal for.
func ns(value string) *string { return &value }

// approved returns options with Yes set, standing in for the interactive
// confirmation prompt.
func approved(options commands.RemoveOptions) commands.RemoveOptions {
	options.Yes = true
	return options
}

// remove runs RemoveWithContext against tc's CommandContext with a bare
// "treerig" Env, the shared entry point every subtest in this file calls.
func remove(t *testing.T, tc *commandstest.TestContext, options commands.RemoveOptions) (*commands.RemoveResult, error) {
	t.Helper()
	return commands.RemoveWithContext(context.Background(), tc.CommandContext, &commands.Env{CommandName: "treerig"}, options)
}

// failingAt wraps a Runner so that the nth Docker call whose arguments contain
// match fails with err, as a daemon that stops answering does.
type failingAt struct {
	run.Runner
	match string
	nth   int
	err   error
	seen  int
}

// Run delegates every call, failing the one picked.
func (r *failingAt) Run(ctx context.Context, spec run.Spec) (run.Result, error) {
	if strings.Contains(" "+strings.Join(spec.Args, " ")+" ", r.match) {
		r.seen++
		if r.seen == r.nth {
			return run.Result{}, r.err
		}
	}
	return r.Runner.Run(ctx, spec)
}

// kinds returns resources' Kind values values, in order, for asserting what a
// removal touched without comparing full OwnedResource values.
func kinds(resources []worktree.OwnedResource) []string {
	var out []string
	for _, resource := range resources {
		out = append(out, resource.Kind)
	}
	return out
}

// exists reports whether path is present on disk, failing the test on any
// error other than absence.
func exists(t *testing.T, path string) bool {
	t.Helper()
	found, err := files.PathExists(path)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// wantErr fails the test unless err is non-nil and its message matches
// pattern.
func wantErr(t *testing.T, err error, pattern string) {
	t.Helper()
	if err == nil || !regexp.MustCompile(pattern).MatchString(err.Error()) {
		t.Fatalf("error = %v, want one matching %q", err, pattern)
	}
}

func TestWorktreeRemove(t *testing.T) {
	ctx := context.Background()

	t.Run("removes the current worktree: resources, home, registration, and identity marker, so the next up starts fresh", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api", "mail")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		if !exists(t, paths.Home) {
			t.Fatal("no home before removal")
		}
		tc := w.Context("", acme, nil)

		result, err := remove(t, tc, approved(commands.RemoveOptions{}))
		if err != nil {
			t.Fatal(err)
		}

		// What stopping removed and what reap found, in inventory order.
		if got := kinds(result.Resources); !reflect.DeepEqual(got, []string{"container", "container", "volume"}) {
			t.Fatalf("kinds = %v", got)
		}
		if !result.Home || !result.Registration || !result.Marker {
			t.Fatalf("result = %+v", result)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
		if exists(t, paths.Home) || exists(t, paths.QuarantinePath) {
			t.Fatal("the home survived")
		}
		if current, _ := tc.Registry.Current(ctx); current != nil {
			t.Fatalf("still registered: %+v", current)
		}
		if identity, _ := tc.Registry.Identities.Inspect(ctx, w.Root, registry.InspectOptions{}); identity != nil {
			t.Fatalf("marker survived: %+v", identity)
		}
		lines, _ := tc.Logger.Snapshot()
		if last := lines[len(lines)-1]; last != "info: Removed feature-login.acme.localhost: 2 containers, 1 volume, home directory, registration, identity marker." {
			t.Fatalf("last line = %q", last)
		}
		// The removal marker it wrote when it started is gone with the registration.
		if exists(t, paths.RemovalPath) {
			t.Fatal("the removal marker survived a completed removal")
		}
	})

	t.Run("keeps the worktree's default backups, and says how many stay and where", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		tc.Home = registrytest.TempDir(t)
		store := layout.BackupStoreLayout(tc.Home, ref.WorktreeID)
		for _, name := range []string{"20261021T140312Z", "20261021T140312Z-02"} {
			if err := os.MkdirAll(store.Bundle(name), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.Manifest(name), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := remove(t, tc, approved(commands.RemoveOptions{})); err != nil {
			t.Fatal(err)
		}
		if !exists(t, store.Bundle("20261021T140312Z")) || !exists(t, store.Manifest("20261021T140312Z-02")) {
			t.Error("a backup in the store was deleted")
		}
		lines, _ := tc.Logger.Snapshot()
		want := "info: 2 backups of this worktree stay in " + store.WorktreeDir + "; nothing deletes them."
		if !slices.Contains(lines, want) {
			t.Errorf("logged %q, want a line %q", lines, want)
		}
	})

	t.Run("says nothing about backups when the store holds none of this worktree's", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		tc.Home = registrytest.TempDir(t)
		if _, err := remove(t, tc, approved(commands.RemoveOptions{})); err != nil {
			t.Fatal(err)
		}
		lines, _ := tc.Logger.Snapshot()
		for _, line := range lines {
			if strings.Contains(line, "backup") {
				t.Errorf("logged %q", line)
			}
		}
	})

	t.Run("finishes an interrupted removal, and the marker goes with the registration", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		// What an interrupted removal left: the marker, beside a registration.
		if err := os.WriteFile(paths.RemovalPath, []byte(registry.RemovalMarkerContents()), 0o600); err != nil {
			t.Fatal(err)
		}
		tc := w.Context("", acme, nil)
		if result, err := remove(t, tc, approved(commands.RemoveOptions{})); err != nil || !result.Registration {
			t.Fatalf("result = %+v, %v", result, err)
		}
		if exists(t, paths.RemovalPath) || exists(t, paths.RecordPath) {
			t.Fatal("the marker or the registration survived")
		}
	})

	t.Run("leaves no removal marker when it fails before it has changed anything", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		tc := w.Context("", acme, nil)
		// The first container listing by project (the plan, before the lock)
		// answers; the second, under the lock and before anything is stopped,
		// does not.
		tc.Runner = &failingAt{Runner: tc.Runner, match: " ps -aq --filter label=com.docker.compose.project=", nth: 2, err: errors.New("Cannot connect to the Docker daemon")}
		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, "Cannot connect to the Docker daemon")
		if exists(t, paths.RemovalPath) {
			t.Fatal("a removal that changed nothing left a marker, so a healthy worktree would read removing")
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 2 {
			t.Fatalf("the worktree's resources = %v", left)
		}
		if !exists(t, paths.Home) || !exists(t, paths.RecordPath) {
			t.Fatal("the home or the registration was touched")
		}
	})

	t.Run("leaves the removal marker when it fails after it has destroyed something", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		tc := w.Context("", acme, nil)
		w.Docker.Add("volume", commandstest.Ownership(ref, brand.LabelNamespace))
		tc.Runner = &failingAt{Runner: tc.Runner, match: " volume rm ", nth: 1, err: errors.New("volume is in use")}
		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, "volume is in use")
		if !exists(t, paths.RemovalPath) {
			t.Fatal("a removal that stopped the containers left no marker")
		}
	})

	t.Run("leaves the worktree reading as removing when a step after the first change fails, until up brings it back", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		tc := w.Context("", acme, nil)
		// The route files are already unrouted when the shared stack is
		// listed, so the failure is one that may have changed something.
		tc.Runner = &failingAt{Runner: tc.Runner, match: " label=dev.treerig.shared=true", nth: 1, err: errors.New("Cannot connect to the Docker daemon")}
		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, "Cannot connect to the Docker daemon")
		if !exists(t, paths.RemovalPath) {
			t.Fatal("a removal that failed after its first change left no marker")
		}
		reads := func() worktree.State {
			t.Helper()
			record := registry.RegisteredWorktree{RepositoryID: ref.RepositoryID, WorktreeID: ref.WorktreeID, Slug: "feature-login", Domain: acme}
			gathered := worktreestate.New(worktreestate.Options{ControlHome: w.ControlHome, Runner: w.Runner, Mounts: commandstest.NoAutomounts})
			return gathered.Current(record, []worktree.ServiceStatus{{Service: "api", State: worktree.Running}}, worktree.DirectoryPresent, "").State
		}
		if got := reads(); got != worktree.StateRemoving {
			t.Fatalf("the worktree reads %q, want removing, whatever its containers say", got)
		}

		upCtx := w.Context("", acme, nil)
		givePorts(upCtx)
		if _, err := up(t, upCtx, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{}); err != nil {
			t.Fatalf("Up: %v", err)
		}
		if exists(t, paths.RemovalPath) {
			t.Fatal("up did not clear the marker")
		}
		if got := reads(); got != worktree.StateRunning {
			t.Fatalf("after up the worktree reads %q, want running by its containers", got)
		}
	})

	t.Run("removes a worktree whose removal marker is garbage, a symbolic link or a FIFO, warning that it went", func(t *testing.T) {
		for _, kind := range []string{"garbage", "a symbolic link", "a FIFO"} {
			t.Run(kind, func(t *testing.T) {
				w := commandstest.New(t, "feature/login", acme)
				ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
				paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
				outside := filepath.Join(t.TempDir(), "outside")
				if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "garbage":
					err = os.WriteFile(paths.RemovalPath, []byte("garbage\n"), 0o600)
				case "a symbolic link":
					err = os.Symlink(outside, paths.RemovalPath)
				default:
					err = syscall.Mkfifo(paths.RemovalPath, 0o600)
				}
				if err != nil {
					t.Fatalf("cannot plant %s: %v", kind, err)
				}
				tc := w.Context("", acme, nil)
				done := make(chan struct{})
				var result *commands.RemoveResult
				go func() {
					defer close(done)
					result, err = remove(t, tc, approved(commands.RemoveOptions{}))
				}()
				select {
				case <-done:
				case <-time.After(30 * time.Second):
					t.Fatal("the removal blocked on the marker")
				}
				if err != nil || result == nil || !result.Registration {
					t.Fatalf("result = %+v, %v", result, err)
				}
				if _, statErr := os.Lstat(paths.RemovalPath); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("the marker path survived: %v", statErr)
				}
				if data, _ := os.ReadFile(outside); string(data) != "keep" {
					t.Fatalf("what the link pointed at was touched: %q", data)
				}
				lines, _ := tc.Logger.Snapshot()
				warned := false
				for _, line := range lines {
					warned = warned || strings.Contains(line, "warn:") && strings.Contains(line, paths.RemovalPath) && strings.Contains(line, "is not one this build wrote") && strings.Contains(line, "This removal goes on and replaces it.")
				}
				if !warned {
					t.Fatalf("no warning naming %s in %q", paths.RemovalPath, lines)
				}
			})
		}
	})

	t.Run("removes a worktree whose removal marker cannot be looked at, warning that it could not be read", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		registrytest.PlantUnopenable(t, paths.RemovalPath)
		tc := w.Context("", acme, nil)

		result, err := remove(t, tc, approved(commands.RemoveOptions{}))
		if err != nil || result == nil || !result.Registration {
			t.Fatalf("result = %+v, %v", result, err)
		}
		if _, statErr := os.Lstat(paths.RemovalPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("the marker path survived: %v", statErr)
		}
		lines, _ := tc.Logger.Snapshot()
		warned := false
		for _, line := range lines {
			warned = warned || strings.Contains(line, "warn:") && strings.Contains(line, paths.RemovalPath) && strings.Contains(line, "Could not read the removal marker") && strings.Contains(line, "This removal goes on and replaces it.")
		}
		if !warned {
			t.Fatalf("no warning that %s could not be read in %q", paths.RemovalPath, lines)
		}
	})

	t.Run("refuses a removal marker of a newer format before it touches anything", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		newer := []byte("format 2\n")
		if err := os.WriteFile(paths.RemovalPath, newer, 0o600); err != nil {
			t.Fatal(err)
		}
		tc := w.Context("", acme, nil)

		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, "written by a newer treerig")
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 2 {
			t.Fatalf("a refused removal touched the worktree's resources: %v", left)
		}
		if !exists(t, paths.Home) || !exists(t, paths.RecordPath) {
			t.Fatal("a refused removal deleted the home or the registration")
		}
		if data, _ := os.ReadFile(paths.RemovalPath); string(data) != string(newer) {
			t.Fatalf("the newer marker was changed: %q", data)
		}
	})

	t.Run("reaps the local worktree through its registration's namespace, not the current config's", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", "dev.other", "api", "mail")
		// The config's own namespace defaults to brand.LabelNamespace
		// ("dev.treerig"), distinct from the "dev.other" the worktree was
		// actually registered and labelled under.
		tc := w.Context("", acme, nil)

		result, err := remove(t, tc, approved(commands.RemoveOptions{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(result.Resources); !reflect.DeepEqual(got, []string{"container", "container", "volume"}) {
			t.Fatalf("kinds = %v", got)
		}
		if left := w.Docker.Owned(ref, "dev.other"); len(left) != 0 {
			t.Fatalf("left behind under the registration's namespace: %v", left)
		}
	})

	// #19: `remove` only tears down what is already there, so —
	// unlike `up` — it loads and proceeds against a [service.index] label
	// or purpose that carries a control character.
	t.Run("proceeds when a service index label or purpose carries a control character", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		tc.Loaded.Config.Service[0].Index = &config.ServiceIndex{Label: "a\tb", Purpose: "the \u202eAPI"}

		if _, err := remove(t, tc, approved(commands.RemoveOptions{})); err != nil {
			t.Fatalf("RemoveWithContext: %v", err)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
	})

	t.Run("cannot ask without a terminal, says to pass --yes, and touches nothing", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)

		_, err := remove(t, tc, commands.RemoveOptions{})
		wantErr(t, err, regexp.QuoteMeta(`Cannot ask for confirmation without a terminal. Pass --yes to remove feature-login.acme.localhost.`))
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 2 {
			t.Fatalf("owned = %v", left)
		}
		if current, _ := tc.Registry.Current(ctx); current == nil || current.Slug != "feature-login" {
			t.Fatalf("current = %+v", current)
		}
	})

	t.Run("shows the plan, asks Remove <host>? [y/N] on a terminal, and removes on y", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		env, question := confirming("y", nil)

		if _, err := commands.RemoveWithContext(ctx, tc.CommandContext, env, commands.RemoveOptions{}); err != nil {
			t.Fatalf("RemoveWithContext: %v", err)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
		if got := question.String(); !strings.HasPrefix(got, "This will permanently remove feature-login.acme.localhost:\n") || !strings.HasSuffix(got, "\nRemove feature-login.acme.localhost? [y/N] ") {
			t.Fatalf("shown %q", got)
		}
	})

	t.Run("an answer that is not y or yes ends with the notice and touches nothing", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		env, _ := confirming("feature-login.acme.localhost", nil)

		_, err := commands.RemoveWithContext(ctx, tc.CommandContext, env, commands.RemoveOptions{})
		var ended *clierr.Error
		if !errors.As(err, &ended) || !ended.Notice || ended.ExitCode != 1 || ended.Message != "Cancelled; nothing changed." {
			t.Fatalf("err = %#v, want the notice with exit 1", err)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 2 {
			t.Fatalf("owned = %v", left)
		}
	})

	t.Run("--yes still prints the plan, and asks nothing", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		env, shown := confirming("n", nil)

		if _, err := commands.RemoveWithContext(ctx, tc.CommandContext, env, commands.RemoveOptions{Yes: true}); err != nil {
			t.Fatalf("RemoveWithContext: %v", err)
		}
		if got := shown.String(); !strings.HasPrefix(got, "This will permanently remove feature-login.acme.localhost:\n") || strings.Contains(got, "[y/N]") {
			t.Fatalf("shown %q", got)
		}
	})

	t.Run("stops before the prompt when a resource cannot be proven ours, and keeps the registration", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		// A volume with this worktree's ownership labels but another project's.
		labels := commandstest.Ownership(ref, brand.LabelNamespace)
		labels["com.docker.compose.project"] = "somebody-else"
		stray := w.Docker.Add("volume", labels)
		tc := w.Context("", acme, nil)
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)

		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, regexp.QuoteMeta("Refusing to touch volume "+stray+": its ownership labels do not match this worktree."))

		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 3 {
			t.Fatalf("owned = %v", left)
		}
		if !exists(t, paths.Home) {
			t.Fatal("the home was removed")
		}
		// Nothing was destroyed, so nothing is pending: the next `up` must not seed over intact data.
		state, err := tc.Registry.Store(ref.RepositoryID).Initialization(ref.WorktreeID, "feature-login")
		if err != nil || state != registry.Complete {
			t.Fatalf("initialization = %v, %v", state, err)
		}
	})

	t.Run("keeps the registration when a reap fails midway, so a retry can finish", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		// Verified when inventoried, and no longer ours when reaped: the volume's
		// fourth inspection (planned, current, owned, then the reap) sees another worktree.
		volume := w.Docker.Owned(ref, brand.LabelNamespace)[1]
		foreign := commandstest.Ownership(ref, brand.LabelNamespace)
		foreign[brand.WorktreeLabel(brand.LabelNamespace)] = "ffffffff-ffff-4fff-8fff-ffffffffffff"
		w.Docker.TamperAfter(volume, 3, foreign)
		tc := w.Context("", acme, nil)

		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, regexp.QuoteMeta("Refusing to touch volume "+volume))

		current, _ := tc.Registry.Current(ctx)
		if current == nil || current.Slug != "feature-login" || current.LabelNamespace == nil || *current.LabelNamespace != "dev.treerig" {
			t.Fatalf("current = %+v", current)
		}
		// Data may already be gone, so the record is pending again: an `up` now would seed, not resume.
		state, _ := tc.Registry.Store(ref.RepositoryID).Initialization(ref.WorktreeID, "feature-login")
		if state != registry.Pending {
			t.Fatalf("initialization = %v", state)
		}
		// The volume is someone else's now; put it back so the retry can finish.
		w.Docker.Labels("volume", volume)[brand.WorktreeLabel(brand.LabelNamespace)] = ref.WorktreeID
		w.Docker.TamperAfter(volume, 1<<30, nil)
		retry, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{}))
		if err != nil || !retry.Registration || !retry.Marker {
			t.Fatalf("retry = %+v, %v", retry, err)
		}
	})

	t.Run("removes another worktree of this repository by slug, including its identity marker", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		other := w.Worktree("other", "feature/other")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		otherRef := w.Register(other, acme, "feature-other", brand.LabelNamespace, "api")

		result, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: "feature-other"}))
		if err != nil {
			t.Fatal(err)
		}
		if result.Target.WorktreeID != otherRef.WorktreeID || !result.Marker {
			t.Fatalf("result = %+v", result)
		}
		otherContext := w.Context(other, acme, nil)
		if current, _ := otherContext.Registry.Current(ctx); current != nil {
			t.Fatalf("other still registered: %+v", current)
		}
		if identity, _ := otherContext.Registry.Identities.Inspect(ctx, other, registry.InspectOptions{}); identity != nil {
			t.Fatal("other's marker survived")
		}
		mine := w.Context("", acme, nil)
		if current, _ := mine.Registry.Current(ctx); current == nil || current.Slug != "feature-login" {
			t.Fatalf("this worktree was touched: %+v", current)
		}
		if listed, _ := mine.Registry.List(ctx); len(listed) != 1 {
			t.Fatalf("list = %+v", listed)
		}
	})

	t.Run("removes an orphaned registration whose Git worktree is gone, stopping its containers, with no marker to remove", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		gone := w.Worktree("gone", "feature/gone")
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		orphan := w.Register(gone, acme, "feature-gone", brand.LabelNamespace, "api")
		w.Git.Forget(gone)
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}

		result, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: orphan.WorktreeID}))
		if err != nil {
			t.Fatal(err)
		}
		if !result.Registration || !result.Home || result.Marker {
			t.Fatalf("result = %+v", result)
		}
		if got := kinds(result.Resources); !reflect.DeepEqual(got, []string{"container", "volume"}) {
			t.Fatalf("kinds = %v", got)
		}
		if listed, _ := w.Context("", acme, nil).Registry.List(ctx); len(listed) != 1 {
			t.Fatalf("list = %+v", listed)
		}
	})

	t.Run("stops a target gracefully when it has containers, and skips the stop when it has none", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		downs := func() int {
			n := 0
			for _, call := range w.Docker.Calls() {
				if strings.HasPrefix(call, "compose ") && strings.HasSuffix(call, " down --remove-orphans") {
					n++
				}
			}
			return n
		}
		// Nothing left to stop: the container already went by hand.
		for _, id := range w.Docker.Owned(ref, brand.LabelNamespace) {
			if w.Docker.Labels("container", id) != nil {
				w.Docker.Handle(ctx, dockerCall("rm", "--force", id))
			}
		}
		if _, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{})); err != nil {
			t.Fatal(err)
		}
		if downs() != 0 {
			t.Fatal("stopped a worktree with no containers")
		}

		other := w.Worktree("other", "feature/other")
		w.Register(other, acme, "feature-other", brand.LabelNamespace, "api")
		if _, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: "feature-other"})); err != nil {
			t.Fatal(err)
		}
		if downs() != 1 {
			t.Fatalf("downs = %d, want 1", downs())
		}
	})

	t.Run("finishes an interrupted removal that left a quarantine directory behind", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		if err := os.RemoveAll(paths.Home); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.QuarantinePath, 0o700); err != nil {
			t.Fatal(err)
		}

		result, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{}))
		if err != nil || !result.Home || exists(t, paths.QuarantinePath) {
			t.Fatalf("result = %+v, %v", result, err)
		}
	})

	t.Run("explains a home it cannot delete, and finishes once the files are reclaimed", func(t *testing.T) {
		// Root ignores mode bits, so the provocation below cannot work as uid 0.
		if os.Getuid() == 0 {
			t.Skip("root ignores mode bits")
		}
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		paths := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		// A directory the owner cannot unlink from stands in for files another uid left behind.
		stubborn := filepath.Join(paths.Home, "data")
		if err := os.Mkdir(stubborn, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stubborn, "base"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(stubborn, 0); err != nil {
			t.Fatal(err)
		}
		reclaim := func() {
			for _, candidate := range []string{filepath.Join(paths.QuarantinePath, "data"), stubborn} {
				_ = os.Chmod(candidate, 0o700)
			}
		}
		t.Cleanup(reclaim)

		_, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{}))
		owner := strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
		wantErr(t, err, `(?s)owned by another user.*chown -R `+owner+` /d.*'treerig remove' again`)
		if current, _ := w.Context("", acme, nil).Registry.Current(ctx); current == nil {
			t.Fatal("the registration went before the home did")
		}
		reclaim()

		retry, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{}))
		if err != nil || !retry.Home || !retry.Registration {
			t.Fatalf("retry = %+v, %v", retry, err)
		}
		if exists(t, paths.Home) || exists(t, paths.QuarantinePath) {
			t.Fatal("the home survived the retry")
		}
	})

	t.Run("refuses a foreign worktree that nothing on disk describes, and removes it from inside its own repository under that project's namespace", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		widgets := w.Worktree("widgets", "main", filepath.Join(w.Base, "widgets-common"))
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		// Registered by a tool version that recorded no namespace, and never brought up: no card either.
		identities := registry.NewIdentityService(widgets, w.Runner, nil)
		identity, err := identities.Ensure(ctx, widgets)
		if err != nil {
			t.Fatal(err)
		}
		writeRecord(t, w, identity, "widgets.localhost", "main", nil)
		oldRef := worktree.Ref{RepositoryID: identity.RepositoryID, WorktreeID: identity.WorktreeID, Slug: "main"}
		w.Docker.Up(oldRef, "dev.oldns", "api")

		_, err = remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: identity.WorktreeID}))
		wantErr(t, err, `^Cannot remove main\.widgets\.localhost from this repository: it belongs to a different one, and nothing on disk records which Docker labels its resources carry\. `+
			`Run 'treerig remove main' from inside the repository that created it\.$`)
		if left := w.Docker.Owned(oldRef, "dev.oldns"); len(left) != 2 {
			t.Fatalf("something was removed: %v", left)
		}

		// From inside the repository, its own treerig.toml says what the
		// registration and the card do not.
		result, err := remove(t, w.Context(widgets, "widgets.localhost", ns("dev.oldns")), approved(commands.RemoveOptions{Identifier: identity.WorktreeID}))
		if err != nil || !result.Registration {
			t.Fatalf("result = %+v, %v", result, err)
		}
		if left := w.Docker.Owned(oldRef, "dev.oldns"); len(left) != 0 {
			t.Fatalf("its resources survived: %v", left)
		}
	})

	t.Run("takes the namespace from the index card before the treerig.toml it runs under, when the registration records none", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		widgets := w.Worktree("widgets", "main", filepath.Join(w.Base, "widgets-common"))
		ref := registerRecordingNothing(t, w, widgets, "widgets.localhost", "main", brand.LabelNamespace)
		w.WriteIndexCard(ref.RepositoryID, ref.WorktreeID, "widgets", "widgets.localhost", "main", "main.widgets.localhost", widgets, "main")

		// Local: run from inside the worktree's repository, whose treerig.toml
		// names another namespace than the one the card and the resources carry.
		result, err := remove(t, w.Context(widgets, "widgets.localhost", ns("dev.config")), approved(commands.RemoveOptions{Identifier: "main"}))
		if err != nil || !result.Registration {
			t.Fatalf("result = %+v, %v", result, err)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 0 {
			t.Fatalf("its resources survived: %v", left)
		}
	})

	t.Run("does nothing, gracefully, when another removal finished while it waited for the lock", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		// The rival wins after this call resolved its target but before it took
		// the lock: the pre-prompt inventory is the seam.
		w.Docker.BeforeFirstCall(func() {
			if _, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{})); err != nil {
				t.Errorf("rival: %v", err)
			}
		})

		late, err := remove(t, tc, approved(commands.RemoveOptions{}))
		if err != nil {
			t.Fatal(err)
		}
		if !late.AlreadyGone || len(late.Resources) != 0 || late.Home || late.Registration || late.Marker {
			t.Fatalf("late = %+v", late)
		}
		lines, _ := tc.Logger.Snapshot()
		if !slices.Contains(lines, "info: feature-login.acme.localhost was already removed while 'treerig remove' was waiting; nothing left to do.") {
			t.Fatalf("lines = %v", lines)
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "info: Removed ") {
				t.Fatalf("claimed a removal: %q", line)
			}
		}
	})

	t.Run("runs again when an up re-labelled the worktree while it waited for the lock", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		w.Docker.BeforeFirstCall(func() {
			identity := &registry.WorktreeIdentity{RepositoryID: ref.RepositoryID, WorktreeID: ref.WorktreeID}
			writeRecord(t, w, identity, acme, "feature-login", ns("dev.other"))
		})

		_, err := remove(t, tc, approved(commands.RemoveOptions{}))
		wantErr(t, err, regexp.QuoteMeta("was re-labelled under dev.other while 'treerig remove' was waiting; run it again"))
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) != 2 {
			t.Fatalf("destroyed something: %v", left)
		}
	})

	t.Run("names what it could not find", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace)
		_, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: "nope"}))
		wantErr(t, err, regexp.QuoteMeta("No worktree is registered as nope."))
		_, err = remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{Identifier: "nope", Domain: "x.localhost"}))
		wantErr(t, err, regexp.QuoteMeta("No worktree is registered as nope under x.localhost."))
	})

	t.Run("refuses when this worktree was never registered", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		_, err := remove(t, w.Context("", acme, nil), approved(commands.RemoveOptions{}))
		wantErr(t, err, regexp.QuoteMeta("This worktree is not registered; nothing to remove. Name another with 'treerig remove <worktree>'."))
	})
}

// writeRecord writes a registry record for identity directly to disk,
// bypassing Ensure, so a test can put a worktree in a state (a recorded
// domain or namespace, in particular) the normal registration path would
// never produce on its own.
func writeRecord(t *testing.T, w *commandstest.World, identity *registry.WorktreeIdentity, domain, slug string, namespace *string) {
	t.Helper()
	store := registry.NewStore(w.ControlHome, identity.RepositoryID)
	record := map[string]any{
		"version": 1, "repositoryId": identity.RepositoryID, "worktreeId": identity.WorktreeID,
		"slug": slug, "domain": domain, "initialization": "complete",
	}
	if namespace != nil {
		record["labelNamespace"] = *namespace
	}
	if err := os.MkdirAll(filepath.Dir(store.RecordPath(identity.WorktreeID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := files.AtomicJSON(store.RecordPath(identity.WorktreeID), record); err != nil {
		t.Fatal(err)
	}
}

// dockerCall builds a run.Spec for a direct `docker` invocation, standing in
// for a container the caller removed by hand rather than through treerig.
func dockerCall(args ...string) run.Spec { return run.Spec{Command: "docker", Args: args} }
