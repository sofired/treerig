package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/logger"
)

func TestEnvBuilderRouteClientWiring(t *testing.T) {
	console := logger.NewConsole("treerig", io.Discard, io.Discard)
	getenv := func(string) (string, bool) { return "", false }
	build := func(t *testing.T) func(string) (*commands.Env, error) {
		t.Helper()
		return envBuilder("treerig", "treerig up", console, getenv, nil, strings.NewReader(""), io.Discard, nil, []string{"treerig", "up"}, nil, nil, nil, "")
	}

	t.Run("Main leaves the route client nil, so no in-process test waits on a router", func(t *testing.T) {
		previous := routeClient
		routeClient = nil
		t.Cleanup(func() { routeClient = previous })
		env, err := build(t)("")
		if err != nil || env.RouteClient != nil {
			t.Fatalf("RouteClient = %v, %v", env.RouteClient, err)
		}
	})

	t.Run("MainProcess's client reaches the Env", func(t *testing.T) {
		previous := routeClient
		routeClient = newRouteClient()
		t.Cleanup(func() { routeClient = previous })
		env, err := build(t)("")
		if err != nil || env.RouteClient == nil {
			t.Fatalf("RouteClient = %v, %v", env.RouteClient, err)
		}
	})
}
