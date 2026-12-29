package testenv

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// stripFamilies are variables of every family Run strips, set before Run
// does, so a test can show that Run itself, and not only scrub, removes them.
var stripFamilies = map[string]string{
	"GIT_DIR": "/nonexistent/hostile.git", "TREERIG_HOME": "/nonexistent/hostile-home", "COMPOSE_FILE": "/nonexistent/compose.yaml",
}

// keptByRun is a switch Run must leave in place.
const keptByRun = "TREERIG_TEST_TESTENV_KEPT"

// TestMain sets variables Run strips and one it keeps, then runs the tests
// through Run: TestRunStripsBeforeTheTestsStart fails if Run is a bare m.Run.
func TestMain(m *testing.M) {
	for name, value := range stripFamilies {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := os.Setenv(keptByRun, "1"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(Run(m))
}

func TestRunStripsBeforeTheTestsStart(t *testing.T) {
	for name := range stripFamilies {
		if value, ok := os.LookupEnv(name); ok {
			t.Errorf("%s=%s was still set when the tests started", name, value)
		}
	}
	if _, ok := os.LookupEnv(keptByRun); !ok {
		t.Errorf("%s was removed by Run", keptByRun)
	}
}

// daemonNames are every variable DockerEnviron passes on beyond Environ's, and
// ciSwitches the variables the tests and the CI jobs read by name.
var (
	daemonNames = []string{
		"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DOCKER_API_VERSION", "SSH_AUTH_SOCK",
	}
	ciSwitches = []string{
		"TREERIG_TEST_REQUIRE_DOCKER", "TREERIG_TEST_SKIP_DOCKER", "TREERIG_TEST_V010_REQUIRED", "TREERIG_TEST_V010_BINARY",
		"TREERIG_TEST_V010_ROOT", "TREERIG_SNAPSHOT_DIST", "TREERIG_SNAPSHOT_VERSION", "TREERIG_REQUIRE_COSIGN",
	}
	goNames = []string{"GOFLAGS", "GOWORK", "GODEBUG", "HTTPS_PROXY", "SDKROOT", "DEVELOPER_DIR", "CGO_ENABLED"}
)

// hostile sets, for the test, variables of every family the package guards
// against, plus ones it passes on, so a case can tell the two apart.
func hostile(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{
		"GIT_DIR": "/nonexistent/hostile.git", "GIT_WORK_TREE": "/nonexistent/hostile", "GIT_EXEC_PATH": "/nonexistent/git-core",
		"GIT_TEMPLATE_DIR": "/nonexistent/templates", "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "commit.gpgsign",
		"GIT_CONFIG_VALUE_0": "true", "GIT_CONFIG_PARAMETERS": "'commit.gpgsign=true'", "GIT_AUTHOR_NAME": "hostile",
		"TREERIG_HOME": "/nonexistent/hostile-home", "TREERIG_CONTROL_HOME": "/nonexistent/hostile-control", "CDPATH": "/nonexistent",
		"COMPOSE_PROJECT_NAME": "hostile", "COMPOSE_FILE": "/nonexistent/compose.yaml", "DOCKER_BUILDKIT": "0",
		"LC_MESSAGES": "C", "HOME": "/nonexistent/home",
	} {
		t.Setenv(name, value)
	}
	for _, name := range slices.Concat(daemonNames, ciSwitches, goNames) {
		t.Setenv(name, "from-the-shell")
	}
}

// restoreAmbient re-sets, with t.Setenv, every variable in the process that
// Run strips, so that a test which calls scrub puts the process back as it
// found it when the test ends.
func restoreAmbient(t *testing.T) {
	t.Helper()
	for _, entry := range os.Environ() {
		if name, value, _ := strings.Cut(entry, "="); stripped(name) {
			t.Setenv(name, value)
		}
	}
}

// names are the variable names of environ.
func names(environ []string) []string {
	var found []string
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		found = append(found, name)
	}
	return found
}

// wantNames fails t for each of want that got lacks, and for each of banned
// that it has.
func wantNames(t *testing.T, what string, got, want, banned []string) {
	t.Helper()
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Errorf("%s lacks %s: %v", what, name, got)
		}
	}
	for _, name := range banned {
		if slices.Contains(got, name) {
			t.Errorf("%s passes %s", what, name)
		}
	}
}

