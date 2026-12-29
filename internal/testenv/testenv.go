// Package testenv builds the environment a test hands to the processes it
// starts, and strips from the test process what its own children could
// inherit, so that what a developer or a CI runner has set in the shell that
// ran `go test` cannot change what a test does.
//
// A child that inherits the whole environment inherits a hook's GIT_DIR, which
// points Git at another repository; GIT_CONFIG_COUNT and its entries, which can
// switch on commit.gpgsign; a real TREERIG_HOME, which points a built treerig
// at the machine's own worktrees; COMPOSE_FILE, which changes what Compose
// runs; and CDPATH, which makes `cd` print. So a test builds a child's
// environment from an allow-list here ([Environ], [DockerEnviron],
// [GitEnviron], [GoEnviron]) and adds what it needs.
//
// A process started with no environment of its own inherits the test
// process's. [Run], the last line of a TestMain, makes that safe: it unsets the
// names in scrubbed, except the CI switches and the daemon's location. A
// helper process dispatches in an init function, before Run, because its own
// variables are TREERIG_* and Run would strip them.
//
// registry.GitEnvironment, the filter treerig runs Git with, is not reused:
// tests feed that filter hostile values, and the helper that isolates them must
// not depend on the code under test.
package testenv

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// nameSet is a set of variable names, given exactly or by prefix.
type nameSet struct {
	names    []string
	prefixes []string
}

// has reports whether the variable called name is in the set.
func (s nameSet) has(name string) bool {
	for _, member := range s.names {
		if name == member {
			return true
		}
	}
	for _, prefix := range s.prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// plus is the set with the members of more added.
func (s nameSet) plus(more nameSet) nameSet {
	return nameSet{
		names:    append(append([]string(nil), s.names...), more.names...),
		prefixes: append(append([]string(nil), s.prefixes...), more.prefixes...),
	}
}

// base is what any child needs to find its programs and its files and to
// speak the user's language: PATH, HOME, TMPDIR and the locale.
var base = nameSet{
	names:    []string{"PATH", "HOME", "TMPDIR", "LANG", "LANGUAGE"},
	prefixes: []string{"LC_"},
}

// daemon is which Docker daemon the Docker CLI talks to and how it reaches it
// (SSH_AUTH_SOCK, for an ssh:// daemon). It says nothing about what the CLI
// does: COMPOSE_* and the rest of DOCKER_* change that, and a test sets them
// itself.
var daemon = nameSet{
	names: []string{
		"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY", "DOCKER_API_VERSION",
		"SSH_AUTH_SOCK",
	},
}

// goTool is what the go command needs to build the way the test run does: its
// toolchain, caches and proxies, the cgo switch, the C compiler and, on macOS,
// the SDK.
var goTool = nameSet{
	names: []string{
		"GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOENV", "GOFLAGS", "GOTOOLCHAIN", "GOEXPERIMENT", "GOWORK", "GOTMPDIR",
		"GODEBUG", "GOAMD64", "GOPROXY", "GOSUMDB", "GONOPROXY", "GONOSUMDB", "GOPRIVATE", "GOINSECURE", "GOVCS",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"CC", "CXX", "PKG_CONFIG", "SDKROOT", "DEVELOPER_DIR", "XDG_CACHE_HOME",
	},
	prefixes: []string{"CGO_"},
}

// dockerList and goList are the allow-lists of DockerEnviron and GoEnviron.
var (
	dockerList = base.plus(daemon)
	goList     = base.plus(goTool)
)

// Environ is the environment for a process a test starts: the allow-listed
// variables of this process's environment (PATH, HOME, TMPDIR and the locale)
// and then extra, KEY=VALUE entries that replace a variable of the same name.
// A later entry of extra replaces an earlier one. A nil extra is just the
// allow-list. The slice is the caller's to change.
func Environ(extra ...string) []string {
	return build(base, extra)
}

// DockerEnviron is Environ with the daemon's location (daemon), for a process
// that talks to a real daemon: docker, docker compose, or a treerig that runs
// them. CI's docker-compose-2-24 job finds its Compose plugin through
// DOCKER_CONFIG, so that one must stay.
func DockerEnviron(extra ...string) []string {
	return build(dockerList, extra)
}

// GitEnviron is Environ for a process that runs git, with the developer's own
// global and system Git configuration turned off (GIT_CONFIG_GLOBAL and
// GIT_CONFIG_SYSTEM at /dev/null, GIT_CONFIG_NOSYSTEM=1) and Git's prompt too
// (GIT_TERMINAL_PROMPT=0), so a commit.gpgsign or a credential helper in the
// developer's files cannot change what a test's git does. extra still sets
// what the test's git needs, an author or a committer, say.
func GitEnviron(extra ...string) []string {
	isolated := []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	return build(base, append(isolated, extra...))
}

// GoEnviron is Environ with the variables the go command reads (GOROOT,
// GOCACHE, GOFLAGS, CGO_ENABLED, CC, the proxies and the like), for a process
// that builds or tests Go code, so it builds as this run does.
func GoEnviron(extra ...string) []string {
	return build(goList, extra)
}

// build is the entries of this process's environment that list has, followed
// by extra, with an entry of extra standing in for one of the same name,
// whether that is a variable of this process or an earlier entry of extra.
func build(list nameSet, extra []string) []string {
	last := make(map[string]int, len(extra))
	for i, entry := range extra {
		name, _, _ := strings.Cut(entry, "=")
		last[name] = i
	}
	environ := make([]string, 0, len(extra)+8)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := last[name]; list.has(name) && !replaced {
			environ = append(environ, entry)
		}
	}
	for i, entry := range extra {
		if name, _, _ := strings.Cut(entry, "="); last[name] == i {
			environ = append(environ, entry)
		}
	}
	return environ
}

