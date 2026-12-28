package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sofired/treerig/internal/backend"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/hooks"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/progress"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/router"
	"github.com/sofired/treerig/internal/stateformat"
	"github.com/sofired/treerig/internal/worktree"
)

// Router is what `up` needs from the shared router. Up hands
// UpWithContext sharedRouter (router.go), the real one; tests hand it a
// double.
type Router interface {
	// Port is what a routed service's URL is printed with; 80 needs no suffix.
	Port() int
	// Ensure makes sure the shared router is up.
	Ensure(ctx context.Context) error
}

// Index is what `up` needs from the overview; overview.Service
// (#41) satisfies this, and Up hands UpWithContext bestEffortIndex, which
// also survives the service failing to build.
type Index interface {
	// RefreshBestEffort regenerates the shared index page, warning rather
	// than failing the caller if it cannot — a stale index is an
	// inconvenience, a failed `up` because of it would not be.
	RefreshBestEffort(ctx context.Context, reason string)
}

// UpOptions are `up`'s flags.
type UpOptions struct {
	// Services are the Compose services to start; empty means every service
	// the backend's definition declares.
	Services []string
	// ReallocatePorts names routed services to give a new loopback port
	// (--reallocate-port), refused while this worktree's own container
	// holds the current one.
	ReallocatePorts []string

	// follow, set only by Dev, turns this `up` into the first half of a
	// development session: the mutation runs holding the development-session
	// lock beside the operation lock, and once the operation lock is released
	// follow runs holding the development lock alone. It reports how the
	// session ended and so always returns an error (an interrupted session
	// included); UpWithContext returns it as its own.
	follow func(ctx context.Context, ref worktree.Ref, host string, runtime *backend.Compose) error
}

// UpResult is what `up` did.
type UpResult struct {
	Registration registry.EnsuredRegistration
	// Hooks are the stages that ran, in order.
	Hooks []config.HookStage
	URLs  []ServiceURL
}

// Up is `up`: the CommandContext, the real shared router, and the real
// overview, all built from env.
func Up(ctx context.Context, env *Env, options UpOptions) error {
	cctx, err := Context(env)
	if err != nil {
		return err
	}
	// Named routerSvc, not router (found in review, round 2 of #55): a
	// local `router` would shadow the internal/router package this file
	// also imports.
	routerSvc, err := realRouter(env, cctx)
	if err != nil {
		return err
	}
	_, err = UpWithContext(ctx, cctx, routerSvc, bestEffortIndex{cctx}, options)
	return err
}

// realRouter is the shared router `up` and `dev` start, built from env and
// from cctx's own resolution of the treerig root and port, not a second one
// (found in review of #79): the URL table `up` prints and the router it
// starts must never read settings.toml separately.
func realRouter(env *Env, cctx *CommandContext) (Router, error) {
	state := cctx.RouterState
	svc, err := routerServiceWith(env, cctx.Home, state, cctx.RouterPortResolution)
	if err != nil {
		return nil, err
	}
	return sharedRouter{env: env, svc: svc, state: state}, nil
}

// bestEffortIndex is the Index `up` refreshes afterwards: the same
// refreshOverviewBestEffort `down` and `remove` call, so a checkout
// index that cannot even be built (a symlinked router state directory)
// warns rather than failing an `up` that has already succeeded.
type bestEffortIndex struct{ cctx *CommandContext }

// RefreshBestEffort satisfies Index by delegating to refreshOverviewBestEffort
// against the wrapped CommandContext.
func (i bestEffortIndex) RefreshBestEffort(ctx context.Context, reason string) {
	refreshOverviewBestEffort(ctx, i.cctx, reason)
}

// routeSpecsFromConfig is every declared [service.<name>] as a backend.RouteSpec,
// in config order — shared by upRuntime (which needs it to build the
// worktree's own Compose runtime) and UpWithContext's own fragment-writing
// step (which needs it again, after routerSvc's Router is out of scope, to
// name and rule each route the same way). ports are the loopback ports
// allocated to the routed services (#119); a service without one publishes
// nothing.
func routeSpecsFromConfig(services []config.Service, ports map[string]int) []backend.RouteSpec {
	routes := make([]backend.RouteSpec, len(services))
	for i, service := range services {
		routes[i] = backend.RouteSpec{Service: service.Name, Subdomain: service.Subdomain, Path: service.Path, Port: service.Port, HostPort: ports[service.Name]}
	}
	return routes
}

