//go:build integration

package cli_test

// A worktree that v0.1.0 brought up moves to the build under test, and back.
// Against a real Docker daemon, v0.1.0 brings up a linked worktree and with it
// the shared router; the build under test then reads what v0.1.0 left (its
// labels, its registration, its router), `up` keeps the worktree's containers
// and volumes and the router container, and `down` works. The way back: before
// any pin exists, v0.1.0 reads, stops and removes that worktree. Last, the
// build under test, pinned to itself, removes a second worktree it brought up,
// and nothing labelled is left.
//
// Like TestRealV010PinRemovesARealWorktree it runs only in go.yml's
// docker-old-pin job (oldPinGate), because the shared router is one Compose
// project per Docker daemon, and sweeps by label when it ends.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/backend"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/router"
)

// upgradeConfig is the treerig.toml of the test's repository. v0.1.0 reads
// project.label-namespace as this build does (docs/configuration.md at the
// v0.1.0 tag), so both label what they create with the test's own namespace.
const upgradeConfig = `[project]
name = "upgrade"
domain = "upgrade.localhost"
label-namespace = "` + upgradeNamespace + `"
[compose]
file = "compose.yaml"
[service.api]
port = 8080
[service.api.index]
label = "API"
`

// upgradePortRange is the loopback port range of the test's own treerig root.
const upgradePortRange = "30600-30699"

// upgradePinLabel is the release label the build under test is pinned under.
const upgradePinLabel = "upgrade-test"

// upgradeWorktree is a linked worktree of the test's repository, and what
// proves what it owns.
type upgradeWorktree struct {
	// name is the worktree's directory name, which messages use for it.
	name string
	dir  string
	id   string
	// ownership is the labels that prove the worktree owns a resource, and
	// project the Compose project label of what it started.
	ownership, project []string
	// registration is the worktree's record in the control home, which a
	// removal deletes.
	registration string
}

// upgradeIdentify reads the identity markers a treerig run left in the linked
// worktree at dir.
func upgradeIdentify(t *testing.T, dir, controlHome string) upgradeWorktree {
	t.Helper()
	gitDir := oldPinGitOutput(t, dir, "rev-parse", "--path-format=absolute", "--git-dir")
	commonDir := oldPinGitOutput(t, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	repositoryID := registrytest.ReadIdentityMarker(t, filepath.Join(commonDir, brand.MarkerDir, "repository-id"))
	worktreeID := registrytest.ReadIdentityMarker(t, filepath.Join(gitDir, brand.MarkerDir, "worktree-id"))
	return upgradeWorktree{
		name:         filepath.Base(dir),
		dir:          dir,
		id:           worktreeID,
		ownership:    ownershipFilters(upgradeNamespace, repositoryID, worktreeID),
		project:      []string{backend.ComposeProjectLabel + "=" + layout.ComposeProjectName(repositoryID, worktreeID)},
		registration: filepath.Join(registry.RegistryDirectory(controlHome, repositoryID), worktreeID+".json"),
	}
}

// upgradeOwned is the identifiers of what the worktree owns, sorted, as
// "kind id", so two inventories compare with slices.Equal.
func upgradeOwned(t *testing.T, lister dockerLister, worktree upgradeWorktree) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	found, err := ownedResources(ctx, lister, worktree.ownership)
	if err != nil {
		t.Fatalf("inventory of %s: %v", worktree.name, err)
	}
	names := make([]string, len(found))
	for i, resource := range found {
		names[i] = resource.String()
	}
	slices.Sort(names)
	return names
}

// requireEachKind fails the test unless owned names at least one container,
// one volume and one network, so that "unchanged" or "none left" means
// something.
func requireEachKind(t *testing.T, worktree upgradeWorktree, when string, owned []string) {
	t.Helper()
	for _, kind := range ownedKinds {
		if !slices.ContainsFunc(owned, func(name string) bool { return strings.HasPrefix(name, string(kind)+" ") }) {
			t.Fatalf("%s %s owns no %s (it owns %v)", when, worktree.name, kind, owned)
		}
	}
}

