//go:build integration

package testenv_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/testenv"
)

// hostileSuite is one real-Git, real-treerig suite to run under hostile
// variables: its name, the package its test binary comes from, the -test.run
// pattern that selects it, and the tests that must report a pass, so a pattern
// that matches nothing, or a skip, cannot make the run look clean.
type hostileSuite struct {
	name    string
	pkg     string
	pattern string
	passes  []string
}

// snapshot is every file under dir, by path relative to it, with its mode and
// a hash of its contents.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, file)
		files[rel] = fmt.Sprintf("%s %x", info.Mode(), sha256.Sum256(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestSuitesPassWithHostileVariablesSet runs representative suites of the
// packages that start real Git and a real treerig with the variables a shell
// could have set that change what they do: GIT_DIR, which points Git at a
// repository that is not the test's (here a real bare one, which must come out
// unchanged) and GIT_WORK_TREE with it; GIT_CONFIG_COUNT with
// commit.gpgsign=true, which makes every commit try to sign; TREERIG_HOME and
// TREERIG_CONTROL_HOME, which point a built treerig at a home that is not the
// test's; COMPOSE_FILE and COMPOSE_PROFILES, which change what Compose runs;
// and CDPATH. Each test binary is compiled with testenv.GoEnviron alone, so
// the build sees none of it, and run with testenv.GoEnviron plus the hostile
// variables, so they are in the test process's environment. The suites must
// pass as if they were not: what they start gets a testenv environment, or,
// with none of its own, what testenv.Run left in the process. A suite that
// hands the whole environment to a child fails here; Run itself is proven by
// this package's own TestMain.
func TestSuitesPassWithHostileVariablesSet(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs two test binaries")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	bare := filepath.Join(scratch, "hostile.git")
	initCtx, cancelInit := context.WithTimeout(context.Background(), time.Minute)
	defer cancelInit()
	initBare := exec.CommandContext(initCtx, "git", "init", "--bare", "--initial-branch=main", bare)
	initBare.Env = testenv.GitEnviron()
	if output, err := initBare.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, output)
	}
	bareBefore := snapshot(t, bare)

	hostile := []string{
		"GIT_DIR=" + bare,
		"GIT_WORK_TREE=" + filepath.Join(scratch, "hostile-work-tree"),
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=commit.gpgsign", "GIT_CONFIG_VALUE_0=true",
		"TREERIG_HOME=" + filepath.Join(scratch, "hostile-home"),
		"TREERIG_CONTROL_HOME=" + filepath.Join(scratch, "hostile-control"),
		"COMPOSE_FILE=" + filepath.Join(scratch, "hostile-compose.yaml"),
		"COMPOSE_PROFILES=hostile",
		"CDPATH=" + scratch,
	}
	for _, suite := range []hostileSuite{
		{name: "cli", pkg: "internal/cli", pattern: "^TestStreamsContract$", passes: []string{"--- PASS: TestStreamsContract "}},
		{name: "registry", pkg: "internal/registry", pattern: "WithRealGit$", passes: []string{
			"--- PASS: TestWorktreeRegistryWithRealGit ", "--- PASS: TestWorktreeRegistryEnsureWithRealGit ", "--- PASS: TestMainWorktreeWithRealGit ",
		}},
	} {
		t.Run(suite.name, func(t *testing.T) {
			binary := filepath.Join(t.TempDir(), "suite.test")
			buildCtx, cancelBuild := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancelBuild()
			build := exec.CommandContext(buildCtx, "go", "test", "-c", "-tags", "integration", "-o", binary, "./"+suite.pkg)
			build.Dir = root
			build.Env = testenv.GoEnviron()
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("building the %s tests: %v\n%s", suite.pkg, err, output)
			}
			runCtx, cancelRun := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancelRun()
			run := exec.CommandContext(runCtx, binary, "-test.v", "-test.count=1", "-test.run", suite.pattern)
			run.Dir = filepath.Join(root, suite.pkg)
			run.Env = testenv.GoEnviron(hostile...)
			output, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("the %s tests failed with the hostile variables set: %v\n%s", suite.pkg, err, output)
			}
			for _, want := range suite.passes {
				if !strings.Contains(string(output), want) {
					t.Errorf("the output has no %q:\n%s", want, output)
				}
			}
			if after := snapshot(t, bare); !maps.Equal(after, bareBefore) {
				t.Errorf("the %s tests changed the repository GIT_DIR names:\nbefore %v\nafter  %v", suite.pkg, bareBefore, after)
			}
		})
	}
}