// upRuntime is the Compose runtime up starts services through: the same
// construction as CommandContext.RuntimeFor, plus the routes runtime.Up needs
// and no other verb does (urlVariables is composeURLVariables' result).
// RuntimeFor has neither the explicit ports nor the routes, which only `up`
// knows, so up builds its runtime here.
func upRuntime(cctx *CommandContext, namespace string, ports map[string]int, urlVariables [][2]string, observe func(line string)) *backend.Compose {
	routes := routeSpecsFromConfig(cctx.Loaded.Config.Service, ports)
	return backend.NewCompose(backend.Options{
		ComposeFile:    cctx.ComposeFile(),
		ProjectRoot:    cctx.Loaded.Root,
		ConfigFile:     cctx.Loaded.File,
		ProjectName:    cctx.Loaded.Config.Project.Name,
		Domain:         cctx.Loaded.Config.Project.Domain,
		ControlHome:    cctx.ControlHome,
		LabelNamespace: namespace,
		Runner:         cctx.Runner,
		Logger:         cctx.Logger,
		Environ:        cctx.Environ,
		URLVariables:   urlVariables,
		Routes:         routes,
		SharedUse:      sharedUseMap(cctx.Loaded.Config),
		Verbose:        cctx.Verbose,
		Observe:        observe,
	})
}

// upStages is which lifecycle stages `up` asks the sequencer for: every
// stage hooks.UpStages names, except seed on a worktree that has already
// come up once — derived from that single source rather than a hard-coded
// copy of its own. Verify is never among them: it is not part of UpStages
// at all — `doctor` runs it, on its own.
func upStages(firstTime bool) []config.HookStage {
	var stages []config.HookStage
	for _, stage := range hooks.UpStages() {
		if stage == config.Seed && !firstTime {
			continue
		}
		stages = append(stages, stage)
	}
	return stages
}

// hostForIdentity is the best host UpWithContext can name identity by
// before Registry.Ensure has run — the nested-invocation check (#108) fires
// ahead of Ensure, since Ensure itself takes the worktree lock. When
// identity is already registered (the ordinary case: a hook only exists
// once its own `up` has registered the worktree at least once), its stored
// slug and domain are read without taking any lock, exactly as Ensure reads
// them to name the lock it is about to wait on. Otherwise there is no
// record yet to read, and the host is our best guess: the slug
// AllocateSlug would start from, under the config's own domain, which may
// differ from what Ensure ends up allocating if that base slug collides
// with another worktree's. A record that cannot be read falls back the same
// way, deliberately: the host only names the worktree in a refusal that is
// already certain, so a registry error is no reason to replace it, and
// Registry.Ensure reports that error on any up that is not refused.
func hostForIdentity(cctx *CommandContext, identity registry.WorktreeIdentity) string {
	if record, err := cctx.Registry.Store(identity.RepositoryID).Find(identity.WorktreeID); err == nil && record != nil {
		return layout.WorktreeHost(record.Slug, record.Domain)
	}
	return layout.WorktreeHost(registry.BranchSlug(identity.Branch, identity.Root), cctx.Loaded.Config.Project.Domain)
}

// upPreflight is every refusal `up` makes before Registry.Ensure registers or
// reconciles the worktree, so before anything is created or locked: the
// config's start check, the --reallocate-port names, the nested-invocation
// check, a label namespace that cannot change, and host routes that would
// clash. It takes no lock. UpWithContext calls it first, and step 3 of #212's
// rename calls it too, before the rename's hold, so a refused restart changes
// nothing.
func upPreflight(ctx context.Context, cctx *CommandContext, options UpOptions) error {
	// Refuses before anything else here — including refuseRelabelling
	// below, which can itself make a Docker call — a control character in
	// [service.<name>.index] label or purpose (#19). The base loader that built
	// cctx.Loaded stays lenient; only a command about to start something checks.
	if err := config.CheckStart(cctx.Loaded); err != nil {
		return err
	}
	if err := validateReallocation(cctx.Loaded.Config.Service, options.ReallocatePorts); err != nil {
		return err
	}
	// Registry.Ensure takes the worktree's operation lock before mutate
	// does, so the nested-invocation check runs here too, on the identity
	// as it stands now: a checkout with none yet has no lock to wait on.
	// mutate still checks on its own, against the registered ref.
	identity, err := cctx.Registry.Identities.Inspect(ctx, cctx.Registry.Identities.Root, registry.InspectOptions{})
	if err != nil {
		return err
	}
	// The host is looked up only when refusing: every other up would pay
	// for a registry read it never uses.
	if identity != nil && cctx.insideWorktree(identity.WorktreeID) {
		return ownWorktreeLockRefusal(cctx.CommandName, hostForIdentity(cctx, *identity))
	}
	if err := refuseRelabelling(ctx, cctx, identity); err != nil {
		return err
	}
	if err := refuseHostRouteClashesOf(cctx, identity); err != nil {
		return err
	}
	return nil
}

