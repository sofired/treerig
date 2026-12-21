// Package commandstest is a hermetic world for command tests, minus the
// runtime, router and overview, with a fake Git runner and a real
// filesystem control home.
//
// World.Context builds a commands.CommandContext directly from a hand-built
// config.Config rather than loading a treerig.toml, so a test states its
// config in Go. There is no Dispose: New uses a t.TempDir, which the testing
// package removes on its own.
package commandstest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/logger"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/run/fakerun"
	"github.com/sofired/treerig/internal/worktree"
	"github.com/sofired/treerig/internal/worktreestate"
)

// services every test config declares.
type serviceSpec struct {
	name      string
	subdomain string
}

var testServices = []serviceSpec{{name: "api"}, {name: "mail", subdomain: "mail"}}

// World is a hermetic world for command tests.
type World struct {
	t           *testing.T
	Base        string
	ControlHome string
	// UserHome stands in for the caller's own resolved home directory
	// (commands.checkedHome's userHome, #80): a fixed, harmless path
	// nothing here ever creates or resolves against, since ControlHome is
	// always a fresh temp directory nowhere near it.
	UserHome string
	// RouterState is a fake shared router's own state directory: the
	// overview writes its page and takes its lock under here, never
	// under ControlHome — the router's state is machine-wide, per treerig
	// root, not per control home (see internal/layout's RouterStateDir
	// comment).
	RouterState layout.RouterLayout
	// Root is the primary worktree's root — the first one New creates.
	Root   string
	common string
	Git    *registrytest.GitRunner
	Runner *fakerun.Runner
	// Docker answers every docker call the world's commands make.
	Docker *Docker
	// Probe answers every loopback-port probe the world's commands make: every
	// port is free until a test marks it with Probe.Occupy.
	Probe *Probe
}

// Probe is a ports.Probe that reports every port free except the ones a test
// marks with Occupy (and clears with Vacate), and is safe for a test to change
// while commands run.
type Probe struct {
	mu   sync.Mutex
	busy map[int]string
}

// Occupy marks ports as in use by something outside treerig, with the reason
// registrytest.FreeProbeWhy.
func (p *Probe) Occupy(ports ...int) {
	p.OccupyBecause(registrytest.FreeProbeWhy, ports...)
}

// OccupyBecause is Occupy with the reason the probe gives for ports.
func (p *Probe) OccupyBecause(why string, ports ...int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy == nil {
		p.busy = map[int]string{}
	}
	for _, port := range ports {
		p.busy[port] = why
	}
}

// Vacate marks ports as free again.
func (p *Probe) Vacate(ports ...int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, port := range ports {
		delete(p.busy, port)
	}
}

// Free is registry.PortProbe's Free.
func (p *Probe) Free(_ context.Context, port int) (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if why, busy := p.busy[port]; busy {
		return false, why
	}
	return true, ""
}

// TestContext is a commands.CommandContext plus the recording logger behind it.
type TestContext struct {
	*commands.CommandContext
	Logger *logger.Recording
}

// New is a world with one worktree (Root) already registered with Git, on branch.
func New(t *testing.T, branch, domain string) *World {
	t.Helper()
	base := registrytest.TempDir(t)
	routerDir := filepath.Join(base, "router")
	w := &World{
		Base:        base,
		ControlHome: filepath.Join(base, "control"),
		UserHome:    filepath.Join(base, "user-home"),
		RouterState: layout.RouterLayout{
			StateDir:    routerDir,
			ComposeFile: filepath.Join(routerDir, "compose.yaml"),
			DynamicDir:  filepath.Join(routerDir, "dynamic"),
			IndexDir:    filepath.Join(routerDir, "index"),
			IndexFile:   filepath.Join(routerDir, "index", "index.html"),
			LockPath:    filepath.Join(routerDir, "lock"),
			StateFile:   filepath.Join(routerDir, "state.json"),
		},
		common: filepath.Join(base, "common"),
		t:      t,
		Probe:  &Probe{},
	}
	w.Runner, w.Git = registrytest.NewFakeRunner()
	w.Docker = NewDocker("api", "mail")
	git := w.Git.Handler()
	w.Runner.Handler = func(ctx context.Context, spec run.Spec) (run.Result, error) {
		if spec.Command == "docker" {
			return w.Docker.Handle(ctx, spec)
		}
		return git(ctx, spec)
	}
	w.Root = w.addWorktree("worktree", branch, w.common)
	_ = domain // kept in New's signature for callers that already pass one; New itself needs no domain.
	return w
}

// Worktree adds another Git worktree, sharing this repository's common Git
// directory by default (mirroring `git worktree add` from the primary
// checkout), or common when given.
func (w *World) Worktree(name, branch string, common ...string) string {
	shared := w.common
	if len(common) > 0 && common[0] != "" {
		shared = common[0]
	}
	return w.addWorktree(name, branch, shared)
}

