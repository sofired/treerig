package commands_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/worktree"
)

// waitClock is a clock a test advances by waiting on it: nothing sleeps.
type waitClock struct {
	mu     sync.Mutex
	now    time.Time
	waited time.Duration
}

// Now is the clock's time.
func (c *waitClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Wait advances the clock by d, unless ctx has ended.
func (c *waitClock) Wait(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	c.waited += d
	return true
}

// Waited is how long the code under test waited, in all.
func (c *waitClock) Waited() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waited
}

// waitClient answers a request for the router's port (80) with router and any
// other port, a service's, with target; a nil handler refuses the connection.
type waitClient struct {
	router, target func(*http.Request) (*http.Response, error)
	mu             sync.Mutex
	asked          int
}

// Do dispatches on the request's port.
func (c *waitClient) Do(request *http.Request) (*http.Response, error) {
	handler := c.target
	if request.URL.Port() == "80" {
		c.mu.Lock()
		c.asked++
		c.mu.Unlock()
		handler = c.router
	}
	if handler == nil {
		return nil, errors.New("connection refused")
	}
	return handler(request)
}

// Asked is how many requests the router saw.
func (c *waitClient) Asked() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked
}

// status is a handler that answers a fixed status.
func status(code int) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("x"))}, nil
	}
}

// waitWith gives tc client and a clock that advances by waiting, and returns
// the clock.
func waitWith(tc *commandstest.TestContext, client *waitClient) *waitClock {
	clock := &waitClock{now: time.Unix(1_000_000, 0)}
	tc.RouteClient, tc.RouteClock = client, clock
	return clock
}

// printedAndWarned splits what a command said into the stdout lines and the
// warnings on stderr.
func printedAndWarned(tc *commandstest.TestContext) (printed, warnings []string) {
	lines, printed := tc.Logger.Snapshot()
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, "warn: "); ok {
			warnings = append(warnings, rest)
		}
	}
	return printed, warnings
}

// interrupting is a router handler that is where Ctrl-C arrives: the first
// request cancels with a SIGINT and is answered 404.
func interrupting(cancel context.CancelCauseFunc) func(*http.Request) (*http.Response, error) {
	var once sync.Once
	return func(request *http.Request) (*http.Response, error) {
		once.Do(func() { cancel(&clierr.Cancelled{Signal: syscall.SIGINT}) })
		return status(http.StatusNotFound)(request)
	}
}

