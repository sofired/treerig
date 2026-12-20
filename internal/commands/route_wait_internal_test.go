package commands

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stepClock is a routeClock a test advances by waiting on it.
type stepClock struct {
	mu     sync.Mutex
	now    time.Time
	waited time.Duration
}

// Now is the clock's time.
func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Wait advances the clock by d, unless ctx has ended.
func (c *stepClock) Wait(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	c.waited += d
	return true
}

// portOf is the TCP port a test server listens on.
func portOf(server *httptest.Server) int { return server.Listener.Addr().(*net.TCPAddr).Port }

func TestAwaitRoutes(t *testing.T) {
	const host = "web.main.acme.localhost"
	// answer serves one status for every request.
	answer := func(status int, requests *atomic.Int32) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			if r.Host != host {
				t.Errorf("Host = %q, want %q", r.Host, host)
			}
			w.WriteHeader(status)
		})
	}
	for _, c := range []struct {
		name string
		// router and target are the statuses the fakes answer; 0 means no
		// server listens.
		router, target int
		verdict        routeVerdict
		// spends says whether the whole budget is spent waiting.
		spends bool
	}{
		{"router 404, target 404: the service's own", 404, 404, routeAnswering, false},
		{"router 404, target 200: not loaded, the budget is spent", 404, 200, routeUnloaded, true},
		{"router 200: loaded", 200, 200, routeAnswering, false},
		{"router 502: loaded, the target is down", 502, 0, routeLoadedDown, false},
		{"router not answering", 0, 200, routeNoRouter, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var routerRequests, targetRequests atomic.Int32
			start := func(status int, requests *atomic.Int32) int {
				if status == 0 {
					// A port that was open and is closed: connection refused.
					server := httptest.NewServer(http.NotFoundHandler())
					port := portOf(server)
					server.Close()
					return port
				}
				server := httptest.NewServer(answer(status, requests))
				t.Cleanup(server.Close)
				return portOf(server)
			}
			routerPort := start(c.router, &routerRequests)
			targetPort := start(c.target, &targetRequests)
			clock := &stepClock{now: time.Unix(1_000_000, 0)}
			cctx := &CommandContext{RouteClient: &http.Client{}, RouteClock: clock}
			results, err := cctx.awaitRoutes(context.Background(), routerPort, []routeTarget{
				{claim: host, host: host, path: "/", targetPort: targetPort, service: "web"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].verdict != c.verdict {
				t.Fatalf("results = %+v, want verdict %v", results, c.verdict)
			}
			if c.spends != (clock.waited == routeWaitBudget) || (!c.spends && clock.waited != 0) {
				t.Fatalf("waited %v", clock.waited)
			}
			if !c.spends && c.router != 0 && routerRequests.Load() != 1 {
				t.Fatalf("the router saw %d requests, want 1", routerRequests.Load())
			}
		})
	}

	t.Run("probes the routes in parallel, each on its own verdict", func(t *testing.T) {
		var seen atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen.Add(1)
			if r.Host == "a.localhost" {
				w.WriteHeader(200)
				return
			}
			w.WriteHeader(502)
		}))
		defer server.Close()
		cctx := &CommandContext{RouteClient: &http.Client{}, RouteClock: &stepClock{now: time.Unix(1, 0)}}
		results, err := cctx.awaitRoutes(context.Background(), portOf(server), []routeTarget{
			{claim: "a.localhost", host: "a.localhost", path: "/", targetPort: 1},
			{claim: "b.localhost", host: "b.localhost", path: "/", targetPort: 1},
		})
		if err != nil || len(results) != 2 || results[0].verdict != routeAnswering || results[1].verdict != routeLoadedDown {
			t.Fatalf("results = %+v, %v", results, err)
		}
	})

	t.Run("asks nothing without a client", func(t *testing.T) {
		cctx := &CommandContext{}
		results, err := cctx.awaitRoutes(context.Background(), 80, []routeTarget{{host: "a.localhost", path: "/"}})
		if results != nil || err != nil {
			t.Fatalf("results = %+v, %v", results, err)
		}
	})
}
