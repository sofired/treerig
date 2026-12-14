package commands_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/router"
	"github.com/sofired/treerig/internal/worktree"
)

// lockedTimeout bounds a call that would deadlock if it took a lock the test
// already holds.
const lockedTimeout = 30 * time.Second

// renamedWorld is a worktree brought up as feature-login and then renamed to
// login in the store, with the registration and ref as they read after the
// rename.
type renamedWorld struct {
	*commandstest.World
	tc           *commandstest.TestContext
	registration registry.EnsuredRegistration
	ref          worktree.Ref
	host         string
}

// newRenamedWorld brings a worktree up, then renames its record to login.
func newRenamedWorld(t *testing.T) *renamedWorld {
	t.Helper()
	w := commandstest.New(t, "feature/login", acme)
	tc := w.Context("", acme, nil)
	givePorts(tc)
	first, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
	if err != nil {
		t.Fatalf("Up: %v", err)
	}
	old := first.Registration
	writer := registry.Writer{Logger: tc.Logger, Invocation: "treerig", UserHome: w.UserHome}
	if _, err := tc.Registry.Store(old.RepositoryID).Rename(context.Background(), old.WorktreeID, old.Slug, "login", writer, nil, nil); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	// The registration as it reads after the rename: same ID, new slug.
	renamed := old
	renamed.Slug = "login"
	return &renamedWorld{
		World: w, tc: tc, registration: renamed,
		ref:  worktree.Ref{RepositoryID: renamed.RepositoryID, WorktreeID: renamed.WorktreeID, Slug: "login"},
		host: layout.WorktreeHost("login", acme),
	}
}

