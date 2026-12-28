package commands_test

// What a card records of the services a worktree declares, and that `status`
// and `list` give the same state word for them: a service that is declared but
// not routed, and never started, counts in both.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/overview/card"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/stateformat"
	"github.com/sofired/treerig/internal/worktree"
)

func TestUpRecordsEveryDeclaredServiceInTheCard(t *testing.T) {
	// The Compose file declares db, which treerig.toml does not route.
	upAndRead := func(t *testing.T, options commands.UpOptions) *card.IndexCard {
		t.Helper()
		w := commandstest.New(t, "feature/login", acme)
		w.Docker.Services = []string{"mail", "api", "db"}
		tc := w.Context("", acme, nil)
		givePorts(tc)
		result, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, options)
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		got, err := card.ReadIndexCard(w.ControlHome, result.Registration.RepositoryID, result.Registration.WorktreeID)
		if err != nil || got == nil {
			t.Fatalf("ReadIndexCard = %+v, %v", got, err)
		}
		return got
	}

	t.Run("names the services of the Compose model, routed or not, in the order status lists them", func(t *testing.T) {
		got := upAndRead(t, commands.UpOptions{})
		if want := []string{"api", "db", "mail"}; !slices.Equal(got.Declared, want) {
			t.Fatalf("declared = %v, want %v", got.Declared, want)
		}
		var routed []string
		for _, service := range got.Services {
			routed = append(routed, service.Name)
		}
		if want := []string{"api", "mail"}; !slices.Equal(routed, want) {
			t.Fatalf("services = %v, want only the routed %v", routed, want)
		}
	})

	t.Run("names them all after an up that started one", func(t *testing.T) {
		got := upAndRead(t, commands.UpOptions{Services: []string{"api"}})
		if want := []string{"api", "db", "mail"}; !slices.Equal(got.Declared, want) {
			t.Fatalf("declared = %v, want %v", got.Declared, want)
		}
	})

	t.Run("writes the card at the current version", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		result, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		data, err := os.ReadFile(card.IndexCardPath(w.ControlHome, result.Registration.RepositoryID, result.Registration.WorktreeID))
		if err != nil {
			t.Fatal(err)
		}
		if verdict, _ := stateformat.JSON(data, stateformat.IndexCard); verdict != stateformat.Current {
			t.Fatalf("verdict = %v for\n%s", verdict, data)
		}
		if !strings.Contains(string(data), `"declared"`) {
			t.Fatalf("no declared list in\n%s", data)
		}
	})

	t.Run("writes a card of the previous version, and warns, for a project that declares more than a card holds", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		names := make([]string, card.MaxServices+1)
		for i := range names {
			names[i] = fmt.Sprintf("service-%03d", i)
		}
		w.Docker.Services = append([]string{"api", "mail"}, names...)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		result, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		file := card.IndexCardPath(w.ControlHome, result.Registration.RepositoryID, result.Registration.WorktreeID)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if verdict, _ := stateformat.JSON(data, stateformat.IndexCardPrevious); verdict != stateformat.Current || strings.Contains(string(data), `"declared"`) {
			t.Fatalf("want a card of the previous version with no declared list, got\n%s", data)
		}
		got, err := card.ReadIndexCardAt(file)
		if err != nil || got == nil || len(got.Services) != 2 || got.Declared != nil {
			t.Fatalf("card = %+v, %v", got, err)
		}
		lines, _ := tc.Logger.Snapshot()
		want := fmt.Sprintf("feature-login.acme.localhost declares %d services, more than the %d its index card records", card.MaxServices+3, card.MaxServices)
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want) }) {
			t.Fatalf("no warning %q in %q", want, lines)
		}
	})

	t.Run("writes a card of the previous version, and warns, when the declared names make the card too large", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		// card.MaxServices names of the longest a card accepts encode past
		// the size a card may hold, though their count fits.
		names := make([]string, card.MaxServices-2)
		for i := range names {
			name := fmt.Sprintf("service-%03d-", i)
			names[i] = name + strings.Repeat("x", 512-len(name))
		}
		w.Docker.Services = append([]string{"api", "mail"}, names...)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		result, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		file := card.IndexCardPath(w.ControlHome, result.Registration.RepositoryID, result.Registration.WorktreeID)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if verdict, _ := stateformat.JSON(data, stateformat.IndexCardPrevious); verdict != stateformat.Current || strings.Contains(string(data), `"declared"`) {
			t.Fatalf("want a card of the previous version with no declared list, got %d bytes", len(data))
		}
		lines, _ := tc.Logger.Snapshot()
		want := "feature-login.acme.localhost declares services whose names make its index card too large to record them all"
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want) }) {
			t.Fatalf("no warning %q in %q", want, lines)
		}
	})

	t.Run("fails before it starts the worktree's services, and leaves the card, when Compose cannot list the services", func(t *testing.T) {
		// The model is read by several steps before the card's; fail only the
		// last of them, which an `up` of the same project makes visible in the
		// calls it makes.
		count := func() (before int, w *commandstest.World) {
			w = commandstest.New(t, "feature/login", acme)
			w.Register("", acme, "feature-login", brand.LabelNamespace, "api", "mail")
			tc := w.Context("", acme, nil)
			givePorts(tc)
			if _, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{}); err != nil {
				t.Fatalf("Up: %v", err)
			}
			for _, call := range w.Docker.Calls() {
				if strings.Contains(call, "config --format json") {
					if strings.Contains(call, "--no-interpolate") {
						return before, w
					}
					before++
				}
			}
			t.Fatal("up never read the service names")
			return 0, nil
		}
		skip, _ := count()

		w := commandstest.New(t, "feature/login", acme)
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api", "mail")
		w.WriteRoutedCard(ref, "acme", acme, w.Root, "feature/login", card.IndexService{Name: "api", URL: "http://feature-login." + acme})
		file := card.IndexCardPath(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		before, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		w.Docker.FailCallAfter("config --format json", skip, "no such file: compose.yaml", 1, -1)
		tc := w.Context("", acme, nil)
		givePorts(tc)
		_, err = up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{})
		if err == nil || !strings.HasPrefix(err.Error(), "Compose couldn't read this worktree: ") {
			t.Fatalf("up = %v, want it to say Compose couldn't read the worktree", err)
		}
		after, readErr := os.ReadFile(file)
		if readErr != nil || !bytes.Equal(before, after) {
			t.Fatalf("the card changed (%v):\n%s\nwas\n%s", readErr, after, before)
		}
		for _, call := range w.Docker.Calls() {
			if strings.Contains(call, " up ") {
				t.Fatalf("up started something: %s", call)
			}
		}
	})

	t.Run("rewrites the card of the previous version as the current one", func(t *testing.T) {
		w := commandstest.New(t, "feature/login", acme)
		w.Docker.Services = []string{"api", "db", "mail"}
		ref := w.Register("", acme, "feature-login", brand.LabelNamespace, "api", "mail")
		previous := `{"version": 1, "project": "acme", "domain": "` + acme + `", "slug": "feature-login", "host": "feature-login.` + acme + `", ` +
			`"root": "` + w.Root + `", "branch": "feature/login", "labelNamespace": "` + brand.LabelNamespace + `", ` +
			`"services": [{"name": "api", "url": "http://feature-login.` + acme + `", "label": "", "purpose": ""}], "updatedAt": "2026-01-01T00:00:00.000Z"}`
		file := card.IndexCardPath(w.ControlHome, ref.RepositoryID, ref.WorktreeID)
		if err := os.WriteFile(file, []byte(previous), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := card.ReadIndexCardAt(file); err != nil || got == nil {
			t.Fatalf("the previous version reads as %+v, %v; want a card", got, err)
		}
		tc := w.Context("", acme, nil)
		givePorts(tc)
		if _, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{}); err != nil {
			t.Fatalf("Up: %v", err)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if verdict, _ := stateformat.JSON(data, stateformat.IndexCard); verdict != stateformat.Current || !strings.Contains(string(data), `"declared"`) {
			t.Fatalf("the card after up (verdict %v) is\n%s", verdict, data)
		}
	})
}

