//go:build integration

package cli_test

// Docker's side of ownedresources_test.go: the inventory read from the real
// daemon, and the sweep that removes what a test started, by label.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/sofired/treerig/internal/backend"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/router"
)

// sweepTimeout bounds one sweep, and one inventory question.
const sweepTimeout = 2 * time.Minute

// dockerLister is the resourceLister that asks the Docker daemon.
type dockerLister struct{}

// List is resourceLister's: `docker ps -a`, `volume ls` or `network ls`,
// filtered by label.
func (dockerLister) List(ctx context.Context, kind resourceKind, filters []string) ([]string, error) {
	if len(filters) == 0 {
		return nil, fmt.Errorf("listing %ss needs at least one label filter", kind)
	}
	var args []string
	switch kind {
	case kindContainer:
		args = []string{"ps", "-aq"}
	case kindVolume:
		args = []string{"volume", "ls", "-q"}
	case kindNetwork:
		args = []string{"network", "ls", "-q"}
	default:
		return nil, fmt.Errorf("no listing for %s", kind)
	}
	for _, filter := range filters {
		args = append(args, "--filter", "label="+filter)
	}
	output, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}
	return strings.Fields(string(output)), nil
}

// remove force-removes the resources ids of kind.
func (dockerLister) remove(ctx context.Context, kind resourceKind, ids []string) error {
	var args []string
	switch kind {
	case kindContainer:
		args = []string{"rm", "--force"}
	case kindVolume:
		args = []string{"volume", "rm", "--force"}
	case kindNetwork:
		args = []string{"network", "rm"}
	default:
		return fmt.Errorf("no removal for %s", kind)
	}
	if output, err := exec.CommandContext(ctx, "docker", append(args, ids...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

// composeProjects are the Compose projects the containers ids belong to.
func (dockerLister) composeProjects(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := append([]string{"inspect", "--format", `{{ index .Config.Labels "` + backend.ComposeProjectLabel + `" }}`}, ids...)
	output, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("docker inspect %s: %w", strings.Join(ids, " "), err)
	}
	projects := strings.Fields(string(output))
	slices.Sort(projects)
	return slices.Compact(projects), nil
}

// sweepOwned removes, by label and never by name, what a test started: every
// resource of each label namespace (their managed label), and every container
// of each router home (router.RouterHomeLabel, the treerig root a test gave
// its router), then the networks and volumes of the Compose projects those
// router containers belonged to. A Compose project is swept only on that
// proof, never because of its name, so a router that was not this test's own
// is left alone. Containers go first, so the networks and volumes are free.
// It reports every failure rather than stopping at the first.
func sweepOwned(lister dockerLister, namespaces, routerHomes []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	var failures []error
	var containers [][]string
	for _, namespace := range namespaces {
		containers = append(containers, []string{brand.ManagedLabel(namespace)})
	}
	var routerContainers []string
	for _, home := range routerHomes {
		if home == "" {
			continue
		}
		filters := []string{router.RouterHomeLabel + "=" + home}
		ids, err := lister.List(ctx, kindContainer, filters)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		routerContainers = append(routerContainers, ids...)
		containers = append(containers, filters)
	}
	projects, err := lister.composeProjects(ctx, routerContainers)
	if err != nil {
		failures = append(failures, err)
	}

	selections := containers
	for _, project := range projects {
		selections = append(selections, []string{backend.ComposeProjectLabel + "=" + project})
	}
	for _, kind := range ownedKinds {
		for i, filters := range selections {
			// The router's projects own networks and volumes, not more
			// containers than the router-home selection already took.
			if kind == kindContainer && i >= len(containers) {
				continue
			}
			ids, err := lister.List(ctx, kind, filters)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			if len(ids) == 0 {
				continue
			}
			if err := lister.remove(ctx, kind, ids); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}