// UpWithContext is `up`, operating directly on a CommandContext. Register
// (or reconcile), make sure the shared router is up, start, then run hooks:
// prepare on every up, seed only the first time this worktree comes up.
// The worktree lock is held for the mutation phase; registering and
// waiting for the router happen unlocked, so a slow router start cannot
// hold the worktree lock the whole time.
func UpWithContext(ctx context.Context, cctx *CommandContext, routerSvc Router, index Index, options UpOptions) (*UpResult, error) {
	if err := upPreflight(ctx, cctx, options); err != nil {
		return nil, err
	}
	registration, err := cctx.Registry.Ensure(ctx, "")
	if err != nil {
		return nil, err
	}
	if err := routerSvc.Ensure(ctx); err != nil {
		return nil, err
	}
	ref := toRef(registration.RegisteredWorktree)
	host := layout.WorktreeHost(ref.Slug, registration.Domain)
	ownNamespace := cctx.Loaded.Config.LabelNamespace()

	// Shared services (docs/design/routing.md, decision 18): started or
	// reused under the shared lock alone, before the worktree's operation
	// lock is taken, so that lock is never held waiting on a slow start. If
	// one cannot start, nothing of the worktree is touched.
	sharedUsed, err := startSharedForUp(ctx, cctx, &registration.RegisteredWorktree, routerSvc.Port(), ownNamespace)
	if err != nil {
		return nil, err
	}

	// What the mutation reports, announced after the locks are released.
	var outcome *upOutcome
	mutation := func(ctx context.Context) error {
		var err error
		outcome, err = upLocked(ctx, cctx, &registration.WorktreeRegistration, ref, sharedUsed, routerSvc.Port(), options)
		return err
	}
	if options.follow == nil {
		if err := cctx.mutate(ctx, ref, host, false, mutation); err != nil {
			return nil, err
		}
		if err := announceUp(ctx, cctx, index, host, routerSvc.Port(), outcome); err != nil {
			return nil, err
		}
		return &UpResult{Registration: *registration, Hooks: outcome.Hooks, URLs: outcome.URLs}, nil
	}
	// `dev`: the same mutation, but under the development-session lock too,
	// which outlives it. The operation lock goes back as soon as the
	// mutation is done, and announcing the worktree, refreshing the index
	// and following its logs happen with only the development lock held.
	// The announcement comes first: the refresh may wait on the router lock
	// for up to a minute, and the user should not wait to see the URLs.
	err = cctx.mutateSession(ctx, ref, host, mutation, func(ctx context.Context) error {
		if err := announceUp(ctx, cctx, index, host, routerSvc.Port(), outcome); err != nil {
			return err
		}
		return options.follow(ctx, ref, host, cctx.RuntimeFor(ownNamespace, &registration.RegisteredWorktree, routerSvc.Port()))
	})
	return nil, err
}

// announceUp is what `up` says once the worktree's operation and registry
// locks are released: it waits, about ten seconds when a route never loads, for the router on
// routerPort to load the routes just written, so a URL is not printed before
// it answers; then the host and its URLs, then a note for each route that is
// not answering, then the best-effort overview refresh, which may wait on the
// router's lock for up to a minute, so the user does not wait for it to see
// the URLs. `dev` still holds its development-session lock, which lasts the
// whole session, so it holds it during the wait; `up` takes none. A route that
// is loaded but whose service does not answer is still printed: stdout stays
// the same table for a script. A signal during the wait ends it with the
// cancellation, before anything is printed; the services are started by then,
// so the overview is still refreshed, for at most interruptedRefreshBound.
// `up` and `dev` both call it.
func announceUp(ctx context.Context, cctx *CommandContext, index Index, host string, routerPort int, outcome *upOutcome) error {
	results, err := cctx.awaitRoutes(ctx, routerPort, outcome.Routes)
	if err != nil {
		// The services are started and the card written: the overview shows
		// them even though the command is interrupted.
		refreshAfterInterrupt(ctx, func(ctx context.Context) { index.RefreshBestEffort(ctx, "up") })
		return err
	}
	cctx.Logger.Info(host + " is up.")
	printURLs(cctx, outcome.URLs)
	cctx.warnUnanswered(results)
	index.RefreshBestEffort(ctx, "up")
	return nil
}