// addWorktree creates a worktree directory and its Git dir under common,
// registers it with the fake Git runner, and returns its root.
func (w *World) addWorktree(name, branch, common string) string {
	w.t.Helper()
	root := filepath.Join(w.Base, name)
	if err := os.MkdirAll(root, 0o700); err != nil {
		w.t.Fatalf("mkdir worktree %s: %v", name, err)
	}
	if err := os.MkdirAll(filepath.Join(common, "worktrees", name), 0o700); err != nil {
		w.t.Fatalf("mkdir git dir for %s: %v", name, err)
	}
	w.Git.Add(root, branch, common)
	return root
}

// Context is a context whose config lives in root, with domain (and
// optionally a label-namespace) in its config. root defaults to w.Root.
func (w *World) Context(root, domain string, labelNamespace *string) *TestContext {
	if root == "" {
		root = w.Root
	}
	log := &logger.Recording{}
	services := make([]config.Service, len(testServices))
	for i, s := range testServices {
		services[i] = config.Service{Name: s.name, Subdomain: s.subdomain}
	}
	cfg := config.Config{
		Project: config.Project{
			Name:           projectName(domain),
			Domain:         domain,
			LabelNamespace: labelNamespace,
		},
		Compose: config.Compose{File: "compose.yaml"},
		Service: services,
	}
	loaded := &config.Loaded{Config: cfg, File: filepath.Join(root, brand.ConfigFile), Root: root}
	reg := registry.New(registry.Options{
		ControlHome:    w.ControlHome,
		Root:           root,
		Domain:         domain,
		LabelNamespace: cfg.LabelNamespace(),
		Runner:         w.Runner,
		Logger:         log,
		CommandName:    "treerig",
		UserHome:       w.UserHome,
	})
	tc := &TestContext{
		CommandContext: &commands.CommandContext{
			CommandName: "treerig",
			Mounts:      NoAutomounts,
			Invocation:  "treerig",
			Logger:      log,
			Runner:      w.Runner,
			Loaded:      loaded,
			ControlHome: w.ControlHome,
			UserHome:    w.UserHome,
			RouterPort:  80,
			RouterState: w.RouterState,
			Registry:    reg,
			// A range of its own, and a probe that binds nothing: a test
			// that means to occupy a port calls w.Probe.Occupy.
			PortRange: registrytest.PortRange,
			PortProbe: w.Probe,
		},
		Logger: log,
	}
	// Never the default range or the operating system's probe: a test that
	// runs `up` must not take a port a developer's own worktree holds.
	if tc.PortRange == (layout.PortRange{}) || tc.PortProbe == nil {
		w.t.Fatal("commandstest: a test context must carry its own port range and probe")
	}
	return tc
}

// Outside is a directory that is in no Git work tree: the fake Git knows
// nothing about it, as the real one knows nothing about a directory outside
// every repository.
func (w *World) Outside() string {
	w.t.Helper()
	dir := filepath.Join(w.Base, "outside")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.t.Fatalf("mkdir outside: %v", err)
	}
	return dir
}

// ContextWithoutConfig is a context with no treerig.toml, as
// commands.ContextWithoutConfig builds one where there is none or it does not
// parse: Loaded is nil, and the registry answers for cwd with no domain. cwd
// defaults to Outside().
func (w *World) ContextWithoutConfig(cwd string) *TestContext {
	if cwd == "" {
		cwd = w.Outside()
	}
	log := &logger.Recording{}
	reg := registry.New(registry.Options{
		ControlHome: w.ControlHome,
		Root:        cwd,
		Runner:      w.Runner,
		Logger:      log,
		CommandName: "treerig",
		UserHome:    w.UserHome,
	})
	return &TestContext{
		CommandContext: &commands.CommandContext{
			CommandName: "treerig",
			Mounts:      NoAutomounts,
			Invocation:  "treerig",
			Logger:      log,
			Runner:      w.Runner,
			Cwd:         cwd,
			ControlHome: w.ControlHome,
			UserHome:    w.UserHome,
			RouterPort:  80,
			RouterState: w.RouterState,
			Registry:    reg,
			PortRange:   registrytest.PortRange,
			PortProbe:   w.Probe,
		},
		Logger: log,
	}
}

// projectName derives a Compose project name from domain: the domain with a
// trailing ".localhost" trimmed off.
func projectName(domain string) string {
	return strings.TrimSuffix(domain, ".localhost")
}

// indexCardFixture is the on-disk shape of a card fixture of the previous
// version, which has no declared list (see internal/overview/card).
type indexCardFixture struct {
	Version        int      `json:"version"`
	Project        string   `json:"project"`
	Domain         string   `json:"domain"`
	Slug           string   `json:"slug"`
	Host           string   `json:"host"`
	Root           string   `json:"root"`
	Branch         string   `json:"branch"`
	LabelNamespace string   `json:"labelNamespace"`
	Services       []string `json:"services"`
	UpdatedAt      string   `json:"updatedAt"`
}

