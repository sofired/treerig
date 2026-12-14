package commands_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/lock"
	"github.com/sofired/treerig/internal/logger"
	"github.com/sofired/treerig/internal/procid"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/worktree"
)

// nestedRefusal is the exact message a verb gives when it would wait on the
// lock its own caller — host's own hooks or commands — already holds.
func nestedRefusal(host string) string {
	return fmt.Sprintf(
		"This treerig invocation runs inside %s's own hooks or commands, which may hold its lock, so it would wait on itself. "+
			"A hook or command can change other worktrees, but not its own.", host)
}

// inside sets TREERIG_WORKTREE_ID in tc's environment, as a hook of that
// worktree would see it.
func inside(tc *commandstest.TestContext, worktreeID string) {
	tc.Environ = append(tc.Environ, "PATH=/usr/bin", "TREERIG_WORKTREE_ID="+worktreeID)
}

// requireNestedRefusal fails t unless err is exactly the nested-invocation
// refusal naming host.
func requireNestedRefusal(t *testing.T, err error, host string) {
	t.Helper()
	want := nestedRefusal(host)
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// Every verb that takes a worktree's operation lock refuses at once when it
// runs inside that worktree's own environment, where its caller holds the
// lock (#102), and proceeds for any other worktree's.
func TestNestedWorktreeLock(t *testing.T) {
	// A regression would wait on the lock rather than fail; the deadline
	// turns that into a quick failure instead of a 25-minute stall.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("down refuses inside its own worktree, before touching Docker", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		inside(tc, ref.WorktreeID)
		before := len(w.Docker.Calls())

		requireNestedRefusal(t, commands.DownWithContext(ctx, tc.CommandContext), layout.WorktreeHost("feature-login", acme))
		if calls := w.Docker.Calls()[before:]; len(calls) != 0 {
			t.Fatalf("Docker was called after the refusal: %v", calls)
		}
	})

	t.Run("down proceeds inside another worktree's environment", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		inside(tc, "00000000-0000-4000-8000-000000000000")

		if err := commands.DownWithContext(ctx, tc.CommandContext); err != nil {
			t.Fatalf("DownWithContext: %v", err)
		}
	})

	t.Run("down proceeds with no TREERIG_WORKTREE_ID at all", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		tc.Environ = []string{"PATH=/usr/bin"}

		if err := commands.DownWithContext(ctx, tc.CommandContext); err != nil {
			t.Fatalf("DownWithContext: %v", err)
		}
	})

	// Unapproved, as from a hook with no terminal: the refusal must come
	// before the confirmation prompt, and before the Docker inventory.
	t.Run("worktree remove refuses inside its own worktree before Docker or the prompt, and removes nothing", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		inside(tc, ref.WorktreeID)
		before := len(w.Docker.Calls())

		_, err := commands.RemoveWithContext(ctx, tc.CommandContext, &commands.Env{CommandName: "treerig"}, commands.RemoveOptions{})
		requireNestedRefusal(t, err, layout.WorktreeHost("feature-login", acme))
		if calls := w.Docker.Calls()[before:]; len(calls) != 0 {
			t.Fatalf("Docker was called after the refusal: %v", calls)
		}
		if left := w.Docker.Owned(ref, brand.LabelNamespace); len(left) == 0 {
			t.Fatal("resources were removed after the refusal")
		}
		if current, _ := tc.Registry.Current(ctx); current == nil {
			t.Fatal("the registration was removed after the refusal")
		}
	})

	t.Run("up refuses inside its own worktree, before registering or ensuring the router", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		givePorts(tc)
		inside(tc, ref.WorktreeID)
		router := commandstest.NewFakeRouter(80)

		_, err := commands.UpWithContext(ctx, tc.CommandContext, router, &commandstest.FakeIndex{}, commands.UpOptions{})
		requireNestedRefusal(t, err, layout.WorktreeHost("feature-login", acme))
		if router.Ensures() != 0 {
			t.Fatalf("the router was ensured %d time(s) after the refusal", router.Ensures())
		}
	})

	// No registration exists yet to read a slug from — only identity
	// markers, created directly here rather than through `up`, which would
	// also register. The refusal falls back to the slug AllocateSlug would
	// itself start from for this branch, under the config's own domain.
	t.Run("up refuses inside its own worktree before it has ever registered, naming its likely slug", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		identity, err := tc.Registry.Identities.Ensure(ctx, w.Root)
		if err != nil {
			t.Fatalf("Ensure identity: %v", err)
		}
		inside(tc, identity.WorktreeID)
		router := commandstest.NewFakeRouter(80)

		_, err = commands.UpWithContext(ctx, tc.CommandContext, router, &commandstest.FakeIndex{}, commands.UpOptions{})
		requireNestedRefusal(t, err, layout.WorktreeHost("feature-login", acme))
		if router.Ensures() != 0 {
			t.Fatalf("the router was ensured %d time(s) after the refusal", router.Ensures())
		}
	})

	t.Run("up proceeds for a checkout with no identity yet, whatever the environment says", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		inside(tc, "00000000-0000-4000-8000-000000000000")

		result, err := commands.UpWithContext(ctx, tc.CommandContext, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		identity, err := tc.Registry.Identities.Inspect(ctx, w.Root, registry.InspectOptions{})
		if err != nil || identity == nil || identity.WorktreeID != result.Registration.WorktreeID {
			t.Fatalf("identity = %+v, %v", identity, err)
		}
	})

	t.Run("up proceeds inside another worktree's environment", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
		tc := w.Context("", acme, nil)
		givePorts(tc)
		inside(tc, "00000000-0000-4000-8000-000000000000")

		if _, err := commands.UpWithContext(ctx, tc.CommandContext, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{}); err != nil {
			t.Fatalf("Up: %v", err)
		}
	})
}

