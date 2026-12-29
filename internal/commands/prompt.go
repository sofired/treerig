package commands

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/text"
)

// Destructive operations print their plan and then ask one yes-or-no
// question whose default is No (docs/design/cli-1.0.md, "Confirmations"): only
// `y` or `yes` followed by Enter goes ahead. Both halves are filtered: the
// hostname in them comes from a registry record, and this is the one screen a
// reader checks before something is destroyed. Per line, because the plan is
// an itemised list — a caller that interpolates a borrowed value into a line
// filters it there, or the value could add lines of its own.

// confirmation is one question: the plan the answer is about, the question
// itself, and what --yes goes ahead with.
type confirmation struct {
	// plan is the itemised screen above the question, one item to a line.
	plan string
	// question is what is asked, without its "[y/N]": "Remove feature-x.myapp.localhost?".
	question string
	// action is what --yes goes ahead with, in the sentence that names it
	// when the command cannot ask: "remove feature-x.myapp.localhost".
	action string
}

// confirmChoice is what confirm does before it reads anything.
type confirmChoice int

const (
	// confirmAsk prints the plan and the question, and reads the answer.
	confirmAsk confirmChoice = iota
	// confirmProceed goes ahead without asking, because --yes was given.
	confirmProceed
	// confirmNoTerminal refuses: stdin or stderr is not a terminal, so nobody
	// can be shown the question or give the answer.
	confirmNoTerminal
	// confirmInCI refuses: CI is set, which says nobody is there to answer.
	confirmInCI
)

// confirmInputs is everything the decision to ask depends on.
type confirmInputs struct {
	// stdinIsTTY and stderrIsTTY say the answer can be typed and the question
	// seen. Stdout does not matter: the question goes to stderr, so a
	// redirected stdout still asks.
	stdinIsTTY, stderrIsTTY bool
	// ci says CI is set to something (CIIsSet).
	ci bool
	// yes is --yes.
	yes bool
}

// decideConfirm decides, without reading or writing anything, whether the
// command asks, goes ahead, or refuses. --yes goes ahead whatever else is
// true; otherwise a question needs stdin and stderr to be terminals and CI to
// be unset (docs/design/cli-1.0.md, "Rendering").
func decideConfirm(in confirmInputs) confirmChoice {
	switch {
	case in.yes:
		return confirmProceed
	case !in.stdinIsTTY || !in.stderrIsTTY:
		return confirmNoTerminal
	case in.ci:
		return confirmInCI
	}
	return confirmAsk
}

// CIIsSet reports whether CI is set to anything but the empty string: the one
// rule behind both the prompts and --progress (decideProgress in internal/cli).
// CI=false is still a CI environment, since a runner that sets it at all is not
// a person's.
func CIIsSet(getenv layout.Getenv) bool {
	if getenv == nil {
		return false
	}
	ci, ok := getenv("CI")
	return ok && ci != ""
}

// inputsFor reads what decideConfirm needs from env. A terminal the Env has
// no stream for does not count: there is nothing to read the answer from or
// write the question to.
func inputsFor(env *Env, yes bool) confirmInputs {
	return confirmInputs{
		stdinIsTTY:  env.StdinIsTTY && env.Stdin != nil,
		stderrIsTTY: env.StderrIsTTY && env.Stderr != nil,
		ci:          CIIsSet(env.Getenv),
		yes:         yes,
	}
}

// answeredYes reports whether an answer is a yes, with line and err as
// bufio.Reader.ReadString returns them: `y` or `yes` in any case, then Enter.
// End of input before the Enter is no answer, so `y` with no newline is a no,
// as is everything else.
func answeredYes(line string, err error) bool {
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimRight(line, "\r\n")) {
	case "y", "yes":
		return true
	}
	return false
}

// styler colours the way Node's util.styleText does for a given stream: only
// when the stream can show colour.
type styler struct{ enabled bool }

// style wraps value in codes' escape pairs when colour is enabled, and
// returns value unchanged otherwise.
func (s styler) style(value string, codes ...[2]string) string {
	if !s.enabled {
		return value
	}
	left, right := "", ""
	for _, code := range codes {
		left += code[0]
		right = code[1] + right
	}
	return left + value + right
}

// bold is the escape pair that styles the question.
var bold = [2]string{"\x1b[1m", "\x1b[22m"}

