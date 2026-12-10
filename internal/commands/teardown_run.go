package commands

// The hidden `teardown run` (#210, docs/design/teardown.md, "The `teardown run`
// contract (#210)"): the form the gate will one day hand a pinned binary. In
// this build it does the removal `worktree remove` does, through the same
// code path and the same gate, so running it by hand is no way around either.

import (
	"context"

	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/teardown"
)

// TeardownRunOptions are `teardown run`'s argument and flags. --config and -v
// are not here: they reach the command through the Env, as for every command.
type TeardownRunOptions struct {
	// Identifier is the text the user gave `remove`, unchanged; empty means
	// the worktree the command runs in.
	Identifier string
	// Yes skips the confirmation prompt.
	Yes bool
	// KeepDirectory and Gone (with All) are declared and refused until #211
	// gives `remove` the flags (TeardownRun).
	KeepDirectory, Gone, All bool
	// DevTeardown is --dev-teardown, which only a person types: the relocated
	// copy of a developer's run carries it in its argv, and a pinned child
	// refuses it.
	DevTeardown bool
	// Version is the running build's version (brand.Version).
	Version string
}

// TeardownRun is `teardown run`. Usage errors come first, then the flags that
// are declared but not wired until #211, each refused by name with nothing
// removed; only then the removal, whose first act is teardownGate, exactly as
// for `worktree remove`. The gate is a function of the process's identity, not
// of which command reached it, so a direct run proceeds only as the pinned
// binary, the relocated --dev-teardown copy, or a release build with no pin.
func TeardownRun(ctx context.Context, env *Env, options TeardownRunOptions) error {
	if err := options.usageError(); err != nil {
		return err
	}
	if options.KeepDirectory {
		return clierr.New("--keep-directory is not available in this build: this build never removes the worktree's directory.")
	}
	if options.Gone {
		return clierr.New("--gone is not available in this build: remove each worktree by name.")
	}
	return Remove(ctx, env, RemoveOptions{
		Identifier:  options.Identifier,
		Yes:         options.Yes,
		DevTeardown: options.DevTeardown,
		Version:     options.Version,
	})
}

// usageError is the first mistake in the arguments themselves, which no build
// of the contract accepts, or nil. They are checked before the unwired flags,
// so `--gone --all --yes` is a usage error even though --gone is not wired.
func (o TeardownRunOptions) usageError() error {
	switch {
	case o.All && !o.Gone:
		return clierr.New("--all needs --gone: add --gone, or leave --all out.")
	case o.Gone && o.Identifier != "":
		return clierr.New("--gone takes no worktree: it removes the worktrees whose directory Git says is gone.")
	case o.Gone && o.All && o.Yes:
		return clierr.New("--gone --all never accepts --yes: it reaches every repository on this machine, so it always asks.")
	}
	return nil
}

// TeardownContract is `teardown run --contract`: it prints the contract's one
// line on stdout and does nothing else. It is not the removing form, so it
// answers without the gate, and it reads no treerig.toml, takes no lock and
// touches neither Git, Docker nor the control home.
func TeardownContract(env *Env) {
	env.Logger.Output(teardown.ContractLine())
}
