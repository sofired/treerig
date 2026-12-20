package commands

// The route probe `doctor` and the wait of `up`, `dev` and `route add` share
// (docs/design/routing.md, decision 13). There is no Traefik API, so the
// response itself is the evidence: the proxy's own 404 means the route is not
// loaded, and a 502, 503 or 504 means the route is loaded but its target is
// down or unreachable. Nothing here takes a lock or writes.

import (
	"context"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/router"
)

// routeProbeBudget is how long one route gets to start answering. Traefik's
// file provider picks a change up after a throttle of about 2 s, so a route
// written a moment ago needs at least that and some margin.
const routeProbeBudget = 8 * time.Second

// routeProbeInterval is the pause between attempts at one route.
const routeProbeInterval = 500 * time.Millisecond

// routeRequestTimeout bounds one request of a route probe: a target the
// firewall drops hangs the request rather than failing it.
const routeRequestTimeout = 3 * time.Second

// routeProbeParallelism bounds how many routes are probed at once.
const routeProbeParallelism = 8

// routeClock is the time the route probe reads and waits on, so a test
// advances it without waiting.
type routeClock interface {
	// Now is the current time.
	Now() time.Time
	// Wait blocks for d, or until ctx ends, and reports whether d passed: it
	// returns false only when ctx ended. An implementation stops any timer it
	// starts.
	Wait(ctx context.Context, d time.Duration) bool
}

// systemClock is the routeClock of the running process.
type systemClock struct{}

// Now is the wall clock's time.
func (systemClock) Now() time.Time { return time.Now() }

// Wait sleeps d on a timer that ctx cuts short.
func (systemClock) Wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// routeClient is the part of *http.Client the route probe uses. Tests supply
// their own.
type routeClient interface {
	Do(request *http.Request) (*http.Response, error)
}

// routeAnswer is how a route's probe ended.
type routeAnswer int

const (
	// answerOK is any response that is not the proxy's own failure: the
	// route is loaded and its target answered.
	answerOK routeAnswer = iota
	// answerServiceNotFound is a 404 the target itself gives for the same
	// request: the route is loaded and the service has nothing at that path.
	answerServiceNotFound
	// answerNotLoaded is a 404 from the router that the target does not give
	// for the same request: no route matches.
	answerNotLoaded
	// answerTargetDown is a 502, 503 or 504 from the router, or a target that
	// does not answer a direct request: the route is loaded and its target
	// did not answer.
	answerTargetDown
	// answerNoProxy is no HTTP answer at all from the router's port.
	answerNoProxy
)

// maxDownRetries is how many times a route whose target is down, or whose
// router does not answer, is asked again. A reboot leaves many stopped
// services, and waiting out each one would stall the report.
const maxDownRetries = 2

// routeTarget is one route to probe.
type routeTarget struct {
	// service names the route for a message; "" when the route is read from
	// a route file, where only the claim is known.
	service string
	// url is the route as the user is shown it, for a message; "" when the
	// route is read from a route file.
	url string
	// claim is the route as users know it, "<host>" or "<host><path>".
	claim string
	host  string
	path  string
	// targetPort is the loopback port the route file sends to; 0 when it
	// names none.
	targetPort int
	// hostRoute marks a host route (#6): its target is a process treerig does
	// not run, so a target that is down is the normal state, not a warning.
	hostRoute bool
}

