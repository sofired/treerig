package cli_test

// The assertion that a removal left nothing of a worktree in Docker: which
// containers, volumes and networks carry its labels. The inventory is a
// parameter, so the assertion is tested here, in the default `go test ./...`,
// with no daemon, and the tests that remove a worktree through a real daemon
// (TestRealV010PinRemovesARealWorktree) give it Docker's.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
)

// resourceKind is a kind of Docker resource that carries labels.
type resourceKind string

const (
	kindContainer resourceKind = "container"
	kindVolume    resourceKind = "volume"
	kindNetwork   resourceKind = "network"
)

// ownedKinds are the kinds the assertion looks through, in the order they are
// reported.
var ownedKinds = []resourceKind{kindContainer, kindVolume, kindNetwork}

// resourceLister is the inventory the assertion reads: the identifiers of
// every resource of a kind that carries all the label filters ("key=value", or
// "key" for any value). The real one asks Docker; a test's is a table.
type resourceLister interface {
	List(ctx context.Context, kind resourceKind, filters []string) ([]string, error)
}

// ownedResource is one resource an inventory found.
type ownedResource struct {
	kind resourceKind
	id   string
}

// String is "container abc123".
func (r ownedResource) String() string { return string(r.kind) + " " + r.id }

// ownershipFilters are the labels that prove a worktree owns a resource, the
// three Inventory matches on: managed, repository and worktree
// (docs/design/state.md).
func ownershipFilters(namespace, repositoryID, worktreeID string) []string {
	return []string{
		brand.ManagedLabel(namespace) + "=true",
		brand.RepositoryLabel(namespace) + "=" + repositoryID,
		brand.WorktreeLabel(namespace) + "=" + worktreeID,
	}
}

// ownedResources is every container, volume and network lister finds that
// carries all of filters. An inventory that cannot answer is an error, never
// an empty answer.
func ownedResources(ctx context.Context, lister resourceLister, filters []string) ([]ownedResource, error) {
	var found []ownedResource
	for _, kind := range ownedKinds {
		ids, err := lister.List(ctx, kind, filters)
		if err != nil {
			return nil, fmt.Errorf("listing %ss labelled %s: %w", kind, strings.Join(filters, ", "), err)
		}
		for _, id := range ids {
			found = append(found, ownedResource{kind: kind, id: id})
		}
	}
	return found, nil
}

// failureReporter is the part of testing.TB the assertion fails through, so
// its own test can watch it fail.
type failureReporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// requireNoOwnedResources fails t, naming each one, for every container,
// volume or network lister finds that carries all of filters, and for an
// inventory that cannot answer: a removal is proved by what the daemon holds,
// so a question it did not answer proves nothing. With no filters it fails,
// since an empty selection would match everything or nothing.
func requireNoOwnedResources(ctx context.Context, t failureReporter, lister resourceLister, filters ...string) {
	t.Helper()
	if len(filters) == 0 {
		t.Errorf("no label filters given: the assertion would say nothing")
		return
	}
	left, err := ownedResources(ctx, lister, filters)
	if err != nil {
		t.Errorf("could not tell what is left: %v", err)
		return
	}
	if len(left) == 0 {
		return
	}
	names := make([]string, len(left))
	for i, resource := range left {
		names[i] = resource.String()
	}
	t.Errorf("%d resource(s) labelled %s are left: %s", len(left), strings.Join(filters, ", "), strings.Join(names, ", "))
}

// fakeResource is one resource of a fake daemon.
type fakeResource struct {
	kind   resourceKind
	id     string
	labels map[string]string
}

// fakeDaemon is a resourceLister over a table, answering as `docker ... ls
// --filter label=` does: a resource matches when it carries every filter.
type fakeDaemon struct {
	resources []fakeResource
	err       error
}

// List is resourceLister's.
func (d fakeDaemon) List(_ context.Context, kind resourceKind, filters []string) ([]string, error) {
	if d.err != nil {
		return nil, d.err
	}
	var ids []string
next:
	for _, resource := range d.resources {
		if resource.kind != kind {
			continue
		}
		for _, filter := range filters {
			key, value, hasValue := strings.Cut(filter, "=")
			got, present := resource.labels[key]
			if !present || (hasValue && got != value) {
				continue next
			}
		}
		ids = append(ids, resource.id)
	}
	return ids, nil
}