func TestUpWaitsForRoutes(t *testing.T) {
	t.Run("a route that answers is printed at once, without a wait or a note", func(t *testing.T) {
		pw := newPortsWorld(t)
		clock := waitWith(pw.tc, &waitClient{router: status(200)})
		result, err := pw.up(t, commands.UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		printed, warnings := printedAndWarned(pw.tc)
		if len(printed) != len(result.URLs) || len(warnings) != 0 || clock.Waited() != 0 {
			t.Fatalf("printed %q, warned %q, waited %v", printed, warnings, clock.Waited())
		}
	})

	t.Run("a route loaded after a while is printed once it answers", func(t *testing.T) {
		pw := newPortsWorld(t)
		var calls int
		var mu sync.Mutex
		clock := waitWith(pw.tc, &waitClient{
			router: func(request *http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()
				calls++
				if calls <= 4 {
					return status(404)(request)
				}
				return status(200)(request)
			},
			target: status(200),
		})
		if _, err := pw.up(t, commands.UpOptions{}); err != nil {
			t.Fatal(err)
		}
		_, warnings := printedAndWarned(pw.tc)
		if len(warnings) != 0 || clock.Waited() == 0 || clock.Waited() >= 10*time.Second {
			t.Fatalf("warned %q, waited %v", warnings, clock.Waited())
		}
	})

	t.Run("a loaded route whose service does not answer is printed on stdout, with a note on stderr", func(t *testing.T) {
		pw := newPortsWorld(t)
		clock := waitWith(pw.tc, &waitClient{router: status(502)})
		result, err := pw.up(t, commands.UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		printed, warnings := printedAndWarned(pw.tc)
		if len(printed) != len(result.URLs) || len(warnings) != len(result.URLs) {
			t.Fatalf("printed %q, warned %q", printed, warnings)
		}
		for i, url := range result.URLs {
			if !strings.HasSuffix(printed[i], url.URL) || warnings[i] != url.Service+" isn't answering yet: "+url.URL {
				t.Fatalf("printed %q, warned %q for %+v", printed[i], warnings[i], url)
			}
		}
		if clock.Waited() != 0 {
			t.Fatalf("waited %v for a route the router had loaded", clock.Waited())
		}
	})

	t.Run("a route the router never loads is printed after ten seconds, with the advice for the platform", func(t *testing.T) {
		for _, c := range []struct{ os, want string }{
			{"darwin", "On Docker Desktop for macOS the router can miss a route file; restart the router with 'treerig router down', then 'treerig up'."},
			{"linux", "'treerig doctor' says whether it loads."},
		} {
			pw := newPortsWorld(t)
			pw.tc.OS = c.os
			clock := waitWith(pw.tc, &waitClient{router: status(404), target: status(200)})
			result, err := pw.up(t, commands.UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			printed, warnings := printedAndWarned(pw.tc)
			if len(printed) != len(result.URLs) || len(warnings) != len(result.URLs) || !strings.HasSuffix(warnings[0], c.want) {
				t.Fatalf("%s: printed %q, warned %q", c.os, printed, warnings)
			}
			// The world's two routes wait in parallel on one fake clock, so two
			// that wait out the last interval (250 ms) at once both advance it.
			if waited := clock.Waited(); waited < 10*time.Second || waited > 10*time.Second+250*time.Millisecond {
				t.Fatalf("%s: waited %v, want the 10 s budget", c.os, waited)
			}
		}
	})

	t.Run("a router that does not answer is asked again a couple of times, with no note", func(t *testing.T) {
		pw := newPortsWorld(t)
		clock := waitWith(pw.tc, &waitClient{})
		if _, err := pw.up(t, commands.UpOptions{}); err != nil {
			t.Fatal(err)
		}
		_, warnings := printedAndWarned(pw.tc)
		if len(warnings) != 0 || clock.Waited() > time.Second {
			t.Fatalf("warned %q, waited %v", warnings, clock.Waited())
		}
	})

	t.Run("no operation or registry lock is held while it waits, and up takes no development lock", func(t *testing.T) {
		pw := newPortsWorld(t)
		var once sync.Once
		var tried bool
		var lockErr error
		var mu sync.Mutex
		client := &waitClient{target: status(200)}
		client.router = func(request *http.Request) (*http.Response, error) {
			once.Do(func() {
				held, release := context.WithTimeout(context.Background(), 10*time.Second)
				defer release()
				ref := pw.ref(t)
				// The exclusive hold takes the operation lock and the development
				// lock; Ensure takes the worktree and registry locks.
				err := commands.MutateForTest(held, pw.tc.CommandContext, ref, layout.WorktreeHost(ref.Slug, acme), true, func(context.Context) error { return nil })
				if err == nil {
					_, err = pw.tc.Registry.Ensure(held, "")
				}
				mu.Lock()
				tried, lockErr = true, err
				mu.Unlock()
			})
			return status(200)(request)
		}
		waitWith(pw.tc, client)
		if _, err := pw.up(t, commands.UpOptions{}); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if !tried || lockErr != nil {
			t.Fatalf("tried = %v, taking the locks during the wait: %v", tried, lockErr)
		}
	})

	t.Run("a signal during the wait ends the command with the cancellation, nothing printed, the overview refreshed, the locks released", func(t *testing.T) {
		pw := newPortsWorld(t)
		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		waitWith(pw.tc, &waitClient{router: interrupting(cancel), target: status(200)})
		_, err := commands.UpWithContext(ctx, pw.tc.CommandContext, pw.router, pw.index, commands.UpOptions{})
		var cancelled *clierr.Cancelled
		if !errors.As(err, &cancelled) || cancelled.Signal != syscall.SIGINT {
			t.Fatalf("err = %v, want the interruption", err)
		}
		printed, _ := printedAndWarned(pw.tc)
		if reasons := pw.index.Reasons(); len(printed) != 0 || len(reasons) != 1 || reasons[0] != "up" {
			t.Fatalf("printed %q and refreshed %v after the interruption, want nothing printed and one refresh", printed, reasons)
		}
		ref := pw.ref(t)
		held, release := context.WithTimeout(context.Background(), lockedTimeout)
		defer release()
		err = commands.MutateForTest(held, pw.tc.CommandContext, ref, layout.WorktreeHost(ref.Slug, acme), true, func(context.Context) error { return nil })
		if err != nil {
			t.Fatalf("the worktree's locks were still held: %v", err)
		}
	})
}

func TestRouteAddWaitsForTheRoute(t *testing.T) {
	options := commands.RouteAddOptions{Name: "web", Port: 5173, Subdomain: "app"}

	t.Run("a route the router never loads is kept after ten seconds, with a warning and no error", func(t *testing.T) {
		rw := newRouteWorld(t)
		clock := waitWith(rw.tc, &waitClient{router: status(404), target: status(200)})
		if err := rw.add(options); err != nil {
			t.Fatalf("route add: %v", err)
		}
		if clock.Waited() != 10*time.Second {
			t.Fatalf("waited %v, want the 10 s budget", clock.Waited())
		}
		if got := rw.routes(t); len(got) != 1 || got[0].Name != "web" || !hasFile(rw.file("web")) {
			t.Fatalf("recorded %+v, file %v", got, hasFile(rw.file("web")))
		}
		_, warnings := printedAndWarned(rw.tc)
		if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "The router hasn't loaded the route for web yet: http://app.feature-login.acme.localhost.") {
			t.Fatalf("warned %q", warnings)
		}
	})

	t.Run("a route that answers is announced without a wait", func(t *testing.T) {
		rw := newRouteWorld(t)
		clock := waitWith(rw.tc, &waitClient{router: status(200)})
		rw.mustAdd(t, options)
		_, warnings := printedAndWarned(rw.tc)
		if len(warnings) != 0 || clock.Waited() != 0 {
			t.Fatalf("warned %q, waited %v", warnings, clock.Waited())
		}
	})

	t.Run("a loaded route whose host process is stopped says nothing about the wait", func(t *testing.T) {
		rw := newRouteWorld(t)
		clock := waitWith(rw.tc, &waitClient{router: status(502)})
		rw.mustAdd(t, options)
		_, warnings := printedAndWarned(rw.tc)
		for _, warning := range warnings {
			if strings.Contains(warning, "isn't answering yet") || strings.Contains(warning, "hasn't loaded") {
				t.Fatalf("warned %q for a loaded route", warning)
			}
		}
		if clock.Waited() != 0 {
			t.Fatalf("waited %v", clock.Waited())
		}
	})

	t.Run("a signal during the wait ends the command with the cancellation, the route kept, the overview refreshed, the locks released", func(t *testing.T) {
		rw := newRouteWorld(t)
		if hasFile(rw.RouterState.IndexFile) {
			t.Fatal("the overview page exists before route add")
		}
		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		waitWith(rw.tc, &waitClient{router: interrupting(cancel), target: status(200)})
		err := commands.RouteAddWithContext(ctx, rw.tc.CommandContext, nil, options)
		var cancelled *clierr.Cancelled
		if !errors.As(err, &cancelled) || cancelled.Signal != syscall.SIGINT {
			t.Fatalf("err = %v, want the interruption", err)
		}
		if got := rw.routes(t); len(got) != 1 || !hasFile(rw.file("web")) {
			t.Fatalf("recorded %+v", got)
		}
		if !hasFile(rw.RouterState.IndexFile) {
			t.Fatal("the overview page was not refreshed after the interruption")
		}
		ref := worktree.Ref{RepositoryID: rw.ref.RepositoryID, WorktreeID: rw.ref.WorktreeID, Slug: rw.ref.Slug}
		held, release := context.WithTimeout(context.Background(), lockedTimeout)
		defer release()
		if err := commands.MutateForTest(held, rw.tc.CommandContext, ref, layout.WorktreeHost(ref.Slug, acme), true, func(context.Context) error { return nil }); err != nil {
			t.Fatalf("the worktree's locks were still held: %v", err)
		}
	})
}
