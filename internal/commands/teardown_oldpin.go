package commands

// The 0.1.x path of the gate (#210, docs/design/teardown.md, "The 0.1.x
// fallback"): resolve the worktree to its UUID and its main worktree,
// read-only, run the pin from there with --config, and hand it
// `worktree remove <uuid>` and nothing more.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/text"
)

// oldPinPlan is how the gate runs a 0.1.x pin: the working directory to
// change into ("" for the one the process has), the argv, and the environment
// variables to set in the child's environment (name to value, in order).
type oldPinPlan struct {
	dir  string
	argv []string
	set  [][2]string
}

// planOldPin plans the run of a 0.1.x pin, or refuses. pinCommand is the
// command that pins another release, which every refusal gives. home and
// controlHome are the treerig root and control home the gate resolved.
//
// A worktree this machine has not registered is none of the gate's business:
// the identifier goes through as typed, with the working directory and any
// --config as they were, and the old binary reports its own "not registered"
// or "No treerig.toml found" and removes nothing.
//
// A registered one is run from its main worktree, where a relative
// TREERIG_HOME or TREERIG_CONTROL_HOME, or an empty one, would mean another
// directory to the old pin, which joins them to its working directory: the
// plan sets both (when the environment has them) to the absolute values the
// gate resolved, and PWD to the new directory.
//
// No label namespace is handed over: the old binary finds it itself, from the
// registration, then the index card, then the treerig.toml of the --config it
// is given, which is the main worktree's unless the user gave one. That is the
// order `remove` uses.
func planOldPin(ctx context.Context, env *Env, options RemoveOptions, home, controlHome, userHome, target, pinCommand string) (oldPinPlan, error) {
	// A bare `worktree remove` acts on the worktree of the repository its
	// --config names, as the removal does (ContextWithoutConfig), not on the
	// one the working directory is in.
	scope := env.Cwd
	if options.Identifier == "" && env.ConfigPath != "" {
		var err error
		if scope, err = oldPinConfigRoot(env); err != nil {
			return oldPinPlan{}, refuseRemove(target, lookupReason(err, pinCommand), err)
		}
	}
	reg := registry.New(registry.Options{
		ControlHome: controlHome, Root: scope, Runner: env.Runner, Logger: env.Logger,
		CommandName: env.CommandName, Invocation: env.Invocation, UserHome: userHome, Environ: env.Environ,
	})
	uuid, root, found, err := oldPinTarget(ctx, reg, env, options, scope, userHome)
	if err != nil {
		return oldPinPlan{}, refuseRemove(target, lookupReason(err, pinCommand), err)
	}
	flags := []string{}
	if options.Yes {
		flags = append(flags, "--yes")
	}
	if !found {
		// As typed: the old binary reads --domain and --config itself.
		if options.Domain != "" {
			flags = append(flags, "--domain", options.Domain)
		}
		if env.ConfigPath != "" {
			flags = append(flags, "--config", env.ConfigPath)
		}
		return oldPinPlan{argv: oldPinArgs(env, flags, options.Identifier)}, nil
	}

	var main string
	if root != "" {
		main, err = reg.Identities.MainWorktree(ctx, root)
	}
	if root == "" || err != nil {
		return oldPinPlan{}, refuseRemove(target, fmt.Sprintf("this pin is from a 0.1.x release, which runs from the repository's main worktree, and treerig cannot find the main worktree of %s (%s). Pin a newer release with %s.",
			target, oldPinReason(root, err), pinCommand), err)
	}
	config := env.ConfigPath
	switch {
	case config != "":
		// Read against the physical working directory it was typed in
		// (env.Cwd is the kernel's, not $PWD's), before the directory changes.
		if !filepath.IsAbs(config) {
			config = filepath.Join(env.Cwd, config)
		}
	default:
		config = filepath.Join(main, brand.ConfigFile)
		if info, statErr := os.Stat(config); statErr != nil || !info.Mode().IsRegular() {
			return oldPinPlan{}, refuseRemove(target, fmt.Sprintf("this pin is from a 0.1.x release, which reads a %s, and the main worktree %s has none. Pass --config <file>, or pin a newer release with %s.",
				brand.ConfigFile, text.Printable(main), pinCommand), nil)
		}
	}
	plan := oldPinPlan{dir: main, argv: oldPinArgs(env, append(flags, "--config", config), uuid)}
	for _, variable := range []struct{ name, value string }{{brand.HomeEnv, home}, {brand.ControlHomeEnv, controlHome}} {
		if slices.ContainsFunc(env.Environ, func(entry string) bool { return strings.HasPrefix(entry, variable.name+"=") }) {
			plan.set = append(plan.set, [2]string{variable.name, variable.value})
		}
	}
	plan.set = append(plan.set, [2]string{"PWD", main})
	return plan, nil
}