// requireNoContainers fails the test if the worktree owns a container.
func requireNoContainers(t *testing.T, lister dockerLister, worktree upgradeWorktree, when string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	ids, err := lister.List(ctx, kindContainer, worktree.ownership)
	if err != nil {
		t.Fatalf("containers of %s: %v", worktree.name, err)
	}
	if len(ids) != 0 {
		t.Fatalf("%s %s still owns containers %v", when, worktree.name, ids)
	}
}

// upgradeRouter is the router's containers, each by its full identifier, with
// the router protocol its labels carry: brand.LabelNamespace +
// ".router-protocol". Containers are the ones the treerig root treerigHome
// started (router.RouterHomeLabel), found by label and never by name.
func upgradeRouter(t *testing.T, lister dockerLister, treerigHome string) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	ids, err := lister.List(ctx, kindContainer, []string{router.RouterHomeLabel + "=" + treerigHome})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Fatalf("no router container carries %s=%s", router.RouterHomeLabel, treerigHome)
	}
	format := `{{ .Id }} {{ index .Config.Labels "` + brand.LabelNamespace + `.router-protocol" }}`
	output, err := exec.CommandContext(ctx, "docker", append([]string{"inspect", "--format", format}, ids...)...).Output()
	if err != nil {
		t.Fatalf("docker inspect %v: %v", ids, err)
	}
	protocols := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		id, protocol, _ := strings.Cut(line, " ")
		if protocol == "" {
			t.Fatalf("router container %s carries no %s.router-protocol label", id, brand.LabelNamespace)
		}
		protocols[id] = protocol
	}
	return protocols
}

// upgradeSentinel is what the test writes into the worktree's volume before
// `down`, to show after the next `up` that the volume kept its data.
const upgradeSentinel = "kept across down and up"

// upgradeSentinelPath is where the sentinel goes: the fixture's api service
// mounts its volume at /data.
const upgradeSentinelPath = "/data/upgrade-sentinel"

// upgradeContainer is the ID of the one running container the worktree owns.
func upgradeContainer(t *testing.T, lister dockerLister, worktree upgradeWorktree) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	ids, err := lister.List(ctx, kindContainer, worktree.ownership)
	if err != nil {
		t.Fatalf("containers of %s: %v", worktree.name, err)
	}
	if len(ids) != 1 {
		t.Fatalf("%s owns %d containers %v, want the api service's one", worktree.name, len(ids), ids)
	}
	return ids[0]
}

// upgradeExec runs script with sh in the worktree's container and returns its
// standard output, failing the test on any error.
func upgradeExec(t *testing.T, lister dockerLister, worktree upgradeWorktree, script string) string {
	t.Helper()
	id := upgradeContainer(t, lister, worktree)
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", "exec", id, "sh", "-c", script).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("docker exec %s in %s (%s): %v\n%s", script, worktree.name, id, err, exit.Stderr)
		}
		t.Fatalf("docker exec %s in %s (%s): %v", script, worktree.name, id, err)
	}
	return string(output)
}

// upgradeVolumes is the sorted names of the volumes the worktree owns.
func upgradeVolumes(t *testing.T, lister dockerLister, worktree upgradeWorktree) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	names, err := lister.List(ctx, kindVolume, worktree.ownership)
	if err != nil {
		t.Fatalf("volumes of %s: %v", worktree.name, err)
	}
	slices.Sort(names)
	return names
}

// upgradeStatusService is the part of a `status --json` service the test reads.
type upgradeStatusService struct {
	Service string `json:"service"`
	State   string `json:"state"`
}

