package style

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/cli"
)

var (
	// referenceHeading matches a command heading of docs/reference.md: a
	// level 2 heading for a command of the root, a level 3 heading for a
	// subcommand, the command's path in backticks.
	referenceHeading = regexp.MustCompile("^(##|###) `([a-z][a-z -]*)`$")
	// helpCommandLine matches a line of a help screen's command list: two
	// spaces, the name, then at least two spaces and the description.
	helpCommandLine = regexp.MustCompile(`^  ([a-z][a-z-]*)  +\S`)
)

// helpOutput runs the built command tree with args and returns what it wrote
// to stdout.
func helpOutput(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	getenv := func(string) (string, bool) { return "", false }
	if code := cli.Main(append([]string{"treerig"}, args...), strings.NewReader(""), &stdout, &stderr, getenv); code != 0 {
		t.Fatalf("treerig %s exited %d: %s", strings.Join(args, " "), code, stderr.String())
	}
	return stdout.String()
}

// rootCommands lists the commands of `help --all` in the order it prints
// them: the lines between the first group title and the flags.
func rootCommands(t *testing.T) []string {
	t.Helper()
	out := helpOutput(t, "help", "--all")
	_, rest, ok := strings.Cut(out, "\nStart here\n")
	if !ok {
		t.Fatalf("help --all has no \"Start here\" group:\n%s", out)
	}
	rest, _, _ = strings.Cut(rest, "\nFlags:\n")
	var names []string
	for _, line := range strings.Split(rest, "\n") {
		if m := helpCommandLine.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	if len(names) == 0 {
		t.Fatalf("no command found in help --all:\n%s", out)
	}
	return names
}

// subcommands lists the subcommands command's help names under "Available
// Commands:", in the order it prints them.
func subcommands(t *testing.T, command string) []string {
	t.Helper()
	out := helpOutput(t, command, "--help")
	_, rest, ok := strings.Cut(out, "\nAvailable Commands:\n")
	if !ok {
		return nil
	}
	rest, _, _ = strings.Cut(rest, "\n\n")
	var names []string
	for _, line := range strings.Split(rest, "\n") {
		if m := helpCommandLine.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

// TestReferenceNamesEveryCommand fails when docs/reference.md and the command
// tree disagree: every command `help --all` lists, and every subcommand of
// those, has a heading in the order the help gives it, and every heading
// names a command that exists.
func TestReferenceNamesEveryCommand(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	inFence := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if m := referenceHeading.FindStringSubmatch(line); m != nil && !inFence {
			got = append(got, m[2])
		}
	}

	var want []string
	for _, name := range rootCommands(t) {
		want = append(want, name)
		for _, sub := range subcommands(t, name) {
			want = append(want, name+" "+sub)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("docs/reference.md headings differ from the command tree\n got: %q\nwant: %q", got, want)
	}
}
