package commands

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/router"
)

// routeClientFunc adapts a function to routeClient.
type routeClientFunc func(request *http.Request) (*http.Response, error)

// Do calls f.
func (f routeClientFunc) Do(request *http.Request) (*http.Response, error) { return f(request) }

// plainResponse is an HTTP response with a status, content type and body.
func plainResponse(status int, contentType, body string) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

// traefikNotFound is the response Traefik gives for a host no route matches.
func traefikNotFound() *http.Response {
	return plainResponse(http.StatusNotFound, "text/plain; charset=utf-8", "404 page not found\n")
}

// routerStateWithRoutes is a router layout whose dynamic directory holds the
// index route and one route file per (service, rule) pair given.
func routerStateWithRoutes(t *testing.T, rules map[string]string) layout.RouterLayout {
	t.Helper()
	state := layout.RouterLayout{DynamicDir: registrytest.TempDir(t)}
	if err := router.WriteIndexFragment(state, 30500); err != nil {
		t.Fatal(err)
	}
	for service, rule := range rules {
		if err := router.WriteFragment(state, doctorRepoA, doctorWorktreeA, service,
			router.NewFragmentDocument("treerig-aaa-"+service, rule, 30501)); err != nil {
			t.Fatal(err)
		}
	}
	return state
}

// portClient routes a request to the handler registered for its loopback
// port, counting the requests each port saw and recording the last one.
type portClient struct {
	mu       sync.Mutex
	handlers map[int]func(*http.Request) (*http.Response, error)
	counts   map[int]int
	last     map[int]*http.Request
}

// newPortClient is a portClient with the given handlers.
func newPortClient(handlers map[int]func(*http.Request) (*http.Response, error)) *portClient {
	return &portClient{handlers: handlers, counts: map[int]int{}, last: map[int]*http.Request{}}
}

// Do dispatches on the request's port; a port with no handler refuses.
func (c *portClient) Do(request *http.Request) (*http.Response, error) {
	_, portText, _ := net.SplitHostPort(request.URL.Host)
	port, _ := strconv.Atoi(portText)
	c.mu.Lock()
	c.counts[port]++
	c.last[port] = request
	handler := c.handlers[port]
	c.mu.Unlock()
	if handler == nil {
		return nil, errors.New("connection refused")
	}
	return handler(request)
}

// count is how many requests port has seen.
func (c *portClient) count(port int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[port]
}

// reply is a handler answering a fixed status.
func reply(status int) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) { return plainResponse(status, "text/plain", "x"), nil }
}

