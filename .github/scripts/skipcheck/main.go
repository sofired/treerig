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
//	-allow  comma-separated regular expressions; a skip whose reason matches
//	        none of them fails
//	-require comma-separated package path suffixes, each of which must have a
//	        passing top-level test whose name ends in OnARealDaemon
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
	allow := flag.String("allow", "", "comma-separated regexps for skip reasons that are allowed")
	require := flag.String("require", "", "comma-separated package path suffixes that need a passing OnARealDaemon test")
	flag.Parse()
	if !run(os.Stdin, os.Stdout, os.Stderr, split(*allow), split(*require)) {
		os.Exit(1)
	}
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
func run(in io.Reader, out, errw io.Writer, allow, require []string) bool {
	var allowed []*regexp.Regexp
	for _, a := range allow {
		allowed = append(allowed, regexp.MustCompile(a))
	}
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
		fmt.Fprintln(errw, "Skipped tests (reason => test):")
	}
	for _, k := range skipped {
		reason := strings.Join(reasons[k], " | ")
		fmt.Fprintf(errw, "%s => --- SKIP: %s (%s)\n", reason, k.test, k.pkg)
		if !matchesAny(allowed, reasons[k]) {
			fmt.Fprintf(errw, "::error::%s skipped for a reason this leg does not allow (Docker or Compose absent, or a new skip to look at): %q\n", k.test, reason)
			ok = false
		}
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

// matchesAny reports whether every reason line has an allowed match, and that
// there is at least one reason: a skip with no reason is not allowed.
func matchesAny(allowed []*regexp.Regexp, reasons []string) bool {
	if len(reasons) == 0 {
		return false
	}
	for _, r := range reasons {
		hit := false
		for _, a := range allowed {
			if a.MatchString(r) {
				hit = true
			}
		}
		if !hit {
			return false
		}
	}
	return true
}
