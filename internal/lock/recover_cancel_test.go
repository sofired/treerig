package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/procid"
)

// TestSecondLooksHonourContext pins that the one-second second looks of an
// Acquire's recovery end at once when the caller's context does, instead of
// holding a Ctrl-C for judgeDelay.
func TestSecondLooksHonourContext(t *testing.T) {
	abandon := func(t *testing.T, sc Scope) {
		t.Helper()
		lk := New(sc, testOptions(t))
		if _, err := lk.Acquire(context.Background(), "first"); err != nil {
			t.Fatal(err)
		}
		if err := lk.Abandon(); err != nil {
			t.Fatal(err)
		}
	}
	cancelSoon := func(t *testing.T) context.Context {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		timer := time.AfterFunc(50*time.Millisecond, cancel)
		t.Cleanup(func() { timer.Stop(); cancel() })
		return ctx
	}

	t.Run("a cancelled context ends the contradiction's second look", func(t *testing.T) {
		sc := Scope{Target: filepath.Join(t.TempDir(), "worktree"), Description: "worktree main"}
		abandon(t, sc)
		opts := testOptions(t)
		opts.Table.(*fakeTable).states[os.Getpid()] = procid.Status{State: procid.Running, StartTicks: ptr(uint64(0))}
		start := time.Now()
		_, err := New(sc, opts).Acquire(cancelSoon(t), "second")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed >= judgeDelay {
			t.Fatalf("waited %v, want well under %v", elapsed, judgeDelay)
		}
	})

	t.Run("a cancelled context ends the survivor rescan", func(t *testing.T) {
		sc := Scope{Target: filepath.Join(t.TempDir(), "router"), Description: "shared router", Markers: procid.Markers{Project: "treerig-router"}}
		abandon(t, sc)
		opts := testOptions(t)
		opts.Table.(*fakeTable).scans = []procid.Scan{{Procs: []procid.Proc{{PID: 4242, Args: []string{"treerig-router"}}}}}
		start := time.Now()
		_, err := New(sc, opts).Acquire(cancelSoon(t), "second")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed >= judgeDelay {
			t.Fatalf("waited %v, want well under %v", elapsed, judgeDelay)
		}
	})
}
