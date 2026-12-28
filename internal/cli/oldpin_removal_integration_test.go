//go:build integration

package cli_test

// A real 0.1.x pin removes a real worktree. The build under test brings up a
// linked worktree against a real Docker daemon, pins the real v0.1.0 binary,
// and `remove` hands it `worktree remove <uuid>`, run from the repository's
// main worktree with --config (docs/design/teardown.md, "The 0.1.x
// fallback"). Nothing stands in for the old release or for Docker, so what the
// old release leaves in the daemon is what the test sees.
//
// It is not meant to run on a developer's machine: it runs only in go.yml's
// docker-old-pin job, under GitHub Actions (oldPinGate), because the shared
// router is one Compose project per Docker daemon and could not sit beside a
// developer's own. The router it starts, and everything the worktree owned, is
// swept by label when the test ends and again by a last step of that job, since
// a timeout panic skips t.Cleanup.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/backend"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

// oldPinCompose is a Compose project of one service, with a volume. Compose
// adds the default network.
const oldPinCompose = `services:
  api:
    image: busybox:1.37.0
    init: true
    command: ["sh", "-c", "mkdir -p /www && echo 'hello from api' > /www/index.html && exec httpd -f -p 8080 -h /www"]
    expose: ["8080"]
    volumes: ["data:/data"]
volumes:
  data: {}
`

// oldPinConfig is the worktree's treerig.toml. Its label namespace is the
// test's own, so every resource it owns can be found, and swept, by it.
const oldPinConfig = `[project]
name = "oldpin"
domain = "oldpin.localhost"
label-namespace = "` + oldPinNamespace + `"
[compose]
file = "compose.yaml"
[service.api]
`

// oldPinPortRange is the loopback port range of the test's own treerig root,
// apart from the ranges of the other suites.
const oldPinPortRange = "30500-30599"

// oldPinGitOutput is what git prints for args in dir, with the developer's own
// configuration left out as gitRun does.
func oldPinGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("git %v: %v\n%s", args, err, exit.Stderr)
		}
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(output))
}

// failed describes a run of the CLI that was expected to succeed.
func (i invocation) failed(command string) string {
	return fmt.Sprintf("%s failed: exit %d\nstderr:\n%s\nstdout:\n%s", command, i.Code, i.Stderr, i.Stdout)
}

// oldPinScratchRoot is the directory everything of the test lives in, outside
// every git work tree: a directory named for the test under the one the job
// names in TREERIG_TEST_V010_ROOT, whose treerig-home its last step sweeps by,
// or else a temporary one. Each test has its own, so what one leaves behind
// cannot break another. It is removed after the test's own sweep.
func oldPinScratchRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv(oldPinRootEnv)
	if root == "" {
		return registrytest.TempDir(t)
	}
	root = filepath.Join(root, t.Name())
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	// Registered before the sweep, so it runs after it.
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Logf("removing %s: %v", root, err)
		}
	})
	return root
}

// requireOldPinRelease applies oldPinGate (a skip, or a failure, ends the
// test) and checks what the gate promises: the v0.1.0 binary is an executable
// file and Docker answers. It returns the binary's path.
func requireOldPinRelease(t *testing.T) string {
	t.Helper()
	gate := oldPinGate(os.Getenv)
	if gate.skip != "" {
		t.Skip(gate.skip)
	}
	if gate.fail != "" {
		t.Fatal(gate.fail)
	}
	old := gate.binary
	if info, err := os.Stat(old); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("%s=%s is not an executable file (%v)", oldPinBinaryEnv, old, err)
	}
	infoCtx, cancelInfo := context.WithTimeout(context.Background(), 30*time.Second)
	output, err := exec.CommandContext(infoCtx, "docker", "info").CombinedOutput()
	cancelInfo()
	if err != nil {
		t.Fatalf("Docker is required by %s=1 and does not answer: %v\n%s", oldPinRequiredEnv, err, output)
	}
	return old
}

