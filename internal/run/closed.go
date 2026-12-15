package run

import "context"

// closedContextKey is the context.Value key WithClosed and Closed share,
// unexported so nothing outside this package can collide with it.
type closedContextKey struct{}

// WithClosed carries closed — a channel the entry point closes when a write
// to this process's stdout or stderr finds the other end gone — on ctx, so a
// command that follows something with no end of its own (the log follower
// of `dev`) can stop when nobody is reading any more. A command that is not
// following never looks: its writes are dropped and it finishes. Like
// WithRepeated, it is how the entry point hands a fact to code deep under it
// without that code importing the entry point's package.
func WithClosed(ctx context.Context, closed <-chan struct{}) context.Context {
	return context.WithValue(ctx, closedContextKey{}, closed)
}

// Closed is the channel WithClosed carried on ctx, or nil if none was:
// selecting on a nil channel never fires, so a context that was never given
// one just never reports a closed stream.
func Closed(ctx context.Context) <-chan struct{} {
	closed, _ := ctx.Value(closedContextKey{}).(<-chan struct{})
	return closed
}
