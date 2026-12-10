package cli

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/logger"
)

// completeOutput is what `__complete args...` prints for a fresh tree.
func completeOutput(t *testing.T, args ...string) string {
	t.Helper()
	root, _ := testProgram()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"__complete"}, args...))
	if err := root.Execute(); err != nil {
		t.Fatalf("__complete %q: %v", args, err)
	}
	return out.String()
}

// `teardown run` is a contract between builds, not a command anyone types: it
// is in no help screen and no completion, and the goldens do not list it.
func TestTeardownRunIsHidden(t *testing.T) {
	root, _ := testProgram()
	root.InitDefaultHelpFlag()
	root.InitDefaultHelpCmd()
	run, _, err := root.Find([]string{"teardown", "run"})
	if err != nil || run.Name() != "run" || !run.Hidden {
		t.Fatalf("teardown run = %v, %v; want a hidden command", run, err)
	}
	group, _, _ := root.Find([]string{"teardown"})
	pin, _, _ := root.Find([]string{"teardown", "pin"})
	status, _, _ := root.Find([]string{"teardown", "status"})
	for name, page := range map[string]string{
		"root help":              renderHelp(root, 80, false),
		"root help --all":        renderHelp(root, 80, true),
		"teardown help":          renderHelp(group, 80, false),
		"teardown help --all":    renderHelp(group, 80, true),
		"teardown pin help":      renderHelp(pin, 80, true),
		"teardown status's help": renderHelp(status, 80, true),
	} {
		// The root has a `run` command of its own, so only a teardown page is
		// searched for a bare "run" line.
		if strings.Contains(page, "teardown run") || strings.Contains(page, "keep-directory") || (strings.HasPrefix(name, "teardown") && strings.Contains(page, "\n  run ")) {
			t.Errorf("%s lists teardown run:\n%s", name, page)
		}
	}

	subcommands := completeOutput(t, "teardown", "")
	if strings.Contains(subcommands, "run") || !strings.Contains(subcommands, "pin") || !strings.Contains(subcommands, "status") {
		t.Errorf("completing a teardown subcommand = %q, want pin and status and not run", subcommands)
	}
	if rootWords := completeOutput(t, "teardo"); strings.Contains(rootWords, "run") {
		t.Errorf("completing %q = %q", "teardo", rootWords)
	}
	flags := completeOutput(t, "teardown", "run", "--")
	for _, name := range []string{"--contract", "--yes", "--keep-directory", "--gone", "--all", "--dev-teardown", "--config", "--domain", "--label-namespace"} {
		if strings.Contains(flags, name) {
			t.Errorf("completing teardown run's flags offers %s: %q", name, flags)
		}
	}
	if args := completeOutput(t, "teardown", "run", ""); strings.Count(args, "\n") != 2 {
		t.Errorf("completing teardown run's argument = %q, want no candidates", args)
	}
}

// The form is `[--yes] [--keep-directory] [--gone [--all]] [-v] [--config
// <path>] -- [<worktree>]`, with --dev-teardown for the person who types it.
// Nothing else parses: not --domain or --label-namespace, which contract 1
// does not declare.
func TestTeardownRunForm(t *testing.T) {
	parse := func(args ...string) (*cobra.Command, error) {
		root, _ := testProgram()
		run, _, err := root.Find([]string{"teardown", "run"})
		if err != nil {
			t.Fatal(err)
		}
		return run, run.ParseFlags(args)
	}
	run, err := parse("--contract", "--yes", "--keep-directory", "--gone", "--all", "--dev-teardown", "-v", "--config", "t.toml", "--", "-v")
	if err != nil {
		t.Fatalf("the form does not parse: %v", err)
	}
	for _, name := range []string{"yes", "keep-directory", "gone", "all", "dev-teardown", "verbose", "contract"} {
		if got, _ := run.Flags().GetBool(name); !got {
			t.Errorf("--%s was not set", name)
		}
	}
	if got, _ := run.Flags().GetString(configFlag); got != "t.toml" {
		t.Errorf("--config = %q", got)
	}
	if got := run.Flags().Args(); !slices.Equal(got, []string{"-v"}) {
		t.Errorf("after --, args = %q, want a hyphenated worktree text left alone", got)
	}
	for _, flag := range []string{"--domain=x", "--label-namespace=x", "--json"} {
		if _, err := parse(flag); err == nil || !strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%s: err = %v, want an unknown flag", flag, err)
		}
	}
}

// The gate hands a pin the flags that take a value untouched; `teardown run`
// has one (--config), and it must be among them.
func TestTeardownRunValueFlagsAreKnownToTheGate(t *testing.T) {
	root, _ := testProgram()
	run, _, err := root.Find([]string{"teardown", "run"})
	if err != nil {
		t.Fatal(err)
	}
	known := commands.PinnedChildValueFlags()
	run.Flags().VisitAll(func(f *pflag.Flag) {
		// The gate strips these two instead of stepping over their values.
		if f.Name == verboseFlag || f.Name == progressFlag {
			return
		}
		if f.NoOptDefVal == "" && !slices.Contains(known, "--"+f.Name) {
			t.Errorf("--%s takes a value, which the gate's pinnedChildArgs does not step over", f.Name)
		}
		if f.NoOptDefVal == "" && f.Shorthand != "" {
			t.Errorf("--%s has the short form -%s, which the gate does not read", f.Name, f.Shorthand)
		}
	})
}

// contractRun runs `teardown run args...` in a tree whose Env records what it
// prints, and reports the recorder and the error.
func contractRun(args ...string) (*logger.Recording, error) {
	rec := &logger.Recording{}
	p := &program{
		buildEnv: func(configPath string) (*commands.Env, error) {
			return &commands.Env{Logger: rec, ConfigPath: configPath}, nil
		},
		exitCode: new(int),
	}
	root := buildProgram("treerig", "0.0.0", p, io.Discard, io.Discard)
	root.SetArgs(append([]string{"teardown", "run"}, args...))
	return rec, root.Execute()
}

// `--contract` prints contract 1's line and nothing else.
func TestTeardownRunContract(t *testing.T) {
	rec, err := contractRun("--contract")
	lines, printed := rec.Snapshot()
	if err != nil || !slices.Equal(printed, []string{"treerig-teardown-run 1"}) || len(lines) != 0 {
		t.Fatalf("err = %v, stdout %q, stderr %q; want the one line", err, printed, lines)
	}
}

// With any other argument or flag, --contract is a usage error and prints
// nothing: the probe asks one question.
func TestTeardownRunContractTakesNothingElse(t *testing.T) {
	const want = "--contract takes no other argument or flag."
	for _, args := range [][]string{
		{"--contract", "--yes"}, {"--contract", "--keep-directory"}, {"--contract", "--gone"}, {"--contract", "--all"},
		{"--contract", "--dev-teardown"}, {"--contract", "-v"}, {"--contract", "--verbose"}, {"--contract", "--progress", "plain"},
		{"--contract", "--config", "t.toml"}, {"--contract", "--", "feature-login"}, {"--contract", "feature-login"},
		{"--yes", "--contract"}, {"--contract", "--gone", "--all", "--yes"},
	} {
		rec, err := contractRun(args...)
		_, printed := rec.Snapshot()
		if err == nil || err.Error() != want || len(printed) != 0 {
			t.Errorf("%q: err = %v, stdout %q; want %q and nothing printed", args, err, printed, want)
		}
	}
}