func TestUpLockedAndDownLocked(t *testing.T) {
	t.Run("upLocked uses the slug and the router port it is given, not the ones it was read under", func(t *testing.T) {
		r := newRenamedWorld(t)
		before := len(r.Docker.Specs())

		var urls []commands.ServiceURL
		ctx, cancel := context.WithTimeout(context.Background(), lockedTimeout)
		defer cancel()
		err := commands.MutateForTest(ctx, r.tc.CommandContext, r.ref, r.host, false, func(ctx context.Context) error {
			var err error
			urls, _, err = commands.UpLockedForTest(ctx, r.tc.CommandContext, &r.registration.WorktreeRegistration, r.ref, nil, 8080, commands.UpOptions{})
			return err
		})
		if err != nil {
			t.Fatalf("upLocked under the new slug: %v", err)
		}
		if len(urls) != 2 {
			t.Fatalf("expected two URLs, got %+v", urls)
		}
		for _, u := range urls {
			if !strings.Contains(u.URL, "login."+acme+":8080") || strings.Contains(u.URL, "feature-login") {
				t.Fatalf("URL %q does not use the given slug and port", u.URL)
			}
		}
		got, err := card.ReadIndexCard(r.ControlHome, r.ref.RepositoryID, r.ref.WorktreeID)
		if err != nil || got == nil || got.Slug != "login" || got.Host != r.host {
			t.Fatalf("index card = %+v, %v; want slug login at %s", got, err, r.host)
		}
		composeEnv := ""
		for _, spec := range r.Docker.Specs()[before:] {
			if len(spec.Args) > 0 && spec.Args[0] == "compose" && strings.Contains(strings.Join(spec.Args, " "), " up ") {
				composeEnv = strings.Join(spec.Env, "\n")
			}
		}
		if !strings.Contains(composeEnv, "login."+acme+":8080") || strings.Contains(composeEnv, "feature-login") {
			t.Fatalf("Compose environment does not name the given slug and port:\n%s", composeEnv)
		}
		fragments, err := router.ListFragments(r.tc.RouterState)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, f := range fragments {
			if f.WorktreeID != r.ref.WorktreeID {
				continue
			}
			found++
			data, err := os.ReadFile(f.Path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "login."+acme) || strings.Contains(string(data), "feature-login") {
				t.Fatalf("route fragment %s does not name the new host:\n%s", f.Path, data)
			}
		}
		if found == 0 {
			t.Fatalf("no route fragment written for the worktree: %+v", fragments)
		}
	})

	t.Run("upLocked and downLocked run inside a held mutate without waiting on it", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		first, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		registration := first.Registration
		ref := worktree.Ref{RepositoryID: registration.RepositoryID, WorktreeID: registration.WorktreeID, Slug: registration.Slug}
		host := layout.WorktreeHost(ref.Slug, registration.Domain)

		ctx, cancel := context.WithTimeout(context.Background(), lockedTimeout)
		defer cancel()
		var wasRunning bool
		err = commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			if _, _, err := commands.UpLockedForTest(ctx, tc.CommandContext, &registration.WorktreeRegistration, ref, nil, 80, commands.UpOptions{}); err != nil {
				return err
			}
			// A service running now, as the hold sees it: downLocked asks Docker
			// under the hold, not before it.
			w.Docker.Up(ref, brand.LabelNamespace, "api")
			current, err := tc.Registry.Current(ctx)
			if err != nil {
				return err
			}
			wasRunning, err = commands.DownLockedForTest(ctx, tc.CommandContext, current, ref)
			return err
		})
		if err != nil {
			t.Fatalf("upLocked then downLocked under one hold: %v", err)
		}
		if !wasRunning {
			t.Fatalf("downLocked should have found the running service")
		}
	})

	t.Run("upLocked connects the shared services, nesting the shared lock inside an exclusive hold", func(t *testing.T) {
		w := newSharedWorld(t)
		tc := w.context("")
		result := w.mustUp(t, tc)
		ref := refOf(result)
		id := w.mailpit(t, tc)
		network := w.Docker.WorktreeDefaultNetwork(ref)
		if got := w.Docker.Aliases(id, network); len(got) != 1 {
			t.Fatalf("aliases = %v after up: the setup's own connect did not happen", got)
		}
		// The attachment is dropped, so only upLocked's own connect can restore it.
		if err := w.Docker.Detach(id, network); err != nil {
			t.Fatal(err)
		}
		if got := w.Docker.Aliases(id, network); len(got) != 0 {
			t.Fatalf("aliases = %v after detaching", got)
		}

		ctx, cancel := context.WithTimeout(context.Background(), lockedTimeout)
		defer cancel()
		host := layout.WorktreeHost(ref.Slug, result.Registration.Domain)
		err := commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			_, _, err := commands.UpLockedForTest(ctx, tc.CommandContext, &result.Registration.WorktreeRegistration, ref, []string{"mailpit"}, 80, commands.UpOptions{})
			return err
		})
		if err != nil {
			t.Fatalf("upLocked with shared services under an exclusive hold: %v", err)
		}
		if got := w.Docker.Aliases(id, network); len(got) != 1 {
			t.Fatalf("aliases = %v: the shared connect did not happen", got)
		}
	})

	t.Run("downLocked uses the slug of the registration it is given", func(t *testing.T) {
		r := newRenamedWorld(t)
		r.Docker.Up(r.ref, brand.LabelNamespace, "api")
		ctx, cancel := context.WithTimeout(context.Background(), lockedTimeout)
		defer cancel()
		var wasRunning bool
		err := commands.MutateForTest(ctx, r.tc.CommandContext, r.ref, r.host, false, func(ctx context.Context) error {
			var err error
			wasRunning, err = commands.DownLockedForTest(ctx, r.tc.CommandContext, &r.registration.WorktreeRegistration, r.ref)
			return err
		})
		if err != nil {
			t.Fatalf("downLocked under the new slug: %v", err)
		}
		if !wasRunning {
			t.Fatal("downLocked should have found the running service")
		}
		// The route files are the worktree's by ID, and all gone.
		fragments, err := router.ListFragments(r.tc.RouterState)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fragments {
			if f.WorktreeID == r.ref.WorktreeID {
				t.Fatalf("route fragment %s survived downLocked", f.Path)
			}
		}
		lines, _ := r.tc.Logger.Snapshot()
		said := strings.Join(lines, "\n")
		if !strings.Contains(said, "Stopping "+r.host+".") {
			t.Fatalf("downLocked did not name the given host:\n%s", said)
		}
		for _, spec := range r.Docker.Specs() {
			if len(spec.Args) > 1 && spec.Args[0] == "compose" && strings.Contains(strings.Join(spec.Args, " "), " down") {
				if env := strings.Join(spec.Env, "\n"); strings.Contains(env, "feature-login") {
					t.Fatalf("Compose down ran with the old slug:\n%s", env)
				}
			}
		}
	})
}