// withOldPinEnviron is environ with each of plan's variables set, replacing
// every entry of the same name.
func withOldPinEnviron(environ []string, set [][2]string) []string {
	out := make([]string, 0, len(environ)+len(set))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(set, func(pair [2]string) bool { return pair[0] == name }) {
			out = append(out, entry)
		}
	}
	for _, pair := range set {
		out = append(out, pair[0]+"="+pair[1])
	}
	return out
}

// oldPinTarget resolves what the user named, or the worktree they run in when
// they named none, to a registered worktree: its UUID, the directory its index
// card recorded, and whether there was one at all. An error is a name that is
// ambiguous or a state treerig cannot read (a corrupt record, Git failing),
// which the user fixes; only a directory outside every repository, or one that
// never registered, is "not found" for a bare `worktree remove`.
func oldPinTarget(ctx context.Context, reg *registry.Registry, env *Env, options RemoveOptions, scope, userHome string) (uuid, root string, found bool, err error) {
	if options.Identifier == "" {
		if _, _, inside, err := reg.Identities.Repository(ctx, scope); err != nil || !inside {
			// Outside every repository the old binary says so itself.
			return "", "", false, err
		}
		current, err := reg.Current(ctx)
		if err != nil {
			return "", "", false, err
		}
		if current == nil {
			// In a repository that never registered this worktree.
			return "", "", false, nil
		}
		return current.WorktreeID, current.Root, true, nil
	}
	resolved, err := reg.Resolve(ctx, options.Identifier, registry.NameOptions{Domain: options.Domain, Cwd: env.Cwd, Home: userHome})
	switch {
	case err == nil:
		return resolved.Record.WorktreeID, resolved.Root, true, nil
	case errors.Is(err, registry.ErrNoWorktree):
		// Absent only if no record is unreadable: a damaged one is left out
		// of the scan, and may be the very worktree that was named.
		return "", "", false, unreadableRecords(reg.ControlHome, options.Identifier)
	}
	return "", "", false, err
}

// oldPinConfigRoot is the directory the removal would take the repository from
// when --config names a file: the loaded config's root, or the file's own
// directory when it cannot be loaded. A file that is not there is an error, as
// it is for the removal.
func oldPinConfigRoot(env *Env) (string, error) {
	file := env.ConfigPath
	if !filepath.IsAbs(file) {
		file = filepath.Join(env.Cwd, file)
	}
	loaded, err := config.Load(file)
	switch {
	case err == nil:
		return loaded.Root, nil
	case errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	return filepath.Dir(filepath.Clean(file)), nil
}

// unreadableRecords is nil unless the registry holds records treerig cannot
// read and name could be one of them: a UUID names its own file, any other
// name could be any.
func unreadableRecords(controlHome, name string) error {
	scan, err := registry.ScanRegistrations(controlHome)
	if err != nil {
		return err
	}
	for _, problem := range scan.Problems {
		if registry.IsUUID(name) && !strings.EqualFold(strings.TrimSuffix(filepath.Base(problem.File), ".json"), name) {
			continue
		}
		return fmt.Errorf("treerig cannot tell whether %s is registered, because the registry has an unreadable record, %s: %s",
			text.Printable(name), text.Printable(problem.File), text.OneLine(problem.Reason, 200))
	}
	return nil
}

// lookupReason is a refusal's reason for a target that could not be looked up,
// ending in the next step like the other refusals.
func lookupReason(err error, pinCommand string) string {
	return strings.TrimSuffix(text.Printable(err.Error()), ".") + ". Pin a newer release with " + pinCommand + "."
}

// oldPinArgs is `worktree remove` with flags and the one name, which a hyphen
// does not turn into a flag.
func oldPinArgs(env *Env, flags []string, name string) []string {
	argv := append([]string{env.Args[0], "worktree", "remove"}, flags...)
	if name == "" {
		return argv
	}
	if strings.HasPrefix(name, "-") {
		argv = append(argv, "--")
	}
	return append(argv, name)
}

// oldPinReason says why the main worktree was not found.
func oldPinReason(root string, err error) string {
	if root == "" {
		return "no directory was ever recorded for it"
	}
	if errors.Is(err, registry.ErrNoMainWorktree) {
		return "its repository has none: it is bare, or keeps its git directory elsewhere"
	}
	return "the directory recorded for it cannot be read: " + text.OneLine(reasonWithoutPath(err), 200)
}
