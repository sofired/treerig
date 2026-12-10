package commands

// The gate's probe (#210, docs/design/teardown.md, "The probe"): before it
// execs a pin, the gate runs the stored binary with `teardown run --contract`
// and decides from what it printed and how it ended, and nothing else, which
// form the pin speaks.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/teardown"
	"github.com/sofired/treerig/internal/text"
)

// The probe's bounds: a first run of a fresh binary on macOS can be slow (a
// Gatekeeper scan, among the reasons), so thirty seconds (probeTimeout); its
// answer is one line, so four kilobytes; and a probe that forked is gone after
// the grace.
const (
	probeOutputLimit = 4 * 1024
	probeKillAfter   = 2 * time.Second
)

// probeTimeout is how long the probe is given; SetProbeTimeoutForTest shortens
// it for a test that hangs one.
var probeTimeout = 30 * time.Second

// SetProbeTimeoutForTest overrides how long the gate waits for the probe's
// answer, for a test that needs a probe to time out without waiting out the
// real thirty seconds. Returns a func that restores the previous value;
// callers defer it so an override never leaks into another test.
func SetProbeTimeoutForTest(d time.Duration) (restore func()) {
	previous := probeTimeout
	probeTimeout = d
	return func() { probeTimeout = previous }
}

// probeKind is what the probe's answer means.
type probeKind int

const (
	// probeStable is contract 1: the stable `teardown run` form.
	probeStable probeKind = iota
	// probeNewer is a contract number above the one this build knows.
	probeNewer
	// probeOld is a binary with no `teardown run`: a 0.1.x release.
	probeOld
	// probeTimedOut is a probe that did not answer in time.
	probeTimedOut
	// probeUnrecognised is every other way it can have gone.
	probeUnrecognised
)

// probeOutcome is the decision of classifyProbe.
type probeOutcome struct {
	kind probeKind
	// newer is the contract number of a probeNewer answer.
	newer uint64
	// how says how a probeUnrecognised probe ended, for the refusal.
	how string
}

// probeEnviron is the environment the probe runs in: a named list read from
// environ, not registry.GitEnvironment (which keeps XDG_CONFIG_HOME and some
// GIT_* names and sets GIT_OPTIONAL_LOCKS). PATH, HOME, TMPDIR, LANG, the
// LC_* names but LC_ALL, and TREERIG_HOME and TREERIG_CONTROL_HOME when set,
// so a scratch home stays the probe's home and the probe never falls back to
// the real one; then LC_ALL=C. No GIT_*, XDG_*, LD_*, DYLD_*, GODEBUG or
// GOFLAGS.
func probeEnviron(environ []string) []string {
	var kept []string
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		switch {
		case name == "PATH", name == "HOME", name == "TMPDIR", name == "LANG", name == "TREERIG_HOME", name == "TREERIG_CONTROL_HOME":
			kept = append(kept, entry)
		case strings.HasPrefix(name, "LC_") && name != "LC_ALL":
			kept = append(kept, entry)
		}
	}
	return append(kept, "LC_ALL=C")
}

// probeSpec is the run of `teardown run --contract` through path, the
// verified descriptor's: in the pin store's directory, never a worktree's.
func probeSpec(control layout.Control, environ []string, path string) run.Spec {
	return run.Spec{
		Command: path, Args: []string{"teardown", "run", "--contract"}, Dir: control.TeardownDir,
		Env: probeEnviron(environ), AllowFailure: true, Output: run.Capture,
		Timeout: probeTimeout, OutputLimit: probeOutputLimit, KillAfter: probeKillAfter,
		Label: "teardown probe",
	}
}

// classifyProbe decides what the probe's answer means, by its stdout and how
// it ended. The rows of docs/design/teardown.md's table do not overlap: a
// timeout, a signal and an overflow are each one message whatever was printed,
// and only a clean, non-matching exit 1 is a 0.1.x release.
func classifyProbe(result run.Result) probeOutcome {
	switch {
	case result.TimedOut:
		return probeOutcome{kind: probeTimedOut}
	case result.OutputOverflow:
		return probeOutcome{kind: probeUnrecognised, how: fmt.Sprintf("it printed more than %d KB and was stopped", probeOutputLimit/1024)}
	case result.Signal != 0:
		return probeOutcome{kind: probeUnrecognised, how: "it was ended by " + clierr.SignalName(result.Signal)}
	}
	if result.ExitCode == 0 && result.Stdout == teardown.ContractLine()+"\n" {
		return probeOutcome{kind: probeStable}
	}
	prefix := teardown.ContractName + " "
	first, _, _ := strings.Cut(result.Stdout, "\n")
	if number, ok := strings.CutPrefix(first, prefix); ok {
		if n, valid := contractNumber(number); valid && n > teardown.ContractNumber {
			return probeOutcome{kind: probeNewer, newer: n}
		}
	}
	if result.ExitCode == 1 && !strings.HasPrefix(result.Stdout, prefix) {
		return probeOutcome{kind: probeOld}
	}
	shown := "nothing"
	if first != "" {
		shown = `"` + text.OneLine(text.Printable(first), 60) + `"`
	}
	return probeOutcome{kind: probeUnrecognised, how: fmt.Sprintf("it exited with code %d and printed %s", result.ExitCode, shown)}
}

// contractNumber reads s as a contract number: digits only and no leading
// zero, small enough to hold.
func contractNumber(s string) (uint64, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}