func TestProbeRoute(t *testing.T) {
	const routerPort, targetPort = 1, 2
	target := routeTarget{claim: "web.main.acme.localhost/v1", host: "web.main.acme.localhost", path: "/v1", targetPort: targetPort}
	run := func(client routeClient, budget time.Duration) routeProbeResult {
		return probeRoute(context.Background(), systemClock{}, client, routerPort, target, budget, time.Millisecond)
	}

	t.Run("retries until a route that was not loaded yet answers", func(t *testing.T) {
		var calls atomic.Int32
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){
			routerPort: func(*http.Request) (*http.Response, error) {
				if calls.Add(1) <= 2 {
					return traefikNotFound(), nil
				}
				return plainResponse(200, "text/plain", "ok"), nil
			},
			targetPort: reply(200),
		})
		result := run(client, time.Second)
		if result.answer != answerOK || result.status != 200 || calls.Load() != 3 {
			t.Fatalf("result = %+v after %d calls", result, calls.Load())
		}
	})

	t.Run("a 404 the target gives for the same request is the service's own", func(t *testing.T) {
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){
			routerPort: reply(404), targetPort: reply(404),
		})
		result := run(client, time.Second)
		if result.answer != answerServiceNotFound || result.status != 404 || client.count(routerPort) != 1 {
			t.Fatalf("result = %+v after %d router requests", result, client.count(routerPort))
		}
	})

	t.Run("a 404 the target does not reproduce is not loaded, retried to the end of the budget", func(t *testing.T) {
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){
			routerPort: traefikNotFoundHandler, targetPort: reply(200),
		})
		result := run(client, 30*time.Millisecond)
		if result.answer != answerNotLoaded || client.count(routerPort) < 3 {
			t.Fatalf("result = %+v after %d router requests", result, client.count(routerPort))
		}
	})

	t.Run("a 404 with a target that does not answer is a target down, retried at most maxDownRetries times", func(t *testing.T) {
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){routerPort: traefikNotFoundHandler})
		result := run(client, time.Minute)
		if result.answer != answerTargetDown || client.count(routerPort) != 1+maxDownRetries {
			t.Fatalf("result = %+v after %d router requests", result, client.count(routerPort))
		}
	})

	for _, status := range []int{502, 503, 504} {
		t.Run("a "+strconv.Itoa(status)+" is a target down, retried at most maxDownRetries times", func(t *testing.T) {
			client := newPortClient(map[int]func(*http.Request) (*http.Response, error){routerPort: reply(status)})
			result := run(client, time.Minute)
			if result.answer != answerTargetDown || result.status != status || client.count(routerPort) != 1+maxDownRetries {
				t.Fatalf("result = %+v after %d router requests", result, client.count(routerPort))
			}
			if client.count(targetPort) != 0 {
				t.Fatalf("asked the target %d times for a %d", client.count(targetPort), status)
			}
		})
	}

	t.Run("a router that does not answer is retried at most maxDownRetries times", func(t *testing.T) {
		client := newPortClient(nil)
		result := run(client, time.Minute)
		if result.answer != answerNoProxy || result.err == nil || client.count(routerPort) != 1+maxDownRetries {
			t.Fatalf("result = %+v after %d router requests", result, client.count(routerPort))
		}
	})

	t.Run("a 200 answers at once", func(t *testing.T) {
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){routerPort: reply(200)})
		result := run(client, time.Second)
		if result.answer != answerOK || result.status != 200 || client.count(routerPort) != 1 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("sends the direct request with the same path and Host to the target's loopback port", func(t *testing.T) {
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){
			routerPort: reply(404), targetPort: reply(404),
		})
		run(client, time.Second)
		direct := client.last[targetPort]
		if direct == nil || direct.URL.Host != "127.0.0.1:2" || direct.URL.Path != "/v1" || direct.Host != "web.main.acme.localhost" {
			t.Fatalf("direct request = %+v", direct)
		}
	})

	t.Run("stops retrying when the context is cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var calls atomic.Int32
		client := newPortClient(map[int]func(*http.Request) (*http.Response, error){
			routerPort: func(*http.Request) (*http.Response, error) {
				if calls.Add(1) == 1 {
					cancel()
				}
				return traefikNotFound(), nil
			},
			targetPort: reply(200),
		})
		started := time.Now()
		result := probeRoute(ctx, systemClock{}, client, routerPort, target, time.Minute, time.Minute)
		if result.answer != answerNotLoaded || calls.Load() != 1 || time.Since(started) > 5*time.Second {
			t.Fatalf("result = %+v after %d calls", result, calls.Load())
		}
	})

	t.Run("tells a router stub from its target stub over real sockets", func(t *testing.T) {
		targetServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1" {
				_, _ = io.WriteString(w, "hello")
				return
			}
			http.NotFound(w, r)
		}))
		defer targetServer.Close()
		realTarget := targetServer.Listener.Addr().(*net.TCPAddr).Port
		routerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A router that loads only the api route.
			if r.Host != "api.main.acme.localhost" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, "404 page not found\n")
				return
			}
			forward, err := http.NewRequest(http.MethodGet, targetServer.URL+r.URL.Path, nil)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			forward.Host = r.Host
			response, err := http.DefaultClient.Do(forward)
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			defer func() { _ = response.Body.Close() }()
			w.WriteHeader(response.StatusCode)
		}))
		defer routerServer.Close()
		realRouter := routerServer.Listener.Addr().(*net.TCPAddr).Port

		routed := routeTarget{claim: "api.main.acme.localhost/v1", host: "api.main.acme.localhost", path: "/v1", targetPort: realTarget}
		if got := probeRoute(context.Background(), systemClock{}, routerServer.Client(), realRouter, routed, time.Second, time.Millisecond); got.answer != answerOK {
			t.Fatalf("a loaded route: result = %+v", got)
		}
		missing := routeTarget{claim: "api.main.acme.localhost/other", host: "api.main.acme.localhost", path: "/other", targetPort: realTarget}
		if got := probeRoute(context.Background(), systemClock{}, routerServer.Client(), realRouter, missing, 20*time.Millisecond, 5*time.Millisecond); got.answer != answerServiceNotFound {
			t.Fatalf("the service's own 404: result = %+v", got)
		}
		unrouted := routeTarget{claim: "nobody.localhost", host: "nobody.localhost", path: "/v1", targetPort: realTarget}
		if got := probeRoute(context.Background(), systemClock{}, routerServer.Client(), realRouter, unrouted, 20*time.Millisecond, 5*time.Millisecond); got.answer != answerNotLoaded {
			t.Fatalf("an unloaded route: result = %+v", got)
		}
	})
}

