package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

var vtControl = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripVT removes ANSI colour escapes from value, so a test can assert on
// text regardless of whether colour was applied.
func stripVT(value string) string { return vtControl.ReplaceAllString(value, "") }

// plainEnv is an Env with no environment variables set and no terminal
// attached, the baseline a test customises from.
func plainEnv() *Env {
	return &Env{Getenv: func(string) (string, bool) { return "", false }}
}

// confirmationScreen is the screen the user is shown for a plan and a
// question, with colour stripped.
func confirmationScreen(plan, question string) string {
	return stripVT(confirmationQuestion(plainEnv(), confirmation{plan: plan, question: question}))
}

func TestConfirmationScreen(t *testing.T) {
	t.Run("puts the question on the line after the plan, with its [y/N] and the cursor after it", func(t *testing.T) {
		got := confirmationScreen("This removes the environment and its data.", "Remove feature-login.acme.localhost?")
		want := "This removes the environment and its data.\n" +
			"Remove feature-login.acme.localhost? [y/N] "
		if got != want {
			t.Fatalf("screen = %q", got)
		}
	})

	t.Run("keeps a multi-line plan multi-line, and filters inside each line", func(t *testing.T) {
		screen := confirmationScreen("This will permanently remove x.localhost:\n  2 containers\n  its \x1b[2Kregistration", "Remove x.localhost?")
		lines := strings.Split(screen, "\n")[:3]
		want := []string{"This will permanently remove x.localhost:", "  2 containers", "  its \ufffd[2Kregistration"}
		if strings.Join(lines, "|") != strings.Join(want, "|") {
			t.Fatalf("lines = %q", lines)
		}
	})

	t.Run("filters the question, so a borrowed name cannot move the cursor", func(t *testing.T) {
		screen := confirmationScreen("plan", "Remove api.acme\x1b[2K?")
		if want := "Remove api.acme\ufffd[2K? [y/N] "; !strings.HasSuffix(screen, want) {
			t.Fatalf("screen = %q, want it to end %q", screen, want)
		}
	})

	t.Run("names the backup bundles that go with the home directory", func(t *testing.T) {
		plan := DescribePlan("api.acme", nil, true, 2)
		if want := "  its home directory under the control home, including 2 backup bundle(s) in backups/"; !strings.Contains(plan, want) {
			t.Fatalf("plan = %q, want a line %q", plan, want)
		}
		if plan := DescribePlan("api.acme", nil, true, 0); strings.Contains(plan, "backup") {
			t.Fatalf("plan = %q mentions backups with none", plan)
		}
	})

	t.Run("counts the bundles under a backups directory, none when it is missing", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		if n := countBackups(filepath.Join(dir, "backups")); n != 0 {
			t.Fatalf("missing: %d", n)
		}
		for _, name := range []string{"a", "b"} {
			if err := os.MkdirAll(filepath.Join(dir, "backups", name), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if n := countBackups(filepath.Join(dir, "backups")); n != 2 {
			t.Fatalf("two: %d", n)
		}
	})

	t.Run("counts none, and does not fail, when backups is a file", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if n := countBackups(filepath.Join(dir, "backups")); n != 0 {
			t.Fatalf("a file: %d", n)
		}
	})

	t.Run("will not let a hostname write its own line into the plan", func(t *testing.T) {
		screen := confirmationScreen(DescribePlan("api.acme\nnothing will be removed from this machine", nil, true, 0), "Remove api.acme?")
		lines := strings.Split(screen, "\n")
		if lines[0] != "This will permanently remove api.acme nothing will be removed from this machine:" {
			t.Fatalf("first line = %q", lines[0])
		}
		count := 0
		for _, line := range lines {
			if strings.HasPrefix(line, "This will") {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%d plan lines", count)
		}
	})

	t.Run("colours the question only for a terminal, and never when NO_COLOR is set", func(t *testing.T) {
		env := plainEnv()
		c := confirmation{plan: "p", question: "Q?"}
		if strings.Contains(confirmationQuestion(env, c), "\x1b[") {
			t.Fatal("coloured for a pipe")
		}
		env.StderrIsTTY = true
		if !strings.Contains(confirmationQuestion(env, c), "\x1b[1mQ? [y/N] \x1b[22m") {
			t.Fatal("not coloured for a terminal")
		}
		env.Getenv = func(name string) (string, bool) { return "", name == "NO_COLOR" }
		if strings.Contains(confirmationQuestion(env, c), "\x1b[") {
			t.Fatal("coloured despite NO_COLOR")
		}
	})
}

func TestDecideConfirm(t *testing.T) {
	const (
		ask      = confirmAsk
		proceed  = confirmProceed
		noTerm   = confirmNoTerminal
		inCI     = confirmInCI
		terminal = true
		pipe     = false
	)
	for _, tc := range []struct {
		name                    string
		stdinIsTTY, stderrIsTTY bool
		ci, yes                 bool
		want                    confirmChoice
	}{
		{"terminals, no CI", terminal, terminal, false, false, ask},
		{"terminals, CI", terminal, terminal, true, false, inCI},
		{"terminals, no CI, --yes", terminal, terminal, false, true, proceed},
		{"terminals, CI, --yes", terminal, terminal, true, true, proceed},
		{"stdin piped", pipe, terminal, false, false, noTerm},
		{"stdin piped, CI", pipe, terminal, true, false, noTerm},
		{"stdin piped, --yes", pipe, terminal, false, true, proceed},
		{"stderr redirected", terminal, pipe, false, false, noTerm},
		{"stderr redirected, CI", terminal, pipe, true, false, noTerm},
		{"stderr redirected, --yes", terminal, pipe, false, true, proceed},
		{"nothing is a terminal", pipe, pipe, false, false, noTerm},
		{"nothing is a terminal, CI, --yes", pipe, pipe, true, true, proceed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := decideConfirm(confirmInputs{stdinIsTTY: tc.stdinIsTTY, stderrIsTTY: tc.stderrIsTTY, ci: tc.ci, yes: tc.yes})
			if got != tc.want {
				t.Fatalf("decideConfirm = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCIIsSet(t *testing.T) {
	for _, tc := range []struct {
		name   string
		getenv func(string) (string, bool)
		want   bool
	}{
		{"no environment at all", nil, false},
		{"unset", func(string) (string, bool) { return "", false }, false},
		{"empty", func(name string) (string, bool) { return "", name == "CI" }, false},
		{"true", func(name string) (string, bool) { return "true", name == "CI" }, true},
		{"false still says a runner set it, as --progress reads it", func(name string) (string, bool) { return "false", name == "CI" }, true},
		{"1", func(name string) (string, bool) { return "1", name == "CI" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CIIsSet(tc.getenv); got != tc.want {
				t.Fatalf("CIIsSet = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAnsweredYes(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
		err  error
		want bool
	}{
		{"y", "y\n", nil, true},
		{"yes", "yes\n", nil, true},
		{"Y", "Y\n", nil, true},
		{"YES", "YES\n", nil, true},
		{"Yes", "Yes\n", nil, true},
		{"y with a carriage return, as a terminal that sends one", "y\r\n", nil, true},
		{"n", "n\n", nil, false},
		{"no", "no\n", nil, false},
		{"empty, only Enter", "\n", nil, false},
		{"anything else", "sure\n", nil, false},
		{"a typed phrase", "pin teardown binary\n", nil, false},
		{"yes with a word after it", "yes please\n", nil, false},
		{"y behind a space", " y\n", nil, false},
		{"y before a space", "y \n", nil, false},
		{"y at the end of input, with no Enter", "y", io.EOF, false},
		{"yes at the end of input, with no Enter", "yes", io.EOF, false},
		{"end of input and nothing else", "", io.EOF, false},
		{"a failed read after y", "y\n", errors.New("input/output error"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := answeredYes(tc.line, tc.err); got != tc.want {
				t.Fatalf("answeredYes(%q, %v) = %v, want %v", tc.line, tc.err, got, tc.want)
			}
		})
	}
}

// removeIt is the confirmation the tests below ask.
var removeIt = confirmation{plan: "This will remove it:\n  everything", question: "Remove it?", action: "remove it"}

// asking is an Env on a terminal that types answer, with the question
// collected in the builder it returns.
func asking(answer string) (*Env, *strings.Builder) {
	var shown strings.Builder
	env := plainEnv()
	env.StdinIsTTY, env.StderrIsTTY = true, true
	env.Stdin, env.Stderr = strings.NewReader(answer), &shown
	env.Getenv = func(name string) (string, bool) { return "", name == "NO_COLOR" }
	return env, &shown
}

// wantCannotAsk fails the test unless err is a refusal to ask with message.
func wantCannotAsk(t *testing.T, err error, message string) {
	t.Helper()
	var failure *clierr.Error
	if !errors.As(err, &failure) || failure.Notice || failure.ExitCode != 1 || failure.Message != message {
		t.Fatalf("err = %#v, want the failure %q with exit 1", err, message)
	}
}

// wantDeclined fails the test unless err is the end `Cancelled; nothing
// changed.` is, a notice and not an error, with exit 1.
func wantDeclined(t *testing.T, err error) {
	t.Helper()
	var ended *clierr.Error
	if !errors.As(err, &ended) || !ended.Notice || ended.ExitCode != 1 || ended.Message != "Cancelled; nothing changed." {
		t.Fatalf("err = %#v, want the notice %q with exit 1", err, "Cancelled; nothing changed.")
	}
}

func TestConfirm(t *testing.T) {
	ctx := context.Background()

	t.Run("goes ahead on y or yes in any case, and says what it asked on stderr", func(t *testing.T) {
		for _, answer := range []string{"y\n", "yes\n", "Y\n", "YES\n"} {
			env, shown := asking(answer)
			if err := confirm(ctx, env, removeIt, false); err != nil {
				t.Fatalf("answer %q: %v", answer, err)
			}
			if want := "This will remove it:\n  everything\nRemove it? [y/N] "; shown.String() != want {
				t.Fatalf("answer %q: shown %q, want %q", answer, shown.String(), want)
			}
		}
	})

	t.Run("cancels on anything else, with the notice and exit 1", func(t *testing.T) {
		for name, answer := range map[string]string{
			"n": "n\n", "an empty answer": "\n", "something else": "maybe\n", "the end of input": "",
			"a y that never got its Enter": "y", "a typed phrase": "remove it\n",
		} {
			env, shown := asking(answer)
			wantDeclined(t, confirm(ctx, env, removeIt, false))
			if !strings.HasPrefix(shown.String(), "This will remove it:") {
				t.Fatalf("%s: shown %q", name, shown.String())
			}
		}
	})

	t.Run("moves to a new line when the input ended on the question's line", func(t *testing.T) {
		env, shown := asking("")
		wantDeclined(t, confirm(ctx, env, removeIt, false))
		if !strings.HasSuffix(shown.String(), "Remove it? [y/N] \n") {
			t.Fatalf("shown %q", shown.String())
		}
	})

	t.Run("fails when the answer cannot be read, and says so", func(t *testing.T) {
		env, _ := asking("")
		env.Stdin = iotest.ErrReader(errors.New("input/output error"))
		err := confirm(ctx, env, removeIt, false)
		var failure *clierr.Error
		if !errors.As(err, &failure) || failure.Notice || failure.Message != "Could not read the answer." {
			t.Fatalf("err = %#v", err)
		}
	})

	t.Run("--yes asks nothing and still prints the plan", func(t *testing.T) {
		env, shown := asking("n\n")
		if err := confirm(ctx, env, removeIt, true); err != nil {
			t.Fatal(err)
		}
		if want := "This will remove it:\n  everything\n"; shown.String() != want {
			t.Fatalf("shown %q, want %q", shown.String(), want)
		}
	})

	t.Run("--yes prints the plan when there is no terminal, and under CI", func(t *testing.T) {
		var shown strings.Builder
		env := plainEnv()
		env.Stderr = &shown
		env.Getenv = func(name string) (string, bool) { return "true", name == "CI" }
		if err := confirm(ctx, env, removeIt, true); err != nil {
			t.Fatal(err)
		}
		if want := "This will remove it:\n  everything\n"; shown.String() != want {
			t.Fatalf("shown %q, want %q", shown.String(), want)
		}
	})

	t.Run("--yes with nowhere to print goes ahead", func(t *testing.T) {
		if err := confirm(ctx, plainEnv(), removeIt, true); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("refuses without a terminal, names what --yes does, and asks nothing", func(t *testing.T) {
		env, shown := asking("y\n")
		env.StdinIsTTY = false
		wantCannotAsk(t, confirm(ctx, env, removeIt, false), "Cannot ask for confirmation without a terminal. Pass --yes to remove it.")
		if shown.Len() != 0 {
			t.Fatalf("it wrote %q", shown.String())
		}
	})

	t.Run("piped input never confirms, whatever it holds", func(t *testing.T) {
		env := plainEnv()
		env.Stdin = strings.NewReader("y\n")
		wantCannotAsk(t, confirm(ctx, env, removeIt, false), "Cannot ask for confirmation without a terminal. Pass --yes to remove it.")
	})

	t.Run("refuses when stderr is not a terminal, since the question could not be seen", func(t *testing.T) {
		env, shown := asking("y\n")
		env.StderrIsTTY = false
		wantCannotAsk(t, confirm(ctx, env, removeIt, false), "Cannot ask for confirmation without a terminal. Pass --yes to remove it.")
		if shown.Len() != 0 {
			t.Fatalf("it wrote %q", shown.String())
		}
	})

	t.Run("refuses under CI, set to anything, and asks nothing", func(t *testing.T) {
		for _, value := range []string{"true", "false", "1"} {
			env, shown := asking("y\n")
			env.Getenv = func(name string) (string, bool) { return value, name == "CI" }
			wantCannotAsk(t, confirm(ctx, env, removeIt, false), "Cannot ask for confirmation: CI is set. Pass --yes to remove it.")
			if shown.Len() != 0 {
				t.Fatalf("CI=%s: it wrote %q", value, shown.String())
			}
		}
	})

	t.Run("asks when CI is unset or empty", func(t *testing.T) {
		for name, getenv := range map[string]func(string) (string, bool){
			"unset": func(name string) (string, bool) { return "", name == "NO_COLOR" },
			"empty": func(name string) (string, bool) { return "", name == "CI" || name == "NO_COLOR" },
		} {
			env, _ := asking("y\n")
			env.Getenv = getenv
			if err := confirm(ctx, env, removeIt, false); err != nil {
				t.Fatalf("CI %s: %v", name, err)
			}
		}
	})

	t.Run("filters what --yes would do before it names it", func(t *testing.T) {
		env := plainEnv()
		c := confirmation{plan: "p", question: "q?", action: "remove a\x1b[2Kb"}
		wantCannotAsk(t, confirm(ctx, env, c, false), "Cannot ask for confirmation without a terminal. Pass --yes to remove a\ufffd[2Kb.")
	})

	t.Run("discards typed-ahead input, then writes the question, then reads", func(t *testing.T) {
		var events []string
		env, _ := asking("")
		env.DiscardInput = func() error { events = append(events, "discard"); return nil }
		env.Stderr = writerFunc(func(p []byte) (int, error) { events = append(events, "question"); return len(p), nil })
		env.Stdin = readerFunc(func(p []byte) (int, error) { events = append(events, "read"); return copy(p, "y\n"), nil })
		if err := confirm(ctx, env, removeIt, false); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(events, ","); got != "discard,question,read" {
			t.Fatalf("order = %s", got)
		}
	})

	t.Run("discards nothing when it will not ask", func(t *testing.T) {
		for name, tc := range map[string]struct {
			approved bool
			prepare  func(*Env)
		}{
			"--yes":       {true, func(*Env) {}},
			"no terminal": {false, func(env *Env) { env.StdinIsTTY = false }},
			"CI":          {false, func(env *Env) { env.Getenv = func(n string) (string, bool) { return "true", n == "CI" } }},
		} {
			discarded := 0
			env, _ := asking("y\n")
			env.DiscardInput = func() error { discarded++; return nil }
			tc.prepare(env)
			_ = confirm(ctx, env, removeIt, tc.approved)
			if discarded != 0 {
				t.Fatalf("%s: discarded %d times", name, discarded)
			}
		}
	})

	t.Run("refuses, naming the cause, when the typed-ahead input cannot be discarded", func(t *testing.T) {
		env, shown := asking("y\n")
		boom := errors.New("inappropriate ioctl for device")
		env.DiscardInput = func() error { return boom }
		err := confirm(ctx, env, removeIt, false)
		wantCannotAsk(t, err, "Cannot ask for confirmation: what was typed ahead could not be discarded. Pass --yes to remove it.")
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want the cause behind it", err)
		}
		if shown.Len() != 0 {
			t.Fatalf("it asked anyway: %q", shown.String())
		}
	})

	t.Run("Ctrl-C at the question cancels it at once, with the signal's own error", func(t *testing.T) {
		reader, writer := io.Pipe()
		t.Cleanup(func() { _ = writer.Close() })
		env, _ := asking("")
		env.Stdin = reader
		ctx, cancel := context.WithCancelCause(context.Background())
		defer cancel(nil)
		asked := make(chan struct{})
		var once sync.Once
		env.Stderr = writerFunc(func(p []byte) (int, error) {
			once.Do(func() { close(asked) })
			return len(p), nil
		})
		result := make(chan error, 1)
		go func() { result <- confirm(ctx, env, removeIt, false) }()
		<-asked
		cancel(&clierr.Cancelled{Signal: syscall.SIGINT})
		select {
		case err := <-result:
			var interrupted *clierr.Cancelled
			if !errors.As(err, &interrupted) || interrupted.Signal != syscall.SIGINT {
				t.Fatalf("err = %#v, want the SIGINT cancellation", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the question was still waiting for an answer after Ctrl-C")
		}
	})

	t.Run("a context that has already ended is its own answer: nothing is discarded, shown or read", func(t *testing.T) {
		env, shown := asking("y\n")
		env.DiscardInput = func() error { t.Error("discarded input of a command that was interrupted"); return nil }
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(&clierr.Cancelled{Signal: syscall.SIGTERM})
		var interrupted *clierr.Cancelled
		if err := confirm(ctx, env, removeIt, false); !errors.As(err, &interrupted) || shown.Len() != 0 {
			t.Fatalf("err = %v, shown %q, want the cancellation and nothing shown", err, shown.String())
		}
	})
}

// writerFunc is an io.Writer that calls a function for each write.
type writerFunc func(p []byte) (int, error)

// Write calls the function.
func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// readerFunc is an io.Reader that calls a function for each read.
type readerFunc func(p []byte) (int, error)

// Read calls the function.
func (r readerFunc) Read(p []byte) (int, error) { return r(p) }