// colourFor decides as Node does for styleText's stream option: FORCE_COLOR
// forces it, NO_COLOR, NODE_DISABLE_COLORS and TERM=dumb refuse it, and
// otherwise only a terminal gets it.
func colourFor(env *Env) styler {
	lookup := func(name string) (string, bool) {
		if env.Getenv == nil {
			return "", false
		}
		return env.Getenv(name)
	}
	if force, ok := lookup("FORCE_COLOR"); ok {
		switch force {
		case "", "1", "2", "3", "true":
			return styler{enabled: true}
		case "0", "false":
			return styler{enabled: false}
		}
	}
	if _, ok := lookup("NO_COLOR"); ok {
		return styler{enabled: false}
	}
	if _, ok := lookup("NODE_DISABLE_COLORS"); ok {
		return styler{enabled: false}
	}
	if term, _ := lookup("TERM"); term == "dumb" {
		return styler{enabled: false}
	}
	return styler{enabled: env.StderrIsTTY}
}

// planScreen is the plan as it is shown: filtered per line, and ended by a
// line break so the question, or the next line of output, starts a line.
func planScreen(c confirmation) string {
	return text.PrintableLines(c.plan) + "\n"
}

// confirmationQuestion is the whole screen: the plan, then the question with
// its [y/N] and the cursor on its line.
func confirmationQuestion(env *Env, c confirmation) string {
	question := colourFor(env).style(text.Printable(c.question)+" [y/N] ", bold)
	return planScreen(c) + question
}

// cannotAsk is the error for a command that cannot ask, naming why and what
// --yes would do; cause, when there is one, is the failure behind why.
func cannotAsk(why string, cause error, c confirmation) error {
	message := "Cannot ask for confirmation" + why + ". Pass --yes to " + text.Printable(c.action) + "."
	if cause != nil {
		return clierr.Wrap(message, cause)
	}
	return clierr.New(message)
}

// declined is what a no, an empty answer and an end of input all end in:
// nothing was changed, and the command exits 1.
func declined() error { return clierr.Ended("Cancelled; nothing changed.", 1) }

// confirm shows the plan and asks the question c describes, and returns nil
// only for `y` or `yes` followed by Enter. approved is --yes: the plan is
// still printed, as a record, and the question is not asked. Without
// terminals for stdin and stderr, or with CI set, it refuses and says to pass
// --yes. Anything else it reads, including end of input, cancels with exit 1.
//
// Ctrl-C at the question cancels it through ctx, which is why the answer is
// read in a goroutine (readAnswer). What was typed before the question is
// discarded first (Env.DiscardInput), so no keystroke already in the
// terminal's queue answers a question it was not typed for.
func confirm(ctx context.Context, env *Env, c confirmation, approved bool) error {
	switch decideConfirm(inputsFor(env, approved)) {
	case confirmProceed:
		if env.Stderr != nil {
			_, _ = io.WriteString(env.Stderr, planScreen(c))
		}
		return nil
	case confirmNoTerminal:
		return cannotAsk(" without a terminal", nil, c)
	case confirmInCI:
		return cannotAsk(": CI is set", nil, c)
	}
	if cause := interruptedBy(ctx); cause != nil {
		return cause
	}
	if env.DiscardInput != nil {
		if err := env.DiscardInput(); err != nil {
			return cannotAsk(": what was typed ahead could not be discarded", err, c)
		}
	}
	_, _ = io.WriteString(env.Stderr, confirmationQuestion(env, c))
	line, err := readAnswer(ctx, env.Stdin)
	if cause := interruptedBy(ctx); cause != nil {
		// The terminal echoed ^C on the question's line.
		_, _ = io.WriteString(env.Stderr, "\n")
		return cause
	}
	if answeredYes(line, err) {
		return nil
	}
	if errors.Is(err, io.EOF) {
		// End of input left the cursor on the question's line.
		_, _ = io.WriteString(env.Stderr, "\n")
	} else if err != nil {
		return clierr.Wrap("Could not read the answer.", err)
	}
	return declined()
}

// interruptedBy is why ctx ended, or nil while it has not: the signal's
// cancellation when there is one.
func interruptedBy(ctx context.Context) error {
	if ctx.Err() == nil {
		return nil
	}
	return context.Cause(ctx)
}

// readAnswer reads one line from stdin, and returns without it as soon as ctx
// ends. The read runs in its own goroutine because a read blocked on a
// terminal is not ended by the signal that cancelled ctx. When ctx ends first
// the read is left running: it holds only the stream, its result goes to a
// channel with room for it, so it ends whenever the read does, and the process
// is about to end by the signal.
func readAnswer(ctx context.Context, stdin io.Reader) (string, error) {
	type answer struct {
		line string
		err  error
	}
	read := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		read <- answer{line, err}
	}()
	select {
	case a := <-read:
		return a.line, a.err
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
}