// WriteIndexCard writes a fixture index card of the previous version directly,
// as an `up` of that version would have left it — mirroring
// registrytest.WriteRecord.
// This is what gives `list` a "last seen" branch and root for a
// registration whose live Git identity is gone.
func (w *World) WriteIndexCard(repositoryID, worktreeID, project, domain, slug, host, root, branch string) {
	w.t.Helper()
	path := card.IndexCardPath(w.ControlHome, repositoryID, worktreeID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatalf("mkdir for index card: %v", err)
	}
	data, err := json.Marshal(indexCardFixture{
		Version: 1, Project: project, Domain: domain, Slug: slug, Host: host,
		Root: root, Branch: branch, LabelNamespace: brand.LabelNamespace,
		Services: []string{}, UpdatedAt: "2026-01-01T00:00:00.000Z",
	})
	if err != nil {
		w.t.Fatalf("marshal index card: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		w.t.Fatalf("write index card: %v", err)
	}
}

// WriteRoutedCard writes the card an `up` leaves for ref: root as the directory
// it saw the worktree in, and the services it routed, each with the URL the
// router serves it at. It declares those services and no others. The
// worktree's home must exist (Register makes it).
func (w *World) WriteRoutedCard(ref worktree.Ref, project, domain, root, branch string, routes ...card.IndexService) {
	w.t.Helper()
	declared := make([]string, len(routes))
	for i, route := range routes {
		declared[i] = route.Name
	}
	err := card.WriteIndexCard(w.ControlHome, ref.RepositoryID, ref.WorktreeID, card.IndexCard{
		Project: project, Domain: domain, Slug: ref.Slug, Host: layout.WorktreeHost(ref.Slug, domain),
		Root: root, Branch: branch, LabelNamespace: brand.LabelNamespace, Services: routes, Declared: declared,
		UpdatedAt: "2026-01-01T00:00:00.000Z",
	})
	if err != nil {
		w.t.Fatalf("write routed card for %s: %v", ref.Slug, err)
	}
}

// Register is what a finished `up` leaves behind, as far as the other verbs
// can see: identity markers, a complete registration recording namespace, the
// worktree's home, and one running container per service plus a data volume.
// root defaults to w.Root.
func (w *World) Register(root, domain, slug, namespace string, services ...string) worktree.Ref {
	w.t.Helper()
	if root == "" {
		root = w.Root
	}
	// Claimed first, as up claims it: a control home treerig did not create is refused.
	if err := files.SecureControlDirectories(layout.ControlLayout(w.ControlHome), w.UserHome); err != nil {
		w.t.Fatalf("control home: %v", err)
	}
	identities := registry.NewIdentityService(root, w.Runner, nil)
	identity, err := registrytest.Register(context.Background(), w.ControlHome, identities, root, domain, slug, &namespace, "complete")
	if err != nil {
		w.t.Fatalf("register %s: %v", slug, err)
	}
	if err := files.SecureWorktreeDirectories(layout.WorktreeLayout(w.ControlHome, identity.RepositoryID, identity.WorktreeID), w.UserHome); err != nil {
		w.t.Fatalf("home for %s: %v", slug, err)
	}
	ref := worktree.Ref{RepositoryID: identity.RepositoryID, WorktreeID: identity.WorktreeID, Slug: slug}
	w.Docker.Up(ref, namespace, services...)
	return ref
}

// SetPorts records ports in ref's registration, as a finished `up` leaves
// them. The rest of the record, host routes included, is kept.
func (w *World) SetPorts(ref worktree.Ref, ports map[string]int) {
	w.t.Helper()
	record, err := registry.NewStore(w.ControlHome, ref.RepositoryID).Find(ref.WorktreeID)
	if err != nil || record == nil {
		w.t.Fatalf("SetPorts: no registration for %s: %v", ref.Slug, err)
	}
	routes := make([]registrytest.HostRouteJSON, len(record.HostRoutes))
	for i, route := range record.HostRoutes {
		routes[i] = registrytest.HostRouteJSON(route)
	}
	if _, err := registrytest.WriteRecord(w.ControlHome, registrytest.RecordJSON{
		Version: 1, RepositoryID: record.RepositoryID, WorktreeID: record.WorktreeID,
		Slug: record.Slug, Domain: record.Domain, LabelNamespace: record.LabelNamespace,
		Initialization: "complete", Ports: ports, HostRoutes: routes,
	}); err != nil {
		w.t.Fatalf("SetPorts: %v", err)
	}
}

// NoAutomounts is a mount table with nothing automounted, which every
// command-level test gives its context so a state word never depends on the
// machine the tests run on.
func NoAutomounts() (worktreestate.Mounts, error) {
	return worktreestate.Mounts{"/": "ext4"}, nil
}