// routeTargets are the routes the proxy is expected to serve: the index and
// every route file, services', host routes' and shared services' included, sorted by claim. A rule treerig did not write is not
// probed.
func routeTargets(state layout.RouterLayout) ([]routeTarget, error) {
	fragments, err := router.ListFragments(state)
	if err != nil {
		return nil, err
	}
	// Host routes (#6) are probed too: the request through the proxy is the
	// only check of its hop to the host process.
	hostFragments, err := router.ListHostFragments(state)
	if err != nil {
		return nil, err
	}
	fragments = append(fragments, hostFragments...)
	sharedFragments, err := router.ListSharedFragments(state)
	if err != nil {
		return nil, err
	}
	paths := []string{router.IndexFragmentPath(state)}
	hostPaths := map[string]bool{}
	for _, fragment := range fragments {
		paths = append(paths, fragment.Path)
		if fragment.HostRoute {
			hostPaths[fragment.Path] = true
		}
	}
	// A shared service's web UI is probed like any other route.
	for _, fragment := range sharedFragments {
		paths = append(paths, fragment.Path)
	}
	seen := map[string]bool{}
	var targets []routeTarget
	for _, path := range paths {
		// A file that cannot be read safely is skipped, as readFragmentRules does.
		doc, err := router.ReadFragment(state, path)
		if err != nil {
			continue
		}
		for _, entry := range doc.HTTP.Routers {
			match := routeClaimPattern.FindStringSubmatch(entry.Rule)
			if match == nil {
				continue
			}
			claim := match[1] + match[2]
			if seen[claim] {
				continue
			}
			seen[claim] = true
			requestPath := match[2]
			if requestPath == "" {
				requestPath = "/"
			}
			targets = append(targets, routeTarget{claim: claim, host: match[1], path: requestPath, targetPort: doc.TargetPort(), hostRoute: hostPaths[path]})
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].claim < targets[j].claim })
	return targets, nil
}

// routeProbeResult is the last answer a route gave.
type routeProbeResult struct {
	answer  routeAnswer
	status  int
	err     error
	elapsed time.Duration
}

// fetch sends target's request, its Host and path, to 127.0.0.1:port and
// returns the status.
func fetch(ctx context.Context, client routeClient, port int, target routeTarget) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", strconv.Itoa(port))+target.path, nil)
	if err != nil {
		return 0, err
	}
	request.Host = target.host
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 256))
	_ = response.Body.Close()
	return response.StatusCode, nil
}

// probeOnce sends one request for target through the router on port and says
// what the answer means. A 404 is the router's own unless the target gives
// the same status for the same request, so the same request is sent straight
// to the route file's target: the same 404 there is the service's own.
func probeOnce(ctx context.Context, client routeClient, port int, target routeTarget) (routeAnswer, int, error) {
	status, err := fetch(ctx, client, port, target)
	if err != nil {
		return answerNoProxy, 0, err
	}
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return answerTargetDown, status, nil
	case http.StatusNotFound:
		if target.targetPort == 0 {
			return answerNotLoaded, status, nil
		}
		direct, err := fetch(ctx, client, target.targetPort, target)
		switch {
		case err != nil:
			return answerTargetDown, status, nil
		case direct == status:
			return answerServiceNotFound, status, nil
		}
		return answerNotLoaded, status, nil
	}
	return answerOK, status, nil
}

// probeRoute asks the router for target until the answer can no longer
// change. A route the router answers 404 for while its target does not
// (the file provider's throttle has not picked it up yet) is retried until
// budget has passed. A router that does not answer, or a target that is
// down, is retried at most maxDownRetries times: those rarely clear within
// the report. A route that answers is done at once; the last answer stands
// otherwise.
func probeRoute(ctx context.Context, clock routeClock, client routeClient, port int, target routeTarget, budget, interval time.Duration) routeProbeResult {
	started := clock.Now()
	downRetries := 0
	for {
		answer, status, err := probeOnce(ctx, client, port, target)
		result := routeProbeResult{answer: answer, status: status, err: err, elapsed: clock.Now().Sub(started)}
		if answer == answerOK || answer == answerServiceNotFound || ctx.Err() != nil || result.elapsed+interval >= budget {
			return result
		}
		if answer == answerTargetDown || answer == answerNoProxy {
			downRetries++
			if downRetries > maxDownRetries {
				return result
			}
		}
		if !clock.Wait(ctx, interval) {
			return result
		}
	}
}