// serviceRouteTargets are the routes of the services named in started, as the
// route probe asks for them. A service with no loopback port is left out: with
// no target to ask directly, a 404 cannot be told from the router's own.
func serviceRouteTargets(routes []worktree.ServiceRoute, started []string, host string) []routeTarget {
	var targets []routeTarget
	for _, route := range routes {
		if route.Port == 0 || !slices.Contains(started, route.Service) {
			continue
		}
		targets = append(targets, routeTargetOf(route, host, false))
	}
	return targets
}

// routeTargetOf is route, a route of the worktree whose host is host, as the
// route probe asks for it.
func routeTargetOf(route worktree.ServiceRoute, host string, hostRoute bool) routeTarget {
	if route.Subdomain != "" {
		host = route.Subdomain + "." + host
	}
	claim, path := host, "/"
	if route.Path != nil {
		claim, path = host+*route.Path, *route.Path
	}
	return routeTarget{claim: claim, host: host, path: path, targetPort: route.Port, hostRoute: hostRoute, service: route.Service, url: route.URL}
}

// upOutcome is what a successful upLocked leaves for its caller to announce
// once the locks are released.
type upOutcome struct {
	// URLs are the worktree's routed URLs, services and host routes, as the
	// record stood under the hold.
	URLs []ServiceURL
	// Hooks are the lifecycle stages that ran, in order.
	Hooks []config.HookStage
	// Routes are the routes of the services this `up` started, which the
	// caller waits on before printing the URLs.
	Routes []routeTarget
}

// writeIndexCard builds the worktree's index card from what `up` holds and
// writes it under the control home. It records the services that have a route
// URL (allRoutes.ServiceURLs()), each with its index label and purpose: Label
// and Purpose are "" for a service that has no [service.<name>.index] block,
// which keeps it off the page as a link. declared is every service the Compose
// model declares, routed or not, which the state words count. The card lists
// services only: a host process is no container for the index to count (the
// index shows host routes from the record).
func writeIndexCard(cctx *CommandContext, registration *registry.WorktreeRegistration, ref worktree.Ref, host, labelNamespace string, allRoutes worktreeRoutes, declared []string) error {
	cardURLs := allRoutes.ServiceURLs()
	services := make([]card.IndexService, len(cardURLs))
	for i, entry := range cardURLs {
		var label, purpose string
		if entry.Label != nil {
			label = *entry.Label
		}
		if entry.Purpose != nil {
			purpose = *entry.Purpose
		}
		services[i] = card.IndexService{Name: entry.Service, URL: entry.URL, Label: label, Purpose: purpose}
	}
	version := 0
	if len(declared) > card.MaxServices {
		// A list a card cannot hold is no reason to refuse `up`: the card is
		// written as the previous version, which records the routed services
		// only, and the state words count those until a project that fits.
		cctx.Logger.Warn(fmt.Sprintf("%s declares %d services, more than the %d its index card records, so '%s status' and '%s list' may disagree about one that is not routed.",
			host, len(declared), card.MaxServices, cctx.CommandName, cctx.CommandName))
		version, declared = stateformat.IndexCardPrevious, nil
	}
	written := card.IndexCard{
		Project: cctx.Loaded.Config.Project.Name, Domain: registration.Domain,
		Slug: ref.Slug, Host: host, Root: registration.Root, Branch: registration.Branch,
		LabelNamespace: labelNamespace, Services: services, Declared: declared, UpdatedAt: card.Timestamp(time.Now()),
		Version: version,
	}
	err := card.WriteIndexCard(cctx.ControlHome, ref.RepositoryID, ref.WorktreeID, written)
	if errors.Is(err, card.ErrTooLarge) && written.Declared != nil {
		// The declared names may be what makes the card too large, which
		// shorter labels or URLs would not fix: as for a list too long, the
		// card is written as the previous version, with the routed services
		// only. If that is still too large, its refusal stands.
		cctx.Logger.Warn(fmt.Sprintf("%s declares services whose names make its index card too large to record them all, so '%s status' and '%s list' may disagree about one that is not routed.",
			host, cctx.CommandName, cctx.CommandName))
		written.Version, written.Declared = stateformat.IndexCardPrevious, nil
		err = card.WriteIndexCard(cctx.ControlHome, ref.RepositoryID, ref.WorktreeID, written)
	}
	return err
}