// recordedFailure is a failureReporter that keeps what it was told.
type recordedFailure struct {
	messages []string
}

// Helper is failureReporter's.
func (*recordedFailure) Helper() {}

// Errorf is failureReporter's.
func (r *recordedFailure) Errorf(format string, args ...any) {
	r.messages = append(r.messages, fmt.Sprintf(format, args...))
}

func TestRequireNoOwnedResources(t *testing.T) {
	const namespace, repository, worktreeID = "dev.treerig-test-fake", "repo-1", "wt-1"
	ctx := context.Background()
	owned := func(kind resourceKind, id string) fakeResource {
		labels := map[string]string{}
		for _, filter := range ownershipFilters(namespace, repository, worktreeID) {
			key, value, _ := strings.Cut(filter, "=")
			labels[key] = value
		}
		return fakeResource{kind: kind, id: id, labels: labels}
	}
	filters := ownershipFilters(namespace, repository, worktreeID)

	for _, kind := range ownedKinds {
		t.Run("a leftover "+string(kind)+" fails it, and is named", func(t *testing.T) {
			var failure recordedFailure
			requireNoOwnedResources(ctx, &failure, fakeDaemon{resources: []fakeResource{owned(kind, "left-1")}}, filters...)
			want := string(kind) + " left-1"
			if len(failure.messages) != 1 || !strings.Contains(failure.messages[0], want) {
				t.Fatalf("failures = %q, want one naming %q", failure.messages, want)
			}
		})
	}

	t.Run("every kind left is named", func(t *testing.T) {
		var failure recordedFailure
		daemon := fakeDaemon{resources: []fakeResource{owned(kindNetwork, "n1"), owned(kindContainer, "c1"), owned(kindVolume, "v1")}}
		requireNoOwnedResources(ctx, &failure, daemon, filters...)
		if len(failure.messages) != 1 {
			t.Fatalf("failures = %q, want one", failure.messages)
		}
		for _, want := range []string{"container c1", "volume v1", "network n1"} {
			if !strings.Contains(failure.messages[0], want) {
				t.Errorf("failure %q does not name %q", failure.messages[0], want)
			}
		}
	})

	t.Run("an empty daemon passes", func(t *testing.T) {
		var failure recordedFailure
		requireNoOwnedResources(ctx, &failure, fakeDaemon{}, filters...)
		if len(failure.messages) != 0 {
			t.Fatalf("failures = %q, want none", failure.messages)
		}
	})

	t.Run("another worktree's resources, and a resource with only some of the labels, are not this one's", func(t *testing.T) {
		other := owned(kindContainer, "other")
		other.labels[brand.WorktreeLabel(namespace)] = "wt-2"
		partial := fakeResource{kind: kindVolume, id: "partial", labels: map[string]string{brand.ManagedLabel(namespace): "true"}}
		var failure recordedFailure
		requireNoOwnedResources(ctx, &failure, fakeDaemon{resources: []fakeResource{other, partial}}, filters...)
		if len(failure.messages) != 0 {
			t.Fatalf("failures = %q, want none", failure.messages)
		}
	})

	t.Run("a daemon that cannot answer fails it, rather than passing on nothing", func(t *testing.T) {
		var failure recordedFailure
		requireNoOwnedResources(ctx, &failure, fakeDaemon{err: errors.New("Cannot connect to the Docker daemon")}, filters...)
		if len(failure.messages) != 1 || !strings.Contains(failure.messages[0], "Cannot connect to the Docker daemon") {
			t.Fatalf("failures = %q, want one carrying the daemon's error", failure.messages)
		}
	})

	t.Run("no filters fails it", func(t *testing.T) {
		var failure recordedFailure
		requireNoOwnedResources(ctx, &failure, fakeDaemon{})
		if len(failure.messages) != 1 {
			t.Fatalf("failures = %q, want one", failure.messages)
		}
	})
}
