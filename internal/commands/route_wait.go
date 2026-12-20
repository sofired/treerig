package commands

// The wait `up` and `route add` make before they print a route: the router
// loads a route file a moment after it is written (Traefik's file provider
// throttles for about 2 s), so a URL printed at once can answer 404. The wait
// asks the router itself, with the probe `doctor` uses, and spends its budget
// only while the router answers 404 and the target does not give that 404
// too. A route that is loaded but whose service does not answer yet is not an
// error: it is printed, with a note.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"
)

// routeWaitBudget is how long `up` and `route add` wait, in all, for the
// router to load their routes.
const routeWaitBudget = 10 * time.Second

// routeWaitInterval is the pause between attempts at one route.
const routeWaitInterval = 250 * time.Millisecond

// routeWaitRequestTimeout bounds one attempt: a target that never answers
// must not use the whole budget on a single request. An attempt is also cut
// to what is left of the budget, but never below routeWaitMinRequest.
const routeWaitRequestTimeout = 2 * time.Second

// routeWaitMinRequest is the least an attempt is given near the end of the
// budget.
const routeWaitMinRequest = 100 * time.Millisecond

// routeVerdict is what a wait learned about one route.
type routeVerdict int

const (
	// routeAnswering is a route the router has loaded and whose target
	// answered, a 404 of the target's own included.
	routeAnswering routeVerdict = iota
	// routeLoadedDown is a route the router has loaded (it answers 502, 503
	// or 504) whose target does not answer yet.
	routeLoadedDown
	// routeUnloaded is a route the router still answered 404 for when the
	// budget ended, and the target did not give that 404 itself.
	routeUnloaded
	// routeNoRouter is a router that did not answer at all: `doctor` is the
	// command that says why, so the wait does not.
	routeNoRouter
)

// routeWaitResult is the last answer one route gave.
type routeWaitResult struct {
	target  routeTarget
	verdict routeVerdict
}

// verdictOf is what a probe's answer means for the wait.
func verdictOf(answer routeAnswer, status int) routeVerdict {
	switch answer {
	case answerOK, answerServiceNotFound:
		return routeAnswering
	case answerNoProxy:
		return routeNoRouter
	case answerTargetDown:
		if status != http.StatusNotFound {
			return routeLoadedDown
		}
	}
	// A 404 from the router: whether the target is down or answers
	// differently, the route may not be loaded.
	return routeUnloaded
}

// routeClock is the clock the wait reads: the context's own, or the wall clock.
func (c *CommandContext) routeClock() routeClock {
	if c.RouteClock == nil {
		return systemClock{}
	}
	return c.RouteClock
}

// routeWaitBudget is how long the wait may take: the context's own, or ten
// seconds.
func (c *CommandContext) routeWaitBudget() time.Duration {
	if c.RouteWait <= 0 {
		return routeWaitBudget
	}
	return c.RouteWait
}

// awaitRoutes asks the router on loopback port, from 127.0.0.1 with each
// target's Host header and never by name, until every route is loaded, or the
// budget ends. Routes are probed in parallel under one deadline. It is for
// after the locks are released: it takes none. Without a RouteClient it asks
// nothing and returns nil. A cancelled ctx ends it with the cancellation's
// cause.
func (c *CommandContext) awaitRoutes(ctx context.Context, port int, targets []routeTarget) ([]routeWaitResult, error) {
	if c.RouteClient == nil || len(targets) == 0 {
		return nil, nil
	}
	clock := c.routeClock()
	deadline := clock.Now().Add(c.routeWaitBudget())
	results := make([]routeWaitResult, len(targets))
	var group errgroup.Group
	group.SetLimit(routeProbeParallelism)
	for i, target := range targets {
		group.Go(func() error {
			results[i] = routeWaitResult{target: target, verdict: c.awaitRoute(ctx, clock, deadline, port, target)}
			return nil
		})
	}
	// The goroutines never fail; Wait only joins them.
	_ = group.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return results, nil
}

// awaitRoute probes target until it is settled or deadline passes. It keeps
// asking only while the router answers 404 and the target does not give the
// same answer; any other answer settles it, because it cannot change within
// the wait: a loaded route whose target is down stays that until the service
// starts, which is not the router's doing.
func (c *CommandContext) awaitRoute(ctx context.Context, clock routeClock, deadline time.Time, port int, target routeTarget) routeVerdict {
	for {
		timeout := routeWaitRequestTimeout
		remaining := deadline.Sub(clock.Now())
		if remaining < timeout {
			timeout = max(remaining, routeWaitMinRequest)
		}
		attempt, cancel := context.WithTimeout(ctx, timeout)
		answer, status, _ := probeOnce(attempt, c.RouteClient, port, target)
		cancel()
		verdict := verdictOf(answer, status)
		remaining = deadline.Sub(clock.Now())
		if verdict != routeUnloaded || remaining <= 0 {
			return verdict
		}
		if !clock.Wait(ctx, min(routeWaitInterval, remaining)) {
			return verdict
		}
	}
}

// loadAdvice is what to do about a route the router has not loaded: on
// Docker Desktop for macOS the router can miss the file change, and only a
// restart of it picks the route up.
func (c *CommandContext) loadAdvice() string {
	if c.OS == "darwin" {
		return fmt.Sprintf("On Docker Desktop for macOS the router can miss a route file; restart it with '%s router down', then '%s router up'.", c.CommandName, c.CommandName)
	}
	return fmt.Sprintf("'%s doctor' says whether it loads.", c.CommandName)
}

// warnUnanswered says, on stderr, which routes of results are not answering
// after the wait: a loaded route whose service is not up yet, and a route the
// router has not loaded. A route that answers, and a router that does not,
// get no line. Host routes' services are processes treerig does not run, so a
// stopped one is the normal state and is not reported; only an unloaded host
// route is.
func (c *CommandContext) warnUnanswered(results []routeWaitResult) {
	for _, result := range results {
		target := result.target
		switch result.verdict {
		case routeLoadedDown:
			if !target.hostRoute {
				c.Logger.Warn(fmt.Sprintf("%s isn't answering yet: %s", target.service, target.url))
			}
		case routeUnloaded:
			c.Logger.Warn(fmt.Sprintf("The router hasn't loaded the route for %s yet: %s. %s", target.service, target.url, c.loadAdvice()))
		}
	}
}