// upLocked is `up`'s mutation, for a caller that already holds the worktree's
// operation lock (mutate, or a hold that spans more than `up`, such as a
// rename's). registration and ref are the ones to bring up, as they read now:
// the host, the service routes and the URLs are derived from them here, never
// from a value read earlier, so a registration renamed since the caller's last
// read comes up under its new slug. sharedUsed are the shared services
// startSharedForUp started, and routerPort is the shared router's port.
//
// It never takes the worktree's operation or development lock, and so never
// calls mutate, UpWithContext, DownWithContext or Registry.Ensure: a second
// take of a lock by the process that holds it waits on itself. (connectWorktree
// nests the shared lock beside them, which is fine.) It prints no result; the
// caller announces what it returns after the locks are released.
func upLocked(ctx context.Context, cctx *CommandContext, registration *registry.WorktreeRegistration, ref worktree.Ref, sharedUsed []string, routerPort int, options UpOptions) (*upOutcome, error) {
	host := layout.WorktreeHost(ref.Slug, registration.Domain)
	store := cctx.Registry.Store(ref.RepositoryID)
	ownNamespace := cctx.Loaded.Config.LabelNamespace()

	// The router may have taken minutes to start, and the lock was free
	// meanwhile: a removal can have finished. Nothing is created unless
	// the registration and the identity are still the ones Ensure saw.
	found, err := store.Find(ref.WorktreeID)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, clierr.Newf(
			"%s was removed while '%s up' was waiting for the shared router; run it again to re-register.",
			host, cctx.CommandName,
		)
	}
	if found.LabelNamespace != nil && *found.LabelNamespace != ownNamespace {
		return nil, clierr.Newf(
			"%s was re-labelled under %s while '%s up' was waiting for the shared router; run it again.",
			host, *found.LabelNamespace, cctx.CommandName,
		)
	}
	identity, err := cctx.Registry.Identities.Inspect(ctx, cctx.Registry.Identities.Root, registry.InspectOptions{})
	if err != nil {
		return nil, err
	}
	if identity == nil || identity.WorktreeID != ref.WorktreeID {
		return nil, clierr.Newf(
			"This checkout's %s markers changed or were removed while '%s up' was waiting for the shared router; run it again.",
			brand.Name, cctx.CommandName,
		)
	}

	// Again, against the record as it stands under the lock: a `route add`
	// may have finished since the check before the router started.
	if err := refuseHostRouteClashes(cctx.CommandName, cctx.Loaded.Config, found.HostRoutes); err != nil {
		return nil, err
	}

	// A removal that was started and never finished (the worktree reads as
	// removing) is called off by bringing the worktree up again: the
	// marker would otherwise outrank everything the containers say. A
	// marker of a newer format is refused, not cleared.
	if removing, err := store.Removing(ref.WorktreeID); err != nil {
		return nil, err
	} else if removing {
		if err := store.ClearRemoving(ctx, ref.WorktreeID, cctx.writer()); err != nil {
			return nil, err
		}
	}

	initialization, err := store.Initialization(ref.WorktreeID, ref.Slug)
	if err != nil {
		return nil, err
	}
	firstTime := initialization == registry.Pending

	worktreeLayout := layout.WorktreeLayout(cctx.ControlHome, ref.RepositoryID, ref.WorktreeID)
	if err := files.SecureWorktreeDirectories(worktreeLayout, cctx.UserHome); err != nil {
		return nil, err
	}

	// Ports exist before anything starts: allocated under the registry
	// lock (inside this operation lock), refused if something else holds
	// one, and published by the override the runtime writes (#119).
	// The worktree's routed URLs for Compose (#177), from the record as it
	// stands under the lock and the router port the hooks get: one value
	// for every Compose call below. startSharedForUp, earlier, builds the
	// same from the registration Ensure returned and the same router port.
	urlVariables := composeURLVariables(cctx.Loaded.Config, found, routerPort)
	inspector := upRuntime(cctx, ownNamespace, nil, urlVariables, nil)
	// Refused before allocating, so no port is ever recorded for a
	// service that cannot publish one.
	if err := inspector.CheckPublishable(ctx, ref); err != nil {
		return nil, err
	}
	ports, err := allocatePorts(ctx, cctx, inspector, ref, host, options)
	if err != nil {
		return nil, err
	}
	routed := startingRouted(routedServiceNames(cctx.Loaded.Config.Service), options.Services)
	if err := checkPortsFree(ctx, cctx, inspector, ref, routed, ports); err != nil {
		return nil, err
	}
	// Host routes (#6) are listed beside the services' routes, from the
	// record as it stands under the lock; `up` itself never writes or
	// removes one.
	allRoutes := routesOf(cctx.Loaded.Config, ref.Slug, registration.Domain, routerPort, ports, found.HostRoutes)
	hookRoutes := allRoutes.All()
	urls := allRoutes.URLs()

	// The names `status` lists, from the same model read, so the card and
	// `status` agree on which services exist. A model that cannot be read
	// fails `up` before any of the worktree's services start, as `status`
	// fails on it; the router and the shared services, started before the
	// worktree's lock was taken, stay.
	declared, err := inspector.ServiceNames(ctx, ref)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		hint, _ := composeReadFailure(err)
		return nil, clierr.New(hint)
	}
	if err := writeIndexCard(cctx, registration, ref, host, ownNamespace, allRoutes, declared); err != nil {
		return nil, err
	}

	what := "all services"
	if len(options.Services) > 0 {
		what = strings.Join(options.Services, ", ")
	}
	// What Compose last said, for the heartbeat to carry: without -v a hung
	// or killed start still leaves its last words.
	var latest progress.Latest
	runtime := upRuntime(cctx, ownNamespace, ports, urlVariables, latest.Set)
	start := func() error {
		return cctx.phase(progress.PhaseSpec{Verb: "Starting", What: what + " for " + host, Note: latest.Get}, func() error {
			return runtime.Up(ctx, ref, options.Services)
		})
	}
	err = start()
	if err != nil && len(sharedUsed) > 0 && backend.IsActiveEndpoints(err) {
		// Compose wanted to recreate the worktree's network, which a shared
		// container is attached to, and had already stopped the containers
		// when it failed: a second `compose up` cannot succeed. Detach the
		// shared containers, which needs only the operation lock this
		// closure holds, so the `down` and `up` the message asks for work.
		if derr := disconnectShared(ctx, cctx, ref, ownNamespace, ownNamespace); derr != nil {
			cctx.Logger.Warn(fmt.Sprintf("Could not disconnect the shared services from this worktree's network: %v", derr))
		} else {
			cctx.Logger.Info("Disconnected the shared services from this worktree's network.")
		}
		return nil, clierr.Wrap(fmt.Sprintf("Compose cannot recreate this worktree's network while a shared service is attached to it. Run '%s down' and then '%s up' again; the shared services keep running.", cctx.CommandName, cctx.CommandName), err)
	}
	if err != nil {
		return nil, explainStartFailure(ctx, cctx, inspector, ref, routed, ports, err)
	}
	if err := releaseDroppedPorts(ctx, cctx, ref, options); err != nil {
		return nil, err
	}

	// Connect the shared services to this worktree's networks: after its
	// own `compose up` and before its hooks, which may send mail. This
	// is inside the operation lock, with the shared lock nested.
	if len(sharedUsed) > 0 {
		if err := connectWorktree(ctx, cctx, ref, ownNamespace, sharedUsed, true); err != nil {
			return nil, err
		}
	}

	// Routing: route files are rewritten in full on every `up`, but
	// unconditionally — not only when this worktree currently declares a
	// [service.<name>] route: a worktree whose last route was dropped
	// since the last `up` must lose its stale file. Each file targets the
	// service's loopback port (treerig-loopback:<port>), which was
	// committed to the registration above, before any file names it
	// (docs/design/routing.md, decision 9). New files are written before
	// old ones are removed, and only the ones no longer current are
	// removed, so a re-up with the same or overlapping routes is never
	// briefly unrouted.
	routes := routeSpecsFromConfig(cctx.Loaded.Config.Service, ports)
	keep := make(map[string]bool, len(routes))
	for _, route := range routes {
		name := backend.RouteName(ref, route)
		rule := backend.RouteRule(route, host)
		doc := router.NewFragmentDocument(name, rule, ports[route.Service])
		if err := router.WriteFragment(cctx.RouterState, ref.RepositoryID, ref.WorktreeID, route.Service, doc); err != nil {
			return nil, clierr.Newf("Could not write %s's route file: %s", route.Service, err)
		}
		keep[route.Service] = true
	}
	if err := router.RemoveWorktreeFragmentsExcept(cctx.RouterState, ref.RepositoryID, ref.WorktreeID, keep); err != nil {
		return nil, clierr.Newf("Could not remove this worktree's earlier route files: %s", err)
	}

	ran, err := hooks.RunLifecycle(ctx, hooks.HookContext{
		Source: worktree.EnvironmentSource{
			ProjectName: cctx.Loaded.Config.Project.Name,
			// The registered domain, not the config's: hooks address the
			// hostname that is actually routed.
			Domain:      registration.Domain,
			ControlHome: cctx.ControlHome,
			ConfigFile:  cctx.Loaded.File,
			ProjectRoot: cctx.Loaded.Root,
		},
		Ref: ref, Hooks: cctx.Loaded.Config.Hooks, Logger: cctx.Logger, Progress: cctx.Progress, Runner: cctx.Runner, Environ: cctx.Environ,
		ComposeFile: cctx.ComposeFile(),
		Routes:      hookRoutes, Shared: sharedAddrs(cctx, ref.RepositoryID),
		SharedURLs: sharedURLs(cctx, ref.RepositoryID, routerPort),
	}, hooks.LifecycleOptions{Stages: upStages(firstTime)})
	if err != nil {
		return nil, err
	}
	if err := store.CompleteInitialization(ctx, ref.WorktreeID, ref.Slug, cctx.writer()); err != nil {
		return nil, err
	}
	return &upOutcome{URLs: urls, Hooks: ran, Routes: serviceRouteTargets(allRoutes.Services, routed, host)}, nil
}