// agreementContainer is how one declared service's container looks in a
// fixture. A service with no entry was never created.
type agreementContainer struct {
	status string
	health string
	exit   int
}

// agreementFixture is a worktree that declares web (routed, with a URL on the
// card) and db (declared, not routed), in one of the state words.
type agreementFixture struct {
	name string
	want worktree.State
	// containers is by service name.
	containers map[string]agreementContainer
	// pending is a registration whose first `up` never finished.
	pending bool
	// removing writes the removal marker.
	removing bool
	// gone removes the directory, which Git no longer lists.
	gone bool
}

var running = agreementContainer{status: "running"}

// agreementFixtures cover every state word, and each service state a
// non-routed service can be in beside the routed one: never created, stopped,
// running and failed.
var agreementFixtures = []agreementFixture{
	{name: "removing", want: worktree.StateRemoving, removing: true, containers: map[string]agreementContainer{"web": running}},
	{name: "directory missing", want: worktree.StateDirectoryMissing, gone: true, containers: map[string]agreementContainer{"web": running}},
	{name: "unknown", want: worktree.StateUnknown, containers: map[string]agreementContainer{"web": running, "db": {status: "paused"}}},
	{name: "starting, db never created", want: worktree.StateStarting, containers: map[string]agreementContainer{"web": {status: "running", health: "starting"}}},
	{name: "failed, db never created", want: worktree.StateFailed, containers: map[string]agreementContainer{"web": {status: "exited", exit: 1}}},
	{name: "failed, db failed", want: worktree.StateFailed, containers: map[string]agreementContainer{"web": {status: "exited", exit: 1}, "db": {status: "exited", exit: 2}}},
	{name: "partly running, db never created", want: worktree.StatePartlyRunning, containers: map[string]agreementContainer{"web": running}},
	{name: "partly running, db stopped", want: worktree.StatePartlyRunning, containers: map[string]agreementContainer{"web": running, "db": {status: "created"}}},
	{name: "partly running, db failed", want: worktree.StatePartlyRunning, containers: map[string]agreementContainer{"web": running, "db": {status: "exited", exit: 1}}},
	{name: "running", want: worktree.StateRunning, containers: map[string]agreementContainer{"web": running, "db": running}},
	{name: "running, db finished", want: worktree.StateRunning, containers: map[string]agreementContainer{"web": running, "db": {status: "exited"}}},
	{name: "stopped, db never created", want: worktree.StateStopped, containers: map[string]agreementContainer{"web": {status: "created"}}},
	{name: "stopped, nothing created", want: worktree.StateStopped},
	{name: "not started", want: worktree.StateNotStarted, pending: true},
}