// lockProbe tries to take scope's lock for a short while and reports whether
// it could. A taker in the same process opens the target afresh, so it
// conflicts with a holder in this process exactly as a second treerig would.
// A lock it does take is released again before it returns.
func lockProbe(t *testing.T, scope lock.Scope) (taken bool) {
	t.Helper()
	quiet := 24 * time.Hour
	lk := lock.New(scope, lock.Options{
		Timeout: 300 * time.Millisecond, Retry: 20 * time.Millisecond, NoticeDelay: &quiet,
		Holder: "treerig probe", Logger: logger.Silent{}, Watchdog: -1,
	})
	_, err := lk.Acquire(context.Background(), "treerig probe")
	if err != nil {
		return false
	}
	if err := lk.Release(); err != nil {
		t.Fatalf("Release of the probe's lock: %v", err)
	}
	return true
}

// heldWorld is a registered worktree "feature-login" and the scopes of the
// locks a rename holds over it.
type heldWorld struct {
	w                              *commandstest.World
	tc                             *commandstest.TestContext
	ref                            worktree.Ref
	host                           string
	operation, development, shared lock.Scope
}

// newHeld builds a heldWorld.
func newHeld(t *testing.T) heldWorld {
	t.Helper()
	w := commandstest.New(t, "feature/login", acme)
	ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api")
	markers := procid.Markers{Project: layout.ComposeProjectName(ref.RepositoryID, ref.WorktreeID), WorktreeID: ref.WorktreeID}
	operation, development := lock.WorktreeScopes(w.ControlHome, ref.RepositoryID, ref.WorktreeID, ref.Slug, markers)
	return heldWorld{
		w: w, tc: w.Context("", acme, nil), ref: ref, host: layout.WorktreeHost(ref.Slug, acme),
		operation: operation, development: development, shared: lock.SharedScope(w.ControlHome, ref.RepositoryID),
	}
}

// A top-level rename (#212) renames and then restarts under one hold of the
// worktree's operation and development-session locks, with the repository's
// shared lock nested inside for a connect step. These pin the lock behaviour
// that design rests on (docs/design/locks.md, "Renaming a worktree and
// restarting it"): the locks are held, unbroken, from the first phase through
// the second; the nested shared lock is given back alone; and the worktree's
// own locks cannot be taken again inside the hold, so the restart must run
// under them rather than call a verb that takes them.
func TestWorktreeLocksHeldAcrossRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("the operation and development locks stay held from the rename phase through the restart phase, and are free afterwards", func(t *testing.T) {
		h := newHeld(t)
		tc, ref, host, operation, development := h.tc, h.ref, h.host, h.operation, h.development

		held := func(phase string) {
			t.Helper()
			if lockProbe(t, operation) {
				t.Errorf("another process took the operation lock during the %s phase", phase)
			}
			if lockProbe(t, development) {
				t.Errorf("another process took the development lock during the %s phase", phase)
			}
		}
		err := commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			held("rename")
			// Between the phases is where a separate `up` would have let a
			// second process in; here nothing is released.
			held("restart")
			return nil
		})
		if err != nil {
			t.Fatalf("hold: %v", err)
		}
		if !lockProbe(t, operation) || !lockProbe(t, development) {
			t.Fatal("a lock was still held after the hold returned")
		}
	})

	t.Run("the shared lock nested for a connect is given back alone, and the worktree's locks stay held", func(t *testing.T) {
		h := newHeld(t)
		tc, ref, host, operation, development, shared, repositoryID := h.tc, h.ref, h.host, h.operation, h.development, h.shared, h.ref.RepositoryID

		err := commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			if !lockProbe(t, shared) {
				t.Error("the shared lock was held before the connect step took it")
			}
			err := commands.NestSharedForTest(ctx, tc.CommandContext, repositoryID, func(context.Context) error {
				if lockProbe(t, shared) {
					t.Error("another process took the shared lock inside the connect step")
				}
				return nil
			})
			if err != nil {
				return err
			}
			if !lockProbe(t, shared) {
				t.Error("the shared lock was still held after the connect step")
			}
			if lockProbe(t, operation) || lockProbe(t, development) {
				t.Error("a worktree lock was given back with the shared lock")
			}
			return nil
		})
		if err != nil {
			t.Fatalf("hold: %v", err)
		}
	})

	t.Run("a second take of the worktree's locks inside the hold waits on itself, so the restart cannot call a verb that takes them", func(t *testing.T) {
		h := newHeld(t)
		tc, ref, host := h.tc, h.ref, h.host

		err := commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			inner, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			defer cancel()
			again := commands.MutateForTest(inner, tc.CommandContext, ref, host, false, func(context.Context) error {
				t.Error("the inner action ran: the operation lock was taken twice")
				return nil
			})
			if again == nil || !errors.Is(again, context.DeadlineExceeded) {
				t.Errorf("inner err = %v, want the wait to end at the deadline", again)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("hold: %v", err)
		}
	})

	t.Run("a down from another process waits for the hold and touches nothing while it does", func(t *testing.T) {
		h := newHeld(t)
		w, tc, ref, host := h.w, h.tc, h.ref, h.host
		other := w.Context("", acme, nil)

		err := commands.MutateForTest(ctx, tc.CommandContext, ref, host, true, func(ctx context.Context) error {
			before := len(w.Docker.Calls())
			waiting, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			defer cancel()
			if err := commands.DownWithContext(waiting, other.CommandContext); err == nil {
				t.Error("down finished while the hold was open")
			}
			if calls := w.Docker.Calls()[before:]; len(calls) != 0 {
				t.Errorf("Docker was called while the hold was open: %v", calls)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("hold: %v", err)
		}
	})
}
