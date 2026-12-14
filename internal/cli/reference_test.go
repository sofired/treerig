package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// helpCommandLine is one command's line in a help screen's command list.
var helpCommandLine = regexp.MustCompile(`^  ([a-z0-9][a-z0-9-]*)  +\S`)

// referenceHeading matches a heading of docs/reference.md that holds
// anything in backticks, so a section naming no command is compared, and
// rejected, rather than skipped.
var referenceHeading = regexp.MustCompile("^(#{2,6}) `([^`]+)`$")

// listedTree lists the commands below cmd that `help --all` shows, as
// "<level> <path>" entries in the order it prints them, to any depth: a
// command of depth 1 (a command of the root) has a level 2 heading, one of
// depth 2 a level 3 heading, and so on. It follows writeCommands: with
// groups, one list per group in group order and then the commands in none;
// without, the order they were added. Hidden commands are not listed.
func listedTree(cmd *cobra.Command, depth int) []string {
	var order []*cobra.Command
	if len(cmd.Groups()) == 0 {
		order = cmd.Commands()
	} else {
		for _, group := range cmd.Groups() {
			for _, sub := range cmd.Commands() {
				if sub.GroupID == group.ID {
					order = append(order, sub)
				}
			}
		}
		for _, sub := range cmd.Commands() {
			if sub.GroupID == "" {
				order = append(order, sub)
			}
		}
	}
	var entries []string
	for _, sub := range order {
		if !listedCommand(sub) {
			continue
		}
		path := strings.TrimPrefix(sub.CommandPath(), cmd.Root().CommandPath()+" ")
		entries = append(entries, fmt.Sprintf("%s %s", strings.Repeat("#", depth+1), path))
		entries = append(entries, listedTree(sub, depth+1)...)
	}
	return entries
}

// referenceHeadings lists the command headings of the page text, as
// "<level> <path>" entries, skipping fenced code blocks.
func referenceHeadings(page string) []string {
	var got []string
	inFence := false
	for _, line := range strings.Split(page, "\n") {
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
			continue
		}
		if m := referenceHeading.FindStringSubmatch(line); m != nil && !inFence {
			got = append(got, m[1]+" "+m[2])
		}
	}
	return got
}

// referenceProblem is what differs between the page text and the command
// tree, or "" when they agree.
func referenceProblem(page string, root *cobra.Command) string {
	got, want := referenceHeadings(page), listedTree(root, 1)
	if reflect.DeepEqual(got, want) {
		return ""
	}
	return fmt.Sprintf("docs/reference.md headings differ from the command tree\n got: %q\nwant: %q", got, want)
}

// referenceTree is the command tree as `help --all` shows it.
func referenceTree() *cobra.Command {
	root, _ := testProgram()
	root.InitDefaultHelpFlag()
	root.InitDefaultHelpCmd()
	return root
}

// TestReferenceNamesEveryCommand fails when docs/reference.md and the command
// tree disagree: every listed command, subcommands at any depth included,
// has a heading in the order help gives it and at the level its depth gives,
// and every heading names a listed command.
func TestReferenceNamesEveryCommand(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	if msg := referenceProblem(string(data), referenceTree()); msg != "" {
		t.Error(msg)
	}
}

// TestReferenceTreeMatchesHelp checks that listedTree's order is the order
// `help --all` prints for the root's commands.
func TestReferenceTreeMatchesHelp(t *testing.T) {
	root := referenceTree()
	var fromHelp []string
	in := false
	for _, line := range strings.Split(renderHelp(root, 80, true), "\n") {
		switch {
		case line == "Start here":
			in = true
		case line == "Flags:":
			in = false
		}
		if m := helpCommandLine.FindStringSubmatch(line); in && m != nil {
			fromHelp = append(fromHelp, "## "+m[1])
		}
	}
	var top []string
	for _, entry := range listedTree(root, 1) {
		if strings.HasPrefix(entry, "## ") {
			top = append(top, entry)
		}
	}
	if !reflect.DeepEqual(top, fromHelp) {
		t.Errorf("listedTree order %q differs from help --all %q", top, fromHelp)
	}
}

// TestReferenceCheckFailsOnADrift mutates a copy of the page text and expects
// each change to be reported: a promoted or demoted heading, a missing
// section, an extra one, a swapped pair and a hidden command's section.
func TestReferenceCheckFailsOnADrift(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	root := referenceTree()
	mutations := map[string]string{
		"promoted":   strings.Replace(page, "### `worktree remove`", "## `worktree remove`", 1),
		"demoted":    strings.Replace(page, "## `doctor`", "### `doctor`", 1),
		"missing":    strings.Replace(page, "## `init`", "## init", 1),
		"extra":      page + "\n## `frobnicate`\n",
		"hidden":     page + "\n## `urls`\n",
		"swapped":    swapSections(page, "## `up`", "## `dev`", "## `down`"),
		"reordered":  strings.Replace(page, "### `route rm`", "### `route ls`", 1),
		"wrong path": strings.Replace(page, "### `completion bash`", "### `bash`", 1),
		"no command": strings.Replace(page, "## `init`", "## `not_a_command`", 1),
	}
	for name, mutated := range mutations {
		if mutated == page {
			t.Errorf("%s: the mutation changed nothing", name)
			continue
		}
		if referenceProblem(mutated, root) == "" {
			t.Errorf("%s: the page check passed a drifted page", name)
		}
	}
}

// swapSections returns page with the section starting at first and the one
// starting at second (which runs up to next) in each other's place.
func swapSections(page, first, second, next string) string {
	a, b, c := strings.Index(page, first), strings.Index(page, second), strings.Index(page, next)
	if a < 0 || b <= a || c <= b {
		return page
	}
	return page[:a] + page[b:c] + page[a:b] + page[c:]
}
