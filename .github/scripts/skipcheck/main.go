// Command skipcheck reads `go test -json` output on stdin, prints it as the
// text `go test -v` would, and fails when a test skipped for a reason that is
// not allowed, when nothing passed, or when a required package ran no
// passing ...OnARealDaemon test. It is run with `go run`, by the
// docker-compose-2-21 job in .github/workflows/go.yml, so the job needs no jq
// or python.
//
// A skip's reason is the log lines of that test's own events, not whatever
// was printed before or after its `--- SKIP` line: in -v text a subtest's
// `--- SKIP` line comes before its indented log lines, so pairing by position
// takes the previous test's reason.
//
// usage: go test -json ... | go run .github/scripts/skipcheck/main.go
//
//	-allow   TestName=regexp, repeatable. A skip is accepted only when its test
//	         is TestName, or a subtest of it, and one of that test's own log
//	         lines matches the regexp. A test not named fails whatever it
//	         logged, and so does a named one whose lines match nothing.
//	-require comma-separated package path suffixes, each of which must have a
//	         passing top-level test whose name ends in OnARealDaemon
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// event is one line of `go test -json` output.
type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// key names a test within its package.
type key struct{ pkg, test string }

// reasonLine matches a t.Log, t.Skip or t.Error line: indented, file.go:N: text.
var reasonLine = regexp.MustCompile(`^\s+\S+\.go:\d+: (.*)$`)

// main runs the check and exits 1 when it finds a problem.
func main() {
	var allow allowList
	flag.Var(&allow, "allow", "TestName=regexp: a skip of that test (or a subtest) whose own log lines include a match is allowed; repeatable")
	require := flag.String("require", "", "comma-separated package path suffixes that need a passing OnARealDaemon test")
	flag.Parse()
	if !run(os.Stdin, os.Stdout, os.Stderr, allow, split(*require)) {
		os.Exit(1)
	}
}

// allowEntry is one allowed skip: the test it is for and the log line it
// must have logged.
type allowEntry struct {
	test   string
	reason *regexp.Regexp
}

// allowList is the repeated -allow flag.
type allowList []allowEntry

// String implements flag.Value.
func (a *allowList) String() string { return fmt.Sprint(len(*a)) }

// Set implements flag.Value: it reads one TestName=regexp entry.
func (a *allowList) Set(v string) error {
	name, expr, ok := strings.Cut(v, "=")
	if !ok || name == "" || expr == "" {
		return fmt.Errorf("want TestName=regexp, got %q", v)
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return err
	}
	*a = append(*a, allowEntry{name, re})
	return nil
}

// accepts returns the log line that makes a skip of test allowed, and whether
// there is one. An entry covers its test and that test's subtests.
func (a allowList) accepts(test string, lines []string) (string, bool) {
	for _, e := range a {
		if test != e.test && !strings.HasPrefix(test, e.test+"/") {
			continue
		}
		for _, l := range lines {
			if e.reason.MatchString(l) {
				return l, true
			}
		}
	}
	return "", false
}

// split returns the non-empty comma-separated fields of s.
func split(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// run reads events from in, writes the text form to out and the verdict to
// errw, and reports whether the run is acceptable.
func run(in io.Reader, out, errw io.Writer, allow allowList, require []string) bool {
	reasons := map[key][]string{}
	var skipped []key
	passed := 0
	daemonPass := map[string]bool{}
	ok := true

	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var ev event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			// Not an event: go test prints build errors and the like as text.
			fmt.Fprintln(out, sc.Text())
			continue
		}
		k := key{ev.Package, ev.Test}
		switch ev.Action {
		case "output":
			fmt.Fprint(out, ev.Output)
			if m := reasonLine.FindStringSubmatch(strings.TrimRight(ev.Output, "\n")); m != nil && ev.Test != "" {
				reasons[k] = append(reasons[k], m[1])
			}
		case "skip":
			if ev.Test != "" {
				skipped = append(skipped, k)
			}
		case "pass":
			if ev.Test != "" && !strings.Contains(ev.Test, "/") {
				passed++
				if strings.HasSuffix(ev.Test, "OnARealDaemon") {
					daemonPass[ev.Package] = true
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintf(errw, "::error::reading the test output: %v\n", err)
		return false
	}

	if len(skipped) > 0 {
		fmt.Fprintln(errw, "Skipped tests:")
	}
	for _, k := range skipped {
		if reason, ok := allow.accepts(k.test, reasons[k]); ok {
			fmt.Fprintf(errw, "%s: %s (allowed)\n", k.test, reason)
			continue
		}
		fmt.Fprintf(errw, "::error::%s (%s) skipped for a reason this leg does not allow (Docker or Compose absent, or a new skip to look at); it logged %q\n", k.test, k.pkg, reasons[k])
		ok = false
	}
	if passed == 0 {
		fmt.Fprintln(errw, "::error::no test reported PASS")
		ok = false
	}
	for _, suffix := range require {
		found := false
		for pkg := range daemonPass {
			if strings.HasSuffix(pkg, suffix) {
				found = true
			}
		}
		if !found {
			fmt.Fprintf(errw, "::error::%s ran no passing ...OnARealDaemon test\n", suffix)
			ok = false
		}
	}
	if ok {
		fmt.Fprintf(errw, "%d top-level tests passed, every skip allowed\n", passed)
	}
	return ok
}
