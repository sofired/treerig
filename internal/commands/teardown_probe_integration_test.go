//go:build integration

package commands_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sofired/treerig/internal/binstore"
	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/registry/registrytest"
	"github.com/sofired/treerig/internal/run/osrun"
	"github.com/sofired/treerig/internal/testenv"
)

// hangStub is a program that records its pid and then never answers.
const hangStub = `package main

import (
	"fmt"
	"os"
	"time"
)

var pidFile string

func main() {
	_ = os.WriteFile(pidFile, []byte(fmt.Sprint(os.Getpid())), 0o600)
	// A minute, then it leaves by itself: the test checks the probe killed it
	// long before, and nothing is killed later by a pid that may be reused.
	for i := 0; i < 60; i++ {
		time.Sleep(time.Second)
	}
}
`

// A probe that never answers is refused when its timeout is up, and the
// process is gone by then: a real process through the real runner, which a
// fake cannot show. The timeout is shortened for the test
// (commands.SetProbeTimeoutForTest) so that it takes about a second.
func TestTeardownProbeTimesOut(t *testing.T) {
	scratch := registrytest.TempDir(t)
	pidFile := filepath.Join(scratch, "stub.pid")
	source := filepath.Join(scratch, "main.go")
	if err := os.WriteFile(source, []byte(hangStub), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(scratch, "stub")
	// Quoted for the linker's flag parser, so a space in TMPDIR stays in the path.
	build := exec.Command("go", "build", "-ldflags", "-X 'main.pidFile="+pidFile+"'", "-o", stub, source)
	build.Dir = scratch
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v\n%s", err, output)
	}

	f := newGateFixture(t)
	// The stand-in is built for this machine, so the pin must expect this
	// machine's executable format, not the fixture's linux_amd64.
	f.env.OS, f.env.Arch = runtime.GOOS, runtime.GOARCH
	content, err := os.ReadFile(stub)
	if err != nil {
		t.Fatal(err)
	}
	options := f.pinOptions()
	options.File, options.SHA256 = stub, binstore.Hash(content)
	if err := f.pin(options); err != nil {
		t.Fatal(err)
	}
	f.env.Runner = osrun.NewWithEnviron(testenv.Environ())
	defer commands.SetProbeTimeoutForTest(time.Second)()

	start := time.Now()
	err = f.remove(commands.RemoveOptions{Yes: true})
	want := "Refusing to remove this worktree: the pinned teardown binary " + f.stored(binstore.Hash(content)) +
		" did not answer `teardown run --contract` within 1 seconds, so treerig cannot tell which removal contract it speaks. Nothing was removed, and it is safe to run this again. If it keeps happening, pin it again with " +
		"`treerig teardown pin --file " + stub + " --sha256 " + binstore.Hash(content) + " --release my-build`."
	wantRefusal(t, err, want)
	if elapsed := time.Since(start); elapsed < time.Second || elapsed > 20*time.Second {
		t.Errorf("refused after %s, want about the shortened timeout", elapsed)
	}
	if len(f.calls) != 0 {
		t.Errorf("exec calls %v; a timed-out probe is never followed by an exec", f.calls)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the stand-in never ran: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the probe (pid %d) is still running", pid)
		}
	}
}