// agreementWorld builds the fixture's worktree: its registration, containers,
// Compose model (db and web), and a card as an `up` that has recorded every
// declared service leaves it. It returns the host that names the worktree.
func agreementWorld(t *testing.T, fixture agreementFixture) (w *commandstest.World, host string) {
	t.Helper()
	w = commandstest.New(t, "feature/login", acme)
	root := w.Worktree("app", "feature/app")
	toml := "[project]\nname = \"acme\"\ndomain = \"" + acme + "\"\n\n[compose]\nfile = \"compose.yaml\"\n\n[service.web]\n"
	if err := os.WriteFile(filepath.Join(root, brand.ConfigFile), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	w.Docker.Services = []string{"db", "web"}
	w.Docker.AddRouter(true)

	initialization := "complete"
	if fixture.pending {
		initialization = "pending"
	}
	identity := register(t, w, root, acme, "feature-app", initialization)
	ref := worktree.Ref{RepositoryID: identity.RepositoryID, WorktreeID: identity.WorktreeID, Slug: "feature-app"}
	host = layout.WorktreeHost(ref.Slug, acme)

	// Registered before the containers exist, so that each one's status can be set.
	var services []string
	for _, name := range []string{"db", "web"} {
		if _, there := fixture.containers[name]; there {
			services = append(services, name)
		}
	}
	for i, id := range w.Docker.Up(ref, brand.LabelNamespace, services...)[:len(services)] {
		container := fixture.containers[services[i]]
		w.Docker.SetStatus(id, container.status)
		w.Docker.SetHealth(id, container.health)
		w.Docker.SetExitCode(id, container.exit)
	}

	// A pending registration has the card of the `up` that finished before a
	// removal destroyed its data (docs/state-words.md).
	err := card.WriteIndexCard(w.ControlHome, ref.RepositoryID, ref.WorktreeID, card.IndexCard{
		Project: "acme", Domain: acme, Slug: ref.Slug, Host: host, Root: root, Branch: "feature/app",
		LabelNamespace: brand.LabelNamespace,
		Services:       []card.IndexService{{Name: "web", URL: "http://" + host}},
		Declared:       []string{"db", "web"},
		UpdatedAt:      "2026-01-01T00:00:00.000Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if fixture.removing {
		marker := layout.WorktreeLayout(w.ControlHome, ref.RepositoryID, ref.WorktreeID).RemovalPath
		if err := os.WriteFile(marker, []byte(registry.RemovalMarkerContents()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if fixture.gone {
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		w.Git.SetActive([]string{w.Root})
	}
	return w, host
}

func TestStatusAndListGiveTheSameWordForEveryState(t *testing.T) {
	ctx := context.Background()
	seen := map[worktree.State]bool{}
	for _, fixture := range agreementFixtures {
		seen[fixture.want] = true
		t.Run(fixture.name, func(t *testing.T) {
			w, host := agreementWorld(t, fixture)

			status, err := statusJSON(t, w.ContextWithoutConfig(""), host)
			if err != nil {
				t.Fatalf("status: %v", err)
			}
			if status.State == nil {
				t.Fatalf("status has no state: %+v", status)
			}

			tc := w.ContextWithoutConfig("")
			listed, err := commands.ListWithContext(ctx, tc.CommandContext, commands.ListOptions{JSON: true, All: true})
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			var row *commands.ListEntry
			for i := range listed.Entries {
				if listed.Entries[i].Host == host {
					row = &listed.Entries[i]
				}
			}
			if row == nil {
				t.Fatalf("list has no row for %s: %+v", host, listed.Entries)
			}
			if *status.State != fixture.want || row.State != fixture.want {
				t.Errorf("status says %q and list says %q, want both %q", *status.State, row.State, fixture.want)
			}
		})
	}
	for _, state := range worktree.States {
		if !seen[state] {
			t.Errorf("no fixture has the state %q", state)
		}
	}
}
