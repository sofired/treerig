package run

import (
	"context"
	"errors"
	"time"
)

// closedContextKey is the context.Value key WithClosed and its readers share,
// unexported so nothing outside this package can collide with it.
type closedContextKey struct{}

// closedState is what WithClosed carries.
type closedState struct {
	closed <-chan struct{}
	probe  func() bool
}

// ErrStreamsClosed is the cause CancelOnClosed cancels a context with when
// stdout or stderr has no reader any more.
var ErrStreamsClosed = errors.New("stdout or stderr is closed")

// ClosedProbeInterval is how often CancelOnClosed asks the probe whether a
// stream has closed; a variable so a test need not wait out the real interval.
var ClosedProbeInterval = 250 * time.Millisecond

// WithClosed carries on ctx what the entry point knows of its standard
// streams: closed, a channel it closes when a write, or the probe, finds the
// other end of stdout or stderr gone, and probe, which looks at the
// descriptors at that moment, marks them closed if it finds so, and reports
// whether either is (nil where there is no way to look). Both are fed by
// internal/cli's guard of stdout and stderr, which closes the channel on the
// first write that finds no reader and is what the probe asks. A command that is
// not following never asks: its writes are dropped and it finishes. A
// follower, like the log follower of `dev`, ends through CancelOnClosed. Like
// WithRepeated, it is how the entry point hands a fact to code deep under it
// without that code importing the entry point's package.
func WithClosed(ctx context.Context, closed <-chan struct{}, probe func() bool) context.Context {
	return context.WithValue(ctx, closedContextKey{}, closedState{closed: closed, probe: probe})
}

// IsClosed reports, without waiting, whether stdout or stderr is known to be
// closed: the closed channel has fired, or the probe says so now. A context
// that was never given either reports false.
func IsClosed(ctx context.Context) bool {
	state, _ := ctx.Value(closedContextKey{}).(closedState)
	select {
	case <-state.closed: // nil never fires
		return true
	default:
	}
	return state.probe != nil && state.probe()
}

// CancelOnClosed returns a context that ends, with cause ErrStreamsClosed,
// as soon as stdout or stderr closes, or when ctx ends, whichever comes
// first. A stream already closed ends it before it is returned, so a follower
// started from it never starts. While it runs it listens for the closed
// channel and polls the probe every ClosedProbeInterval, so a follower that
// writes nothing still ends. The CancelFunc releases both; call it when the
// follow is over.
func CancelOnClosed(ctx context.Context) (context.Context, context.CancelFunc) {
	state, _ := ctx.Value(closedContextKey{}).(closedState)
	child, cancel := context.WithCancelCause(ctx)
	release := func() { cancel(nil) }
	if IsClosed(ctx) {
		cancel(ErrStreamsClosed)
		return child, release
	}
	if state.closed == nil && state.probe == nil {
		return child, release
	}
	if state.probe == nil {
		go watchClosed(child, cancel, state, nil, func() {})
		return child, release
	}
	ticker := time.NewTicker(ClosedProbeInterval)
	go watchClosed(child, cancel, state, ticker.C, ticker.Stop)
	return child, release
}

// watchClosed cancels child with ErrStreamsClosed when the closed channel
// fires or a tick finds the probe saying so, and ends with child.
func watchClosed(child context.Context, cancel context.CancelCauseFunc, state closedState, tick <-chan time.Time, stop func()) {
	defer stop()
	for {
		select {
		case <-child.Done():
			return
		case <-state.closed:
			cancel(ErrStreamsClosed)
			return
		case <-tick:
			if state.probe() {
				cancel(ErrStreamsClosed)
				return
			}
		}
	}
}
