package run_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/run"
)

// waitDone fails the test unless ctx ends within a few seconds.
func waitDone(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the context did not end")
	}
}

func TestCancelOnClosed(t *testing.T) {
	t.Run("a stream already closed ends the context before it is returned", func(t *testing.T) {
		closed := make(chan struct{})
		close(closed)
		ctx, cancel := run.CancelOnClosed(run.WithClosed(context.Background(), closed, nil))
		defer cancel()
		if !errors.Is(context.Cause(ctx), run.ErrStreamsClosed) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	})

	t.Run("a probe that already says so ends it too", func(t *testing.T) {
		ctx, cancel := run.CancelOnClosed(run.WithClosed(context.Background(), nil, func() bool { return true }))
		defer cancel()
		if !errors.Is(context.Cause(ctx), run.ErrStreamsClosed) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	})

	t.Run("ends when the channel closes", func(t *testing.T) {
		closed := make(chan struct{})
		ctx, cancel := run.CancelOnClosed(run.WithClosed(context.Background(), closed, nil))
		defer cancel()
		if ctx.Err() != nil {
			t.Fatal("ended before anything closed")
		}
		close(closed)
		waitDone(t, ctx)
		if !errors.Is(context.Cause(ctx), run.ErrStreamsClosed) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	})

	t.Run("ends when a later look finds a stream closed", func(t *testing.T) {
		previous := run.ClosedProbeInterval
		run.ClosedProbeInterval = time.Millisecond
		defer func() { run.ClosedProbeInterval = previous }()
		calls := 0
		probe := func() bool { calls++; return calls > 3 }
		ctx, cancel := run.CancelOnClosed(run.WithClosed(context.Background(), nil, probe))
		defer cancel()
		waitDone(t, ctx)
		if !errors.Is(context.Cause(ctx), run.ErrStreamsClosed) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	})

	t.Run("a context with nothing carried never ends by itself, and its parent still ends it", func(t *testing.T) {
		parent, cancelParent := context.WithCancelCause(context.Background())
		ctx, cancel := run.CancelOnClosed(parent)
		defer cancel()
		if ctx.Err() != nil || run.IsClosed(parent) {
			t.Fatal("reported closed with nothing carried")
		}
		boom := errors.New("boom")
		cancelParent(boom)
		waitDone(t, ctx)
		if !errors.Is(context.Cause(ctx), boom) {
			t.Fatalf("cause = %v, want the parent's", context.Cause(ctx))
		}
	})
}