// traefikNotFoundHandler answers the router's own 404.
func traefikNotFoundHandler(*http.Request) (*http.Response, error) { return traefikNotFound(), nil }

func TestRouteTargets(t *testing.T) {
	t.Run("lists the index and every route file by claim, with host, path and target port, skipping rules treerig did not write", func(t *testing.T) {
		state := routerStateWithRoutes(t, map[string]string{
			"web": "Host(`web.main.acme.localhost`)",
			"api": "Host(`main.acme.localhost`) && PathPrefix(`/api`)",
			"odd": "HostRegexp(`.+`)",
		})
		got, err := routeTargets(state)
		if err != nil {
			t.Fatal(err)
		}
		want := []routeTarget{
			{claim: "main.acme.localhost/api", host: "main.acme.localhost", path: "/api", targetPort: 30501},
			{claim: "treerig.localhost", host: "treerig.localhost", path: "/", targetPort: 30500},
			{claim: "web.main.acme.localhost", host: "web.main.acme.localhost", path: "/", targetPort: 30501},
		}
		if len(got) != len(want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
	})
	t.Run("lists a host route's file too, with the port it targets", func(t *testing.T) {
		const repo, wt = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222221"
		state := layout.RouterStateFrom(registrytest.TempDir(t))
		if err := router.WriteIndexFragment(state, 30500); err != nil {
			t.Fatal(err)
		}
		if err := router.WriteFragment(state, doctorRepoA, doctorWorktreeA, "web", router.NewFragmentDocument("treerig-aaa-web", "Host(`web.main.acme.localhost`)", 30501)); err != nil {
			t.Fatal(err)
		}
		if err := router.WriteHostFragment(state, repo, wt, "dev", router.HostFragmentDocument(repo, wt, "dev", "Host(`app.main.acme.localhost`)", 5173)); err != nil {
			t.Fatal(err)
		}
		got, err := routeTargets(state)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, target := range got {
			if target.claim == "app.main.acme.localhost" && target.targetPort == 5173 && target.path == "/" && target.hostRoute {
				found = true
			}
		}
		if !found || len(got) != 3 {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("lists nothing for a directory that does not exist", func(t *testing.T) {
		got, err := routeTargets(layout.RouterLayout{DynamicDir: registrytest.TempDir(t) + "/missing"})
		if err != nil || len(got) != 0 {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
}

func TestSystemClock(t *testing.T) {
	t.Run("waits out a duration and says so", func(t *testing.T) {
		clock := systemClock{}
		started := clock.Now()
		if !clock.Wait(context.Background(), time.Millisecond) {
			t.Fatal("Wait reported false with a live context")
		}
		if clock.Now().Sub(started) < time.Millisecond {
			t.Fatal("Wait returned before the duration passed")
		}
	})
	t.Run("returns false at once for a context already ended", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		started := time.Now()
		if (systemClock{}).Wait(ctx, time.Hour) {
			t.Fatal("Wait reported true for an ended context")
		}
		if time.Since(started) > 5*time.Second {
			t.Fatal("Wait did not return when its context had ended")
		}
	})
	t.Run("returns false when the context ends during the wait", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(10*time.Millisecond, cancel)
		if (systemClock{}).Wait(ctx, time.Hour) {
			t.Fatal("Wait reported true after its context ended")
		}
	})
}

func TestDoctorRouteClockDefaultsToTheSystemClock(t *testing.T) {
	if _, ok := (doctorOptions{}).routeClock().(systemClock); !ok {
		t.Fatal("a nil RouteClock should fall back to systemClock")
	}
}