// scrubbed are the names Run removes from the test process's own environment,
// except the ones switches and daemon keep. The GIT_* names are the ones that
// say which repository Git works in, where its own files are, or how it is
// configured; GIT_CONFIG* covers GIT_CONFIG_GLOBAL, GIT_CONFIG_SYSTEM,
// GIT_CONFIG_NOSYSTEM and GIT_CONFIG_COUNT with its KEY and VALUE entries, and
// GIT_CONFIG_PARAMETERS, which `git -c` leaves for a hook.
var scrubbed = nameSet{
	names: []string{
		"CDPATH",
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_IMPLICIT_WORK_TREE",
		"GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM", "GIT_QUARANTINE_PATH",
		"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
		"GIT_EXEC_PATH", "GIT_TEMPLATE_DIR",
	},
	prefixes: []string{"GIT_CONFIG", "TREERIG_", "COMPOSE_", "DOCKER_"},
}

// switches are the TREERIG_* names Run leaves alone, because the tests and the
// CI jobs that run them read them: the switches of the Docker suites and of
// the old-pin test (TREERIG_TEST_*), and the release snapshot's
// (TREERIG_SNAPSHOT_* and TREERIG_REQUIRE_COSIGN). None of them is a setting
// of treerig itself.
var switches = nameSet{
	names:    []string{"TREERIG_REQUIRE_COSIGN"},
	prefixes: []string{"TREERIG_TEST_", "TREERIG_SNAPSHOT_"},
}

// stripped reports whether Run removes the variable called name.
func stripped(name string) bool {
	return scrubbed.has(name) && !switches.has(name) && !daemon.has(name)
}

// Run is a TestMain's last line: os.Exit(testenv.Run(m)). It removes from this
// process's environment what would point Git at another repository, change its
// configuration, point treerig at a real home, change what Compose runs or
// what `cd` prints (the names in scrubbed), then runs the
// package's tests and returns the exit code. A process the test starts with an
// environment of its own is not touched by it; this is for what starts without
// one.
func Run(m *testing.M) int {
	if err := scrub(); err != nil {
		fmt.Fprintln(os.Stderr, "testenv:", err)
		return 1
	}
	return m.Run()
}

// scrub unsets, in this process, every variable Run removes.
func scrub() error {
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !stripped(name) {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("unsetting %s: %w", name, err)
		}
	}
	return nil
}
