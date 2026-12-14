package commands_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/worktree"
)

// lockedTimeout bounds a call that would deadlock if it took a lock the test
// already holds.
const lockedTimeout = 30 * time.Second

func TestUpLockedAndDownLocked(t *testing.T) {
	t.Run("upLocked uses the slug of the registration it is given, not the one it was read under", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		first, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		ctx := context.Background()
		old := first.Registration
		store := tc.Registry.Store(old.RepositoryID)
		if _, err := store.Rename(ctx, old.WorktreeID, old.Slug, "login", registry.Writer{Logger: tc.Logger, Invocation: "treerig", UserHome: w.UserHome}, nil, nil); err != nil {
			t.Fatalf("Rename: %v", err)
		}
		// The registration as it reads after the rename: same ID, new slug.
		renamed := old
		renamed.Slug = "login"
		ref := worktree.Ref{RepositoryID: renamed.RepositoryID, WorktreeID: renamed.WorktreeID, Slug: "login"}
		host := layout.WorktreeHost("login", acme)
		before := len(w.Docker.Specs())

		var urls []commands.ServiceURL
		ctx, cancel := context.WithTimeout(ctx, lockedTimeout)
		defer cancel()
		err = commands.MutateForTest(ctx, tc.CommandContext, ref, host, false, func(ctx context.Context) error {
			var err error
			urls, _, err = commands.UpLockedForTest(ctx, tc.CommandContext, &renamed, ref, 80, commands.UpOptions{})
			return err
		})
		if err != nil {
			t.Fatalf("upLocked under the new slug: %v", err)
		}
		if len(urls) != 2 {
			t.Fatalf("expected two URLs, got %+v", urls)
		}
		for _, u := range urls {
			if !strings.Contains(u.URL, "login."+acme) || strings.Contains(u.URL, "feature-login") {
				t.Fatalf("URL %q does not use the given slug", u.URL)
			}
		}
		got, err := card.ReadIndexCard(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		if err != nil || got == nil || got.Slug != "login" || got.Host != host {
			t.Fatalf("index card = %+v, %v; want slug login at %s", got, err, host)
		}
		composeEnv := ""
		for _, spec := range w.Docker.Specs()[before:] {
			if len(spec.Args) > 0 && spec.Args[0] == "compose" && strings.Contains(strings.Join(spec.Args, " "), " up ") {
				composeEnv = strings.Join(spec.Env, "\n")
			}
		}
		if !strings.Contains(composeEnv, "login."+acme) || strings.Contains(composeEnv, "feature-login") {
			t.Fatalf("Compose environment does not name the given slug:\n%s", composeEnv)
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
			if _, _, err := commands.UpLockedForTest(ctx, tc.CommandContext, &registration, ref, 80, commands.UpOptions{}); err != nil {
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
}
