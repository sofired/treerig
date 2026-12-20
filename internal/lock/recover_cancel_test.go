package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sofired/treerig/internal/procid"
)

// cancelingTable cancels a context the moment the recovery asks its first
// question, so the next thing the code reaches is the second look's wait.
type cancelingTable struct {
	*fakeTable
	cancel   context.CancelFunc
	inspects int
	scans    int
}

func (c *cancelingTable) Inspect(pid int) (procid.Status, error) {
	c.inspects++
	status, err := c.fakeTable.Inspect(pid)
	c.cancel()
	return status, err
}

func (c *cancelingTable) Scan() (procid.Scan, error) {
	c.scans++
	scan, err := c.fakeTable.Scan()
	c.cancel()
	return scan, err
}

// TestSecondLooksHonourContext pins that the second looks of an Acquire's
// recovery wait on its context: cancelled between the first look and the wait,
// each ends with the cancellation and never makes the second look.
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

	t.Run("a context cancelled after the first look ends the contradiction's second look", func(t *testing.T) {
		sc := Scope{Target: filepath.Join(t.TempDir(), "worktree"), Description: "worktree main"}
		abandon(t, sc)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		opts := testOptions(t)
		fake := opts.Table.(*fakeTable)
		fake.states[os.Getpid()] = procid.Status{State: procid.Running, StartTicks: ptr(uint64(0))}
		table := &cancelingTable{fakeTable: fake, cancel: cancel}
		opts.Table = table
		_, err := New(sc, opts).Acquire(ctx, "second")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if table.inspects != 1 {
			t.Fatalf("inspected %d times, want 1: the second look must not run", table.inspects)
		}
	})

	t.Run("a context cancelled after the first scan ends the survivor rescan", func(t *testing.T) {
		sc := Scope{Target: filepath.Join(t.TempDir(), "router"), Description: "shared router", Markers: procid.Markers{Project: "treerig-router"}}
		abandon(t, sc)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		opts := testOptions(t)
		fake := opts.Table.(*fakeTable)
		fake.scans = []procid.Scan{{Procs: []procid.Proc{{PID: 4242, Args: []string{"treerig-router"}}}}}
		table := &cancelingTable{fakeTable: fake, cancel: cancel}
		opts.Table = table
		_, err := New(sc, opts).Acquire(ctx, "second")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if table.scans != 1 {
			t.Fatalf("scanned %d times, want 1: the rescan must not run", table.scans)
		}
	})
}