// refuseHostRouteClashesOf is refuseHostRouteClashes for an `up` that has not
// registered yet, so that a clash is refused before anything is registered or
// started. It reads the record without a lock, so UpWithContext checks again
// under the operation lock, against the record as it stands there. identity is
// this checkout's, as UpWithContext read it; nil for one with no identity yet,
// which has no host routes.
func refuseHostRouteClashesOf(cctx *CommandContext, identity *registry.WorktreeIdentity) error {
	if identity == nil {
		return nil
	}
	current, err := cctx.Registry.Store(identity.RepositoryID).Find(identity.WorktreeID)
	if err != nil || current == nil {
		return err
	}
	return refuseHostRouteClashes(cctx.CommandName, cctx.Loaded.Config, current.HostRoutes)
}

// refuseRelabelling refuses to change a worktree's label namespace once it
// owns anything under the old one. Compose relabels containers on the next
// `up` but never volumes or networks, so once
// resources exist under one namespace the record must keep naming it —
// otherwise `remove` could no longer find them. A changed label-namespace is
// therefore honoured only for a worktree that owns nothing under the old
// one; anything else must be removed first.
//
// Checked before Ensure rewrites the record, and so before the worktree
// lock. Two `up`s racing from one checkout with a config edit between them
// could still slip resources in under the old namespace; the under-lock
// re-check in UpWithContext catches the record changing, not that narrower
// case. identity is this checkout's, as UpWithContext read it; nil for one
// with no identity yet.
func refuseRelabelling(ctx context.Context, cctx *CommandContext, identity *registry.WorktreeIdentity) error {
	if identity == nil {
		return nil
	}
	current, err := cctx.Registry.Store(identity.RepositoryID).Find(identity.WorktreeID)
	if err != nil {
		return err
	}
	if current == nil {
		return nil
	}
	own := cctx.Loaded.Config.LabelNamespace()
	recorded := card.RecordedLabelNamespace(cctx.ControlHome, card.Registration{
		RepositoryID: current.RepositoryID, WorktreeID: current.WorktreeID, LabelNamespace: current.LabelNamespace,
	})
	if recorded == nil || *recorded == own {
		return nil
	}
	leftovers, err := cctx.LabelRuntime(*recorded).Inventory(ctx, toRef(*current))
	if err != nil {
		return err
	}
	if len(leftovers) == 0 {
		return nil
	}
	return clierr.Newf(
		"This worktree's resources are labelled under %s, but %s now says %s. "+
			"Run '%s remove' first — it uses the recorded labels — then '%s up' again.",
		*recorded, brand.ConfigFile, own, cctx.CommandName, cctx.CommandName,
	)
}
