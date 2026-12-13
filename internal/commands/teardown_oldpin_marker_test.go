package commands_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/commands/commandstest"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry"
)

// A removal marker that a 0.1.x pin leaves behind is harmless
// (docs/design/teardown.md, "A removal by an old pin leaves a marker"): a
// build that wrote the marker started a removal, and an old pin finished it by
// deleting the registration, which is all 0.1.x knows to delete. The pin is a
// fake that does that and nothing else.
func TestOldPinLeavesAMarkerThatIsHarmless(t *testing.T) {
	w := commandstest.New(t, "feature/login", acmeDomain)
	first := w.Register("", acmeDomain, "feature-login", brand.LabelNamespace, "api")
	paths := layout.WorktreeLayout(w.ControlHome, first.RepositoryID, first.WorktreeID)
	if err := os.WriteFile(paths.RemovalPath, []byte(registry.RemovalMarkerContents()), 0o600); err != nil {
		t.Fatal(err)
	}

	// The old pin's removal: the registration goes, the marker (which it has
	// never heard of) stays.
	record := filepath.Join(registry.RegistryDirectory(w.ControlHome, first.RepositoryID), first.WorktreeID+".json")
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.RemovalPath); err != nil {
		t.Fatalf("the marker is gone before anything cleared it: %v", err)
	}

	// `list` enumerates registrations, not markers: nothing is shown.
	report, err := commands.ListWithContext(context.Background(), w.Context("", acmeDomain, nil).CommandContext, commands.ListOptions{JSON: true})
	if err != nil {
		t.Fatalf("ListWithContext: %v", err)
	}
	if len(report.Entries) != 0 {
		t.Fatalf("list shows %+v, want nothing: a marker no registration points at is never listed", report.Entries)
	}

	// A later `up` of a worktree that registers again clears the marker it
	// finds.
	tc := w.Context("", acmeDomain, nil)
	givePorts(tc)
	if _, err := up(t, tc, commandstest.NewFakeRouter(80), &commandstest.FakeIndex{}, commands.UpOptions{}); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if removing, err := tc.Registry.Store(first.RepositoryID).Removing(first.WorktreeID); err != nil || removing {
		t.Fatalf("Removing = %v, %v; the marker should be gone", removing, err)
	}
	if _, err := os.Stat(paths.RemovalPath); !os.IsNotExist(err) {
		t.Fatalf("the marker file: %v, want it gone", err)
	}
}