func TestEnvironKeepsOnlyTheAllowList(t *testing.T) {
	hostile(t)
	got := names(Environ())
	for _, name := range got {
		if !base.has(name) {
			t.Errorf("Environ() passes %s, which is not on the allow-list", name)
		}
	}
	wantNames(t, "Environ()", got, []string{"PATH", "HOME", "LC_MESSAGES"}, slices.Concat(daemonNames, goNames, []string{
		"GIT_DIR", "GIT_CONFIG_COUNT", "GIT_AUTHOR_NAME", "TREERIG_HOME", "TREERIG_TEST_SKIP_DOCKER", "CDPATH", "COMPOSE_PROJECT_NAME",
	}))
}

func TestEnvironExtraReplacesAndIsLast(t *testing.T) {
	hostile(t)
	got := Environ("HOME=/scratch", "TREERIG_HOME=/scratch/treerig", "HOME_LIKE=1", "HOME_LIKE=2")
	if n := strings.Count(strings.Join(got, "\n")+"\n", "\nHOME="); n != 1 {
		t.Errorf("HOME appears %d times in %v, want once", n, got)
	}
	if want := []string{"HOME=/scratch", "TREERIG_HOME=/scratch/treerig", "HOME_LIKE=2"}; !slices.Equal(got[len(got)-3:], want) {
		t.Errorf("the last entries are %v, want %v", got[len(got)-3:], want)
	}
}

func TestDockerEnvironPassesTheDaemonNamesAndNothingElse(t *testing.T) {
	hostile(t)
	wantNames(t, "DockerEnviron()", names(DockerEnviron()), daemonNames,
		[]string{"DOCKER_BUILDKIT", "COMPOSE_PROJECT_NAME", "COMPOSE_FILE", "GOFLAGS", "GIT_DIR", "TREERIG_HOME"})
}

func TestGoEnvironPassesTheGoCommandsNamesAndNothingElse(t *testing.T) {
	hostile(t)
	wantNames(t, "GoEnviron()", names(GoEnviron()), goNames, slices.Concat(daemonNames, []string{"GIT_DIR", "TREERIG_HOME", "COMPOSE_FILE"}))
}

func TestGitEnvironTurnsTheDevelopersConfigurationOff(t *testing.T) {
	hostile(t)
	got := GitEnviron("GIT_AUTHOR_NAME=Tests", "GIT_CONFIG_NOSYSTEM=0")
	for _, want := range []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=Tests", "GIT_CONFIG_NOSYSTEM=0"} {
		if !slices.Contains(got, want) {
			t.Errorf("GitEnviron() lacks %s: %v", want, got)
		}
	}
	wantNames(t, "GitEnviron()", names(got), nil, []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_EXEC_PATH", "GIT_TEMPLATE_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_PARAMETERS", "TREERIG_HOME",
	})
	if slices.Contains(got, "GIT_CONFIG_NOSYSTEM=1") {
		t.Errorf("an extra entry did not replace GIT_CONFIG_NOSYSTEM: %v", got)
	}
}

func TestScrubRemovesWhatChangesAChildAndKeepsTheSwitches(t *testing.T) {
	restoreAmbient(t)
	hostile(t)
	if err := scrub(); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_EXEC_PATH", "GIT_TEMPLATE_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0",
		"GIT_CONFIG_PARAMETERS", "TREERIG_HOME", "TREERIG_CONTROL_HOME", "CDPATH", "COMPOSE_PROJECT_NAME", "COMPOSE_FILE", "DOCKER_BUILDKIT",
	} {
		if value, ok := os.LookupEnv(gone); ok {
			t.Errorf("%s=%s survived the scrub", gone, value)
		}
	}
	for _, name := range slices.Concat([]string{"PATH", "HOME", "GIT_AUTHOR_NAME", "GOFLAGS"}, daemonNames, ciSwitches) {
		if _, ok := os.LookupEnv(name); !ok {
			t.Errorf("%s was removed by the scrub", name)
		}
	}
}