// oldPinSettings writes the treerig root's settings.toml: the router's port
// and the loopback port range of the test.
func oldPinSettings(t *testing.T, treerigHome string, routerPort int, portRange string) {
	t.Helper()
	if err := os.MkdirAll(treerigHome, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := fmt.Sprintf("[router]\nport = %d\n\n[ports]\nrange = %q\n", routerPort, portRange)
	if err := os.WriteFile(layout.SettingsPathFrom(treerigHome), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
}

// oldPinRepository makes the repository at mainDir, with config as its
// treerig.toml and oldPinCompose as its compose.yaml, committed on main.
func oldPinRepository(t *testing.T, mainDir, config string) {
	t.Helper()
	if err := os.MkdirAll(mainDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{"treerig.toml": config, "compose.yaml": oldPinCompose} {
		if err := os.WriteFile(filepath.Join(mainDir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, mainDir, "init", "--initial-branch=main", ".")
	gitRun(t, mainDir, "add", "treerig.toml", "compose.yaml")
	gitRun(t, mainDir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-m", "initial")
}

// oldPinEnvironment is the environment every run of the test gets: its own
// treerig root, control home and HOME, and the Docker variables of the
// process, so that a run reaches the daemon the test checked.
func oldPinEnvironment(treerigHome, controlHome, home string) map[string]string {
	env := map[string]string{"TREERIG_HOME": treerigHome, "TREERIG_CONTROL_HOME": controlHome, "HOME": home}
	for _, name := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG"} {
		if value, ok := os.LookupEnv(name); ok {
			env[name] = value
		}
	}
	return env
}

func TestRealV010PinRemovesARealWorktree(t *testing.T) {
	old := requireOldPinRelease(t)
	built := buildBinary(t)

	// Everything the test touches is under one scratch directory outside every
	// git work tree: a treerig root and a control home of their own, and a
	// repository whose linked worktree is the one brought up, as a user's
	// usually is.
	root := oldPinScratchRoot(t)
	treerigHome, controlHome, mainDir, linkedDir, home := filepath.Join(root, "treerig-home"), filepath.Join(root, "control-home"), filepath.Join(root, "repo"), filepath.Join(root, "repo-login"), filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPinSettings(t, treerigHome, freePorts(t, 1)[0], oldPinPortRange)
	oldPinRepository(t, mainDir, oldPinConfig)
	gitRun(t, mainDir, "worktree", "add", "-b", "feature/login", linkedDir)

	// Registered before anything is started, so a failure at any point, or a
	// Fatal, still sweeps.
	lister := dockerLister{}
	t.Cleanup(func() {
		if err := sweepOwned(lister, []string{oldPinNamespace}, []string{treerigHome}); err != nil {
			t.Errorf("sweeping what the test started: %v", err)
		}
	})

	env := oldPinEnvironment(treerigHome, controlHome, home)
	run := func(binary string, args ...string) invocation {
		t.Helper()
		return runTreerig(t, binary, linkedDir, args, treerigOptions{env: env, timeout: 5 * time.Minute})
	}

	if pinned := run(built, "teardown", "pin", "--file", old, "--sha256", fileSHA256(t, old), "--release", "0.1.0", "--yes"); pinned.Code != 0 {
		t.Fatal(pinned.failed("teardown pin"))
	}
	if up := run(built, "up"); up.Code != 0 {
		t.Fatal(up.failed("up"))
	}

	// The markers of a linked worktree: its own in its git directory, the
	// repository's in the common one.
	gitDir := oldPinGitOutput(t, linkedDir, "rev-parse", "--path-format=absolute", "--git-dir")
	commonDir := oldPinGitOutput(t, linkedDir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	repositoryID := registrytest.ReadIdentityMarker(t, filepath.Join(commonDir, brand.MarkerDir, "repository-id"))
	worktreeID := registrytest.ReadIdentityMarker(t, filepath.Join(gitDir, brand.MarkerDir, "worktree-id"))
	ownership := ownershipFilters(oldPinNamespace, repositoryID, worktreeID)
	project := []string{backend.ComposeProjectLabel + "=" + layout.ComposeProjectName(repositoryID, worktreeID)}
	registration := filepath.Join(registry.RegistryDirectory(controlHome, repositoryID), worktreeID+".json")

	// Before the removal the worktree owns one of each, so that none left
	// afterwards means something.
	ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancel()
	before, err := ownedResources(ctx, lister, ownership)
	if err != nil {
		t.Fatal(err)
	}
	held := map[resourceKind]bool{}
	for _, resource := range before {
		held[resource.kind] = true
	}
	for _, kind := range ownedKinds {
		if !held[kind] {
			t.Fatalf("after up the worktree owns no %s (it owns %v); a removal could not be told from nothing to remove", kind, before)
		}
	}
	if _, err := os.Stat(registration); err != nil {
		t.Fatalf("after up: %v", err)
	}

	// The host `list` gives the worktree, to look for it afterwards.
	listed := run(built, "list", "--json")
	if listed.Code != 0 {
		t.Fatal(listed.failed("list --json"))
	}
	var document struct {
		Entries []struct {
			WorktreeID string `json:"worktreeId"`
			Host       string `json:"host"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(listed.Stdout), &document); err != nil {
		t.Fatalf("list --json: %v\n%s", err, listed.Stdout)
	}
	host := ""
	for _, entry := range document.Entries {
		if entry.WorktreeID == worktreeID {
			host = entry.Host
		}
	}
	if host == "" {
		t.Fatalf("list --json has no entry for worktree %s:\n%s", worktreeID, listed.Stdout)
	}

	removed := run(built, "remove", "--yes")
	if removed.Code != 0 {
		t.Fatal(removed.failed("remove --yes"))
	}
	if !strings.Contains(removed.Stderr, "(release 0.1.0)") {
		t.Errorf("remove did not say it ran the pinned release 0.1.0:\n%s", removed.Stderr)
	}

	// A fresh deadline: the removal itself may have used up the first one.
	checkCtx, cancelCheck := context.WithTimeout(context.Background(), sweepTimeout)
	defer cancelCheck()
	requireNoOwnedResources(checkCtx, t, lister, ownership...)
	requireNoOwnedResources(checkCtx, t, lister, project...)
	switch _, err := os.Lstat(registration); {
	case err == nil:
		t.Errorf("registration %s still exists; want it gone", registration)
	case !errors.Is(err, fs.ErrNotExist):
		t.Errorf("registration %s: %v", registration, err)
	}

	// A `.removing` marker may remain; it is harmless (docs/design/state.md),
	// provided nothing names the worktree any more.
	after := run(built, "list", "--all", "--json")
	switch {
	case after.Code != 0:
		t.Error(after.failed("list --all --json"))
	case strings.Contains(after.Stdout, worktreeID) || strings.Contains(after.Stdout, host):
		t.Errorf("list --all --json still names the removed worktree %s (%s):\n%s", worktreeID, host, after.Stdout)
	}
	// doctor exits non-zero for findings unrelated to this worktree, so its
	// exit status is not checked; its output must be a JSON document.
	doctor := run(built, "doctor", "--json")
	switch {
	case !json.Valid([]byte(doctor.Stdout)):
		t.Errorf("doctor --json (exit %d) printed no JSON document\nstderr:\n%s\nstdout:\n%s", doctor.Code, doctor.Stderr, doctor.Stdout)
	case strings.Contains(doctor.Stdout, worktreeID):
		t.Errorf("doctor --json names the removed worktree %s:\n%s", worktreeID, doctor.Stdout)
	}
}