// requireStatusFinds fails the test unless the output of `status --json` says
// the worktree is registered and lists its api service with a state: `status`
// exits 0 for a directory it cannot find a registration for, too.
func requireStatusFinds(t *testing.T, worktree upgradeWorktree, result invocation) {
	t.Helper()
	var report struct {
		Registered bool                   `json:"registered"`
		Services   []upgradeStatusService `json:"services"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &report); err != nil {
		t.Fatalf("this build's status --json in %s: %v\n%s", worktree.name, err, result.Stdout)
	}
	if !report.Registered {
		t.Fatalf("this build's status --json in %s says it is not registered:\n%s", worktree.name, result.Stdout)
	}
	if !slices.ContainsFunc(report.Services, func(s upgradeStatusService) bool { return s.Service == "api" && s.State != "" }) {
		t.Fatalf("this build's status --json in %s lists no api service with a state:\n%s", worktree.name, result.Stdout)
	}
}

// requireRemoved fails the test unless nothing the worktree owned is left in
// Docker, by its ownership labels and by its Compose project, and its
// registration is gone. The messages name the worktree.
func requireRemoved(t *testing.T, lister dockerLister, worktree upgradeWorktree) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	requireNoOwnedResources(ctx, t, lister, worktree.ownership...)
	requireNoOwnedResources(ctx, t, lister, worktree.project...)
	switch _, err := os.Lstat(worktree.registration); {
	case err == nil:
		t.Errorf("registration of %s, %s, still exists; want it gone", worktree.name, worktree.registration)
	case !errors.Is(err, fs.ErrNotExist):
		t.Errorf("registration of %s, %s: %v", worktree.name, worktree.registration, err)
	}
}

// upgradeLoginHost is the host of the first worktree, feature/login, under
// upgradeConfig's domain.
const upgradeLoginHost = "feature-login.upgrade.localhost"

// upgradeIndexServices is the number of service links v0.1.0's `index --json`
// (stdout) gives the worktree on host, and whether it lists the worktree at all.
// v0.1.0 lists one entry per registration whether or not it reads the card; a
// card it cannot read costs the entry its service links.
func upgradeIndexServices(t *testing.T, stdout, host string) (links int, listed bool) {
	t.Helper()
	var index struct {
		Entries []struct {
			Host     string
			Services []struct{ Service string }
		}
	}
	if err := json.Unmarshal([]byte(stdout), &index); err != nil {
		t.Fatalf("v0.1.0's index --json: %v\n%s", err, stdout)
	}
	for _, entry := range index.Entries {
		if entry.Host == host {
			return len(entry.Services), true
		}
	}
	return 0, false
}

// requireURLsShown fails the test unless this build's `status --json` and `list
// --json`, run in dir, both give the routed service api a URL on the worktree's
// host: `list` reads the services from the worktree's index card, so a card it
// took for no card shows none.
func requireURLsShown(t *testing.T, succeeds func(who, binary, dir string, args ...string) invocation, built, dir, when string) {
	t.Helper()
	var status struct {
		Services []struct{ Service, URL string }
	}
	if err := json.Unmarshal([]byte(succeeds("this build", built, dir, "status", "--json").Stdout), &status); err != nil {
		t.Fatalf("%s: status --json: %v", when, err)
	}
	var list struct {
		Entries []struct {
			Host string
			URLs []struct{ Service, URL string }
		}
	}
	if err := json.Unmarshal([]byte(succeeds("this build", built, dir, "list", "--json").Stdout), &list); err != nil {
		t.Fatalf("%s: list --json: %v", when, err)
	}
	shown := func(service, url string) bool {
		return service == "api" && strings.HasPrefix(url, "http://"+upgradeLoginHost)
	}
	if !slices.ContainsFunc(status.Services, func(s struct{ Service, URL string }) bool { return shown(s.Service, s.URL) }) {
		t.Errorf("%s: status shows no URL for api on %s: %+v", when, upgradeLoginHost, status.Services)
	}
	found := false
	for _, entry := range list.Entries {
		if entry.Host != upgradeLoginHost {
			continue
		}
		for _, u := range entry.URLs {
			found = found || shown(u.Service, u.URL)
		}
	}
	if !found {
		t.Errorf("%s: list shows no URL for api on %s (the worktree's card read as no card?): %+v", when, upgradeLoginHost, list.Entries)
	}
}

func TestV010WorktreeUpgradesToThisBuild(t *testing.T) {
	old := requireOldPinRelease(t)
	built := buildBinary(t)

	root := oldPinScratchRoot(t)
	treerigHome, controlHome, mainDir, home := filepath.Join(root, "treerig-home"), filepath.Join(root, "control-home"), filepath.Join(root, "repo"), filepath.Join(root, "home")
	loginDir, accountDir := filepath.Join(root, "repo-login"), filepath.Join(root, "repo-account")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPinSettings(t, treerigHome, freePorts(t, 1)[0], upgradePortRange)
	oldPinRepository(t, mainDir, upgradeConfig)
	gitRun(t, mainDir, "worktree", "add", "-b", "feature/login", loginDir)
	gitRun(t, mainDir, "worktree", "add", "-b", "feature/account", accountDir)

	// Registered before anything is started, so a failure at any point, or a
	// Fatal, still sweeps.
	lister := dockerLister{}
	t.Cleanup(func() {
		if err := sweepOwned(lister, []string{upgradeNamespace}, []string{treerigHome}); err != nil {
			t.Errorf("sweeping what the test started: %v", err)
		}
	})

	env := oldPinEnvironment(treerigHome, controlHome, home)
	// succeeds runs the CLI of who ("v0.1.0" or "this build") and fails the
	// test, naming both and the worktree, unless it exits 0.
	succeeds := func(who, binary, dir string, args ...string) invocation {
		t.Helper()
		result := runTreerig(t, binary, dir, args, treerigOptions{env: env, timeout: 5 * time.Minute})
		if result.Code != 0 {
			t.Fatal(result.failed(fmt.Sprintf("%s %s in %s", who, strings.Join(args, " "), filepath.Base(dir))))
		}
		return result
	}
	const oldBuild, thisBuild = "v0.1.0", "this build"

	// v0.1.0 brings up the first worktree, and with it the router. Its
	// commands are the top-level `up`, `down` and `status`, and `worktree
	// remove` (internal/commands/testdata/oldpin/v0.1.0/help,
	// worktree-remove-help).
	succeeds(oldBuild, old, loginDir, "up")
	login := upgradeIdentify(t, loginDir, controlHome)
	ownedByOld := upgradeOwned(t, lister, login)
	requireEachKind(t, login, "after v0.1.0's up", ownedByOld)
	routerByOld := upgradeRouter(t, lister, treerigHome)
	if _, err := os.Stat(login.registration); err != nil {
		t.Fatalf("after v0.1.0's up in %s: %v", login.name, err)
	}

	// The build under test reads the old labels and registration (`status`
	// finds the worktree and its service), and its `up` keeps the worktree's
	// containers and volumes and adopts the router, which keeps its
	// containers and their protocol label.
	requireStatusFinds(t, login, succeeds(thisBuild, built, loginDir, "status", "--json"))
	// The card v0.1.0 wrote is read as a card until this build's `up` rewrites
	// it: `status` and `list` show the worktree's URLs, as v0.1.0's own
	// `index` gives the worktree its service link.
	requireURLsShown(t, succeeds, built, loginDir, "on the card v0.1.0 wrote")
	indexed := succeeds(oldBuild, old, loginDir, "index", "--json")
	if links, listed := upgradeIndexServices(t, indexed.Stdout, upgradeLoginHost); !listed || links < 1 {
		t.Fatalf("v0.1.0's index lists %s = %v with %d service links after its own up, want it listed with at least one:\n%s",
			upgradeLoginHost, listed, links, indexed.Stdout)
	}
	succeeds(thisBuild, built, loginDir, "up")
	if got := upgradeOwned(t, lister, login); !slices.Equal(got, ownedByOld) {
		t.Errorf("up changed what %s owns:\nbefore %v\nafter  %v", login.name, ownedByOld, got)
	}
	if got := upgradeRouter(t, lister, treerigHome); !maps.Equal(got, routerByOld) {
		t.Errorf("up changed the router's containers or their protocol label:\nbefore %v\nafter  %v", routerByOld, got)
	}

	// `down` stops the services and keeps the data: the same volumes, still
	// holding what was written to them, after the next `up`.
	upgradeExec(t, lister, login, "printf %s '"+upgradeSentinel+"' > "+upgradeSentinelPath)
	volumes := upgradeVolumes(t, lister, login)
	if len(volumes) == 0 {
		t.Fatalf("%s owns no volume before down; there is no data to keep", login.name)
	}
	succeeds(thisBuild, built, loginDir, "down")
	requireNoContainers(t, lister, login, "after this build's down")
	if got := upgradeVolumes(t, lister, login); !slices.Equal(got, volumes) {
		t.Fatalf("down changed the volumes of %s:\nbefore %v\nafter  %v", login.name, volumes, got)
	}
	succeeds(thisBuild, built, loginDir, "up")
	requireEachKind(t, login, "after down and up", upgradeOwned(t, lister, login))
	if got := upgradeVolumes(t, lister, login); !slices.Equal(got, volumes) {
		t.Errorf("down and up changed the volumes of %s:\nbefore %v\nafter  %v", login.name, volumes, got)
	}
	if got := upgradeExec(t, lister, login, "cat "+upgradeSentinelPath); got != upgradeSentinel {
		t.Errorf("after down and up, %s in %s holds %q, want %q", upgradeSentinelPath, login.name, got, upgradeSentinel)
	}

	// A second worktree that only this build brings up.
	succeeds(thisBuild, built, accountDir, "up")
	account := upgradeIdentify(t, accountDir, controlHome)
	requireEachKind(t, account, "after this build's up", upgradeOwned(t, lister, account))

	// The way back, on the worktree v0.1.0 brought up and this build then
	// brought up: v0.1.0 runs `status`, `down` and `worktree remove`. A release
	// build removes with itself when no pin exists, which holds until the pin
	// below.
	// The card this build's `up` wrote is one v0.1.0 reads as no card, so its
	// `index` still lists the worktree (from the registry) but without its
	// service links, until v0.1.0's own `up`; this build still shows the
	// worktree's URLs.
	requireURLsShown(t, succeeds, built, loginDir, "on the card this build wrote")
	indexed = succeeds(oldBuild, old, loginDir, "index", "--json")
	if links, listed := upgradeIndexServices(t, indexed.Stdout, upgradeLoginHost); !listed || links != 0 {
		t.Errorf("v0.1.0's index lists %s = %v with %d service links after this build's up, want it listed with none:\n%s",
			upgradeLoginHost, listed, links, indexed.Stdout)
	}
	succeeds(oldBuild, old, loginDir, "status")
	succeeds(oldBuild, old, loginDir, "down")
	requireNoContainers(t, lister, login, "after v0.1.0's down")
	succeeds(oldBuild, old, loginDir, "worktree", "remove", "--yes")
	requireRemoved(t, lister, login)

	// This build removes the second worktree. It is a development build, so it
	// pins itself first, as release-smoke.sh's `--pin file` does.
	succeeds(thisBuild, built, accountDir, "teardown", "pin", "--file", built, "--sha256", fileSHA256(t, built), "--release", upgradePinLabel, "--yes")
	removed := succeeds(thisBuild, built, accountDir, "remove", "--yes")
	if !strings.Contains(removed.Stderr, "(release "+upgradePinLabel+")") {
		t.Errorf("remove in %s did not say it ran the pinned release %s:\n%s", account.name, upgradePinLabel, removed.Stderr)
	}
	requireRemoved(t, lister, account)
}
