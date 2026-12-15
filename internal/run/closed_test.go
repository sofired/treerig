package run_test

import (
	"context"
	"errors"
	"syscall"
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

func TestOutputClosed(t *testing.T) {
	known := run.WithClosed(context.Background(), nil, func() bool { return true })
	unknown := context.Background()
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		err    error
		result run.Result
		want   bool
	}{
		{"a follower cancelled because a stream closed", unknown, run.ErrStreamsClosed, run.Result{}, true},
		{"any other error", known, errors.New("boom"), run.Result{}, false},
		{"a SIGPIPE death, with no stream known closed", unknown, nil, run.Result{ExitCode: 141, Signal: syscall.SIGPIPE}, true},
		{"a non-zero exit with a stream known closed", known, nil, run.Result{ExitCode: 1}, true},
		{"a non-zero exit with none known closed", unknown, nil, run.Result{ExitCode: 1}, false},
		{"Ctrl-C, even with a stream known closed", known, nil, run.Result{ExitCode: 130, Signal: syscall.SIGINT}, false},
		{"another signal's death, even with a stream known closed", known, nil, run.Result{ExitCode: 143, Signal: syscall.SIGTERM}, false},
		{"exit 0", known, nil, run.Result{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run.OutputClosed(tc.ctx, tc.err, tc.result); got != tc.want {
				t.Fatalf("OutputClosed = %v, want %v", got, tc.want)
			}
		})
	}
}
