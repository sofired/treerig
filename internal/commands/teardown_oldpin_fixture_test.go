package commands_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/run"
)

// oldPinReleases are the tags whose recorded answers are the 0.1.x path's
// fixture (testdata/oldpin, its README).
var oldPinReleases = []string{"v0.1.0", "v0.1.0-rc.3"}

// recordedAnswer is what the recorded release's binary answered to a command
// (its directory name under testdata/oldpin/<tag>), as a probe's result.
func recordedAnswer(t *testing.T, tag, command string) run.Result {
	t.Helper()
	dir := filepath.Join("testdata", "oldpin", tag, command)
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	code, err := strconv.Atoi(strings.TrimSpace(read("exit")))
	if err != nil {
		t.Fatalf("%s/exit: %v", dir, err)
	}
	return run.Result{ExitCode: code, Stdout: read("stdout"), Stderr: read("stderr")}
}

// recordedRelease is a field of testdata/oldpin/<tag>/release.txt.
func recordedRelease(t *testing.T, tag, field string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "oldpin", tag, "release.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, field+" "); ok {
			return value
		}
	}
	t.Fatalf("%s: no %q line", tag, field)
	return ""
}

// The recorded answers of v0.1.0 and v0.1.0-rc.3 are what the probe's third
// row says (a clean exit 1, nothing on stdout), and the gate takes the 0.1.x
// path on them: `worktree remove`, not `teardown run`. It drives an
// unregistered target (probe classification and argv shape); the registered
// path is TestTeardownGateOldPin's.
func TestOldPinFixtures(t *testing.T) {
	for _, tag := range oldPinReleases {
		t.Run(tag, func(t *testing.T) {
			contract := recordedAnswer(t, tag, "contract")
			if contract.ExitCode != 1 || contract.Stdout != "" || !strings.Contains(contract.Stderr, "unknown flag: --contract") {
				t.Fatalf("`teardown run --contract` = %+v, want exit 1, no stdout and an unknown flag", contract)
			}
			if version := recordedAnswer(t, tag, "version"); version.ExitCode != 0 || version.Stdout != strings.TrimPrefix(tag, "v")+"\n" || version.Stderr != "" {
				t.Fatalf("--version = %+v, want %q", version, strings.TrimPrefix(tag, "v")+"\n")
			}
			if help := recordedAnswer(t, tag, "help"); help.ExitCode != 0 || !strings.HasPrefix(help.Stdout, "Give every Git worktree a durable identity") || !strings.Contains(help.Stdout, "teardown    pin and check the trusted treerig build") || help.Stderr != "" {
				t.Fatalf("--help = %+v", help)
			}
			// Why the gate never asks --help: it answers exit 0 for a command
			// that does not exist.
			if help := recordedAnswer(t, tag, "teardown-run-help"); help.ExitCode != 0 || !strings.Contains(help.Stdout, "treerig teardown [command]") || strings.Contains(help.Stdout, "--contract") {
				t.Fatalf("`teardown run --help` = %+v, want teardown's own help", help)
			}

			// Every flag the gate hands a 0.1.x pin is one its `worktree remove` has.
			remove := recordedAnswer(t, tag, "worktree-remove-help")
			if remove.ExitCode != 0 || !strings.Contains(remove.Stdout, "treerig worktree remove [identifier] [flags]") {
				t.Fatalf("`worktree remove --help` = %+v", remove)
			}
			for _, flag := range []string{"--yes", "--label-namespace", "--config", "--domain"} {
				if !strings.Contains(remove.Stdout, flag) {
					t.Errorf("the gate hands a 0.1.x pin %s, which its `worktree remove --help` does not list", flag)
				}
			}

			f := newGateFixture(t)
			f.releasePin(t, strings.TrimPrefix(tag, "v"), "an old build "+tag)
			f.probe = contract
			err := f.remove(commands.RemoveOptions{Identifier: "nobody", Yes: true})
			if !errors.Is(err, errExecStopped) || len(f.calls) != 1 || len(f.probes) != 1 {
				t.Fatalf("err = %v, exec calls %v, probes %d; want the pin run once", err, f.calls, len(f.probes))
			}
			if got := strings.Join(f.calls[0].argv, " "); got != "trig worktree remove --yes nobody" {
				t.Fatalf("argv = %q, want the 0.1.x form", got)
			}
		})
	}
}

// The archive hashes committed beside the fixtures are real ones, and
// v0.1.0's is the one release-smoke.sh commits (docs/design/teardown.md, "The
// probe"): two copies of a hash are two places to get it wrong, so they are
// compared here.
func TestOldPinReleaseHashes(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", ".github", "scripts", "release-smoke.sh"))
	if err != nil {
		t.Fatal(err)
	}
	committed := regexp.MustCompile(`(?m)^\s*linux_amd64\) echo ([0-9a-f]{64}) ;;$`).FindSubmatch(script)
	version := regexp.MustCompile(`(?m)^old_version=(\S+)$`).FindSubmatch(script)
	if committed == nil || version == nil {
		t.Fatal("release-smoke.sh: no old_sha256 for linux_amd64, or no old_version")
	}
	sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, tag := range oldPinReleases {
		if got := recordedRelease(t, tag, "tag"); got != tag {
			t.Errorf("%s/release.txt names the tag %q", tag, got)
		}
		if got, want := recordedRelease(t, tag, "archive"), "treerig_"+strings.TrimPrefix(tag, "v")+"_linux_amd64.tar.gz"; got != want {
			t.Errorf("%s/release.txt names the archive %q, want %q", tag, got, want)
		}
		if got := recordedRelease(t, tag, "sha256"); !sha.MatchString(got) {
			t.Errorf("%s/release.txt: sha256 %q is not a SHA-256", tag, got)
		}
	}
	if got, want := recordedRelease(t, "v0.1.0", "sha256"), string(committed[1]); got != want {
		t.Errorf("v0.1.0/release.txt commits sha256 %s, release-smoke.sh commits %s", got, want)
	}
	if "v"+string(version[1]) != "v0.1.0" {
		t.Errorf("release-smoke.sh's old_version is %s, but the fixture is v0.1.0's", version[1])
	}
}
