package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sofired/treerig/internal/backupstore"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/clierr"
	"github.com/sofired/treerig/internal/config"
	"github.com/sofired/treerig/internal/files"
	"github.com/sofired/treerig/internal/hooks"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry"
	"github.com/sofired/treerig/internal/text"
	"github.com/sofired/treerig/internal/worktree"
)

// incompleteMarker is the file `backup` writes into a bundle before its hook
// runs and removes when the hook exits zero, so a bundle that a failed or
// interrupted backup left behind is never taken for a finished one:
// `restore` refuses a directory that holds it.
const incompleteMarker = ".incomplete"

// BackupOptions are `backup`'s arguments.
type BackupOptions struct {
	// Dir is the bundle directory; empty means a timestamped directory in the
	// backup store under the treerig root (see prepareDefaultBundle).
	Dir string
	// Now is the clock the default directory's name is taken from; nil means
	// time.Now.
	Now func() time.Time
}

// RestoreOptions are `restore`'s arguments.
type RestoreOptions struct {
	// Dir is the bundle directory to restore from; it must already exist.
	Dir string
}

// Backup is `backup`: the project's backup hook, run against this registered
// worktree with a bundle directory as its first argument.
func Backup(ctx context.Context, env *Env, opts BackupOptions) error {
	cctx, err := Context(env)
	if err != nil {
		return err
	}
	return BackupWithContext(ctx, cctx, opts)
}

// Restore is `restore`: the project's restore hook, run against this
// registered worktree with an existing bundle directory as its first argument.
func Restore(ctx context.Context, env *Env, opts RestoreOptions) error {
	cctx, err := Context(env)
	if err != nil {
		return err
	}
	return RestoreWithContext(ctx, cctx, opts)
}

// BackupWithContext is `backup`, operating directly on a CommandContext.
//
// The bundle directory is created, or an empty existing one used; a
// directory that holds anything is refused, so a second backup can never be
// mixed into the first. With no directory given it is
// <treerig root>/backups/<worktree UUID>/<UTC timestamp>, a private (0700)
// place that `remove`, which deletes the worktree's home, does not reach; a
// manifest beside it records where it came from (docs/design/state.md, "The
// backup store"). The command says where the bundle went.
func BackupWithContext(ctx context.Context, cctx *CommandContext, opts BackupOptions) error {
	return runBundleHook(ctx, cctx, config.Backup, opts.Dir, opts.Now)
}

// RestoreWithContext is `restore`, operating directly on a CommandContext.
// The bundle directory must exist; what is in it is the hook's business. A
// bundle in the backup store is looked up in its manifest first, which says
// what it is a backup of; a manifest from a newer treerig refuses the restore
// before the hook.
func RestoreWithContext(ctx context.Context, cctx *CommandContext, opts RestoreOptions) error {
	if opts.Dir == "" {
		return clierr.Newf("Restore needs a bundle directory: %s restore <dir>.", cctx.CommandName)
	}
	return runBundleHook(ctx, cctx, config.Restore, opts.Dir, nil)
}

// runBundleHook runs stage (backup or restore) for this registered worktree.
//
// It refuses, before taking any lock, when the stage is not configured or the
// worktree is not registered. It then holds the worktree's operation lock, as
// `up` does while its hooks run, and under it re-reads the registration (the
// hook is given the domain and ports as they are now, not as they were before
// a wait for the lock), checks that the worktree has a running service (the
// hooks talk to the services: a dump needs the database up, and a restore
// needs somewhere to load into) and prepares the bundle directory, so a
// refused command leaves nothing behind. The hook goes through
// hooks.RunHook, the runner `up` uses, so its environment, working
// directory, signal handling and exit status are the same: a failing hook's
// own exit code is this command's.
func runBundleHook(ctx context.Context, cctx *CommandContext, stage config.HookStage, dir string, now func() time.Time) error {
	cfg := cctx.Loaded.Config
	if !hooks.Configured(cfg.Hooks, stage) {
		return clierr.Newf("No %s hook is configured: add %s under [hooks] in %s.", stage, stage, brand.ConfigFile)
	}
	registration, err := cctx.requireRegistration(ctx)
	if err != nil {
		return err
	}
	ref := toRef(registration.RegisteredWorktree)
	host := layout.WorktreeHost(ref.Slug, registration.Domain)
	store := cctx.Registry.Store(ref.RepositoryID)
	runtime := cctx.RuntimeFor(cfg.LabelNamespace(), &registration.RegisteredWorktree, cctx.RouterPort)

	locking := *cctx
	locking.Invocation = strings.Join([]string{cctx.CommandName, string(stage)}, " ")
	var bundle string
	var prepared preparedBundle
	err = locking.mutate(ctx, ref, host, false, func(ctx context.Context) error {
		// The lock may have been held by someone else for minutes while this
		// waited: a `remove` can have finished in between, and an
		// `up` can have moved the worktree's domain or ports.
		found, err := store.Find(ref.WorktreeID)
		if err != nil {
			return err
		}
		if found == nil {
			return clierr.Newf("%s was removed while '%s %s' was waiting for its lock; run '%s up' first.",
				host, cctx.CommandName, stage, cctx.CommandName)
		}
		host = layout.WorktreeHost(ref.Slug, found.Domain)
		statuses, err := runtime.Status(ctx, ref)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			return clierr.Wrap(fmt.Sprintf("Could not read the state of %s's services; is the Docker daemon running? '%s doctor' can explain", host, cctx.CommandName), err)
		}
		if !anyRunning(statuses) {
			return clierr.Newf("%s has no running service, and the %s hook needs one. Run '%s up' first.",
				host, stage, cctx.CommandName)
		}
		prepared, err = prepareBundle(cctx, stage, ref, dir, now)
		if err != nil {
			return err
		}
		bundle = prepared.path
		if stage == config.Backup {
			if err := os.WriteFile(filepath.Join(bundle, incompleteMarker), nil, 0o600); err != nil {
				prepared.discard()
				return clierr.Wrap(fmt.Sprintf("Could not mark %s as incomplete", bundle), err)
			}
		}
		// The repository's path is settled before the hook runs, while the
		// worktree's Git state is as the backup found it.
		var repository string
		var repositoryErr error
		if prepared.name != "" {
			repository, repositoryErr = mainWorktreePath(ctx, cctx, registration.Root)
		}
		hctx := hooks.HookContext{
			Source: worktree.EnvironmentSource{
				ProjectName: cfg.Project.Name,
				// The registered domain, not the config's: a hook addresses
				// the hostname that is actually routed.
				Domain:      found.Domain,
				ControlHome: cctx.ControlHome,
				ConfigFile:  cctx.Loaded.File,
				ProjectRoot: cctx.Loaded.Root,
			},
			Ref: ref, Hooks: cfg.Hooks, Logger: cctx.Logger, Progress: cctx.Progress, Runner: cctx.Runner, Environ: cctx.Environ, ComposeFile: cctx.ComposeFile(),
			// The same routes as `up`'s hooks and every Compose call: services
			// and host routes (#177).
			Routes: routesOf(cfg, ref.Slug, found.Domain, cctx.RouterPort, found.Ports, found.HostRoutes).All(),
			Shared: sharedAddrs(cctx, ref.RepositoryID),
		}
		_, hookErr := hooks.RunHook(ctx, stage, hctx, hooks.RunOptions{Argument: &bundle})
		if stage != config.Backup {
			return hookErr
		}
		if hookErr != nil {
			if prepared.discard() {
				return hookErr
			}
			if prepared.name != "" {
				cctx.Logger.Warn(fmt.Sprintf("%s holds a partial backup, marked %s; '%s restore' refuses it. It has no manifest and nothing else refers to it, so it is safe to delete.",
					text.Printable(bundle), incompleteMarker, cctx.CommandName))
				return hookErr
			}
			cctx.Logger.Warn(fmt.Sprintf("%s may hold a partial backup, marked %s; '%s restore' refuses it. Delete it, or give the next backup another directory.",
				bundle, incompleteMarker, cctx.CommandName))
			return hookErr
		}
		if err := os.Remove(filepath.Join(bundle, incompleteMarker)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return clierr.Wrap(fmt.Sprintf("The backup hook succeeded, but %s could not be removed from %s, so restore will refuse it", incompleteMarker, bundle), err)
		}
		writeManifest(cctx, registration, found.Slug, prepared, repository, repositoryErr)
		return nil
	})
	if err != nil {
		return err
	}
	if stage == config.Backup {
		// The path alone is the result, so `dir=$(treerig backup)` gets it:
		// the hook's own output went to stderr.
		cctx.Logger.Output(text.Printable(bundle))
		cctx.Logger.Info(fmt.Sprintf("Backed up %s to %s.", host, bundle))
	} else {
		cctx.Logger.Info(fmt.Sprintf("Restored %s from %s.", host, bundle))
	}
	return nil
}

// anyRunning reports whether at least one service is running. A container
// failing its health check is still running, and a hook can still run in it.
func anyRunning(statuses []worktree.ServiceStatus) bool {
	for _, status := range statuses {
		if status.State == worktree.Running || status.State == worktree.Unhealthy {
			return true
		}
	}
	return false
}

// preparedBundle is a bundle directory made ready for its hook.
type preparedBundle struct {
	// path is the absolute directory the hook is handed.
	path string
	// store and name are set for a bundle in the backup store: the layout it
	// is in and its directory's name, which the manifest records.
	store layout.BackupStore
	name  string
	// takenAt is the time the name was taken from; set with name.
	takenAt time.Time
	// created reports that backup made path itself, so a failure that wrote
	// nothing can take it away again.
	created bool
}

// discard undoes a backup that wrote nothing: it removes the marker, and the
// directory too when treerig created it. It reports whether the directory is
// clean, that is, whether it held nothing of the hook's; a directory that
// holds anything keeps its marker.
func (b preparedBundle) discard() bool {
	entries, err := os.ReadDir(b.path)
	if err != nil {
		return false
	}
	switch {
	case len(entries) == 0:
	case len(entries) == 1 && entries[0].Name() == incompleteMarker:
		if os.Remove(filepath.Join(b.path, incompleteMarker)) != nil {
			return false
		}
	default:
		return false
	}
	if b.created {
		_ = os.Remove(b.path)
	}
	return true
}

// prepareDefaultBundle makes the bundle directory of a backup that was given
// none: the next free name in the worktree's directory of the backup store,
// whose directories are made and checked first. The path is checked as
// printable before anything is created, as an explicit directory's is.
func prepareDefaultBundle(cctx *CommandContext, ref worktree.Ref, now func() time.Time) (preparedBundle, error) {
	var bundle preparedBundle
	if cctx.Home == "" {
		return bundle, clierr.New("Cannot place the backup: this process has no treerig root to put it under.")
	}
	if now == nil {
		now = time.Now
	}
	bundle.store = layout.BackupStoreLayout(cctx.Home, ref.WorktreeID)
	if text.Printable(bundle.store.WorktreeDir) != bundle.store.WorktreeDir {
		return bundle, clierr.Newf("The bundle directory %q holds a tab, a line break, a control character or a byte that is not UTF-8, so backup could not print its path as it is. Give backup a directory without one.", bundle.store.WorktreeDir)
	}
	if err := refuseStoreInWorktreeHomes(cctx, bundle.store); err != nil {
		return bundle, err
	}
	if err := files.SecureBackupDirectories(bundle.store); err != nil {
		var refusal *clierr.Error
		if errors.As(err, &refusal) {
			return bundle, err
		}
		return bundle, clierr.Wrap(fmt.Sprintf("Could not create or secure %s with mode 0700; give '%s backup' a directory, or set %s to a directory on a file system that supports modes",
			bundle.store.WorktreeDir, cctx.CommandName, brand.HomeEnv), err)
	}
	bundle.takenAt = now().UTC().Truncate(time.Second)
	name, err := backupstore.Create(bundle.store, bundle.takenAt)
	if err != nil {
		return bundle, err
	}
	bundle.name, bundle.path, bundle.created = name, bundle.store.Bundle(name), true
	return bundle, nil
}

// refuseStoreInWorktreeHomes refuses a backup store inside the control home's
// repositories directory, where every worktree's home lives. With
// TREERIG_CONTROL_HOME set, the treerig root can sit inside a worktree's home,
// and `remove` of that worktree would delete the whole store. The usual layout,
// the control home inside the root, and a root that is the control home are
// fine: `remove` deletes a worktree's home and nothing else there. Both paths
// are resolved through the symbolic links of their existing parts first, and the
// check is made before anything is created.
func refuseStoreInWorktreeHomes(cctx *CommandContext, store layout.BackupStore) error {
	homes := layout.ControlLayout(cctx.ControlHome).RepositoriesDir
	resolvedHomes, err := registry.CanonicalPath(homes)
	if err != nil {
		return clierr.Wrap(fmt.Sprintf("Could not resolve %s", homes), err)
	}
	dir, err := registry.CanonicalPath(store.Dir)
	if err != nil {
		return clierr.Wrap(fmt.Sprintf("Could not resolve %s", store.Dir), err)
	}
	relative, err := filepath.Rel(resolvedHomes, dir)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil
	}
	return clierr.Newf("The backup store %s would be inside %s, where the control home keeps worktree homes and '%s remove' deletes them. Move %s out of the control home, or give '%s backup' a directory.",
		text.Printable(store.Dir), text.Printable(homes), cctx.CommandName, brand.HomeEnv, cctx.CommandName)
}

// mainWorktreePath is the main worktree's path for a manifest. A repository
// with no main worktree (a bare one) gives an empty path and no error; any
// other failure gives an empty path and the error, which the manifest's writer
// reports.
func mainWorktreePath(ctx context.Context, cctx *CommandContext, root string) (string, error) {
	repository, err := cctx.Registry.Identities.MainWorktree(ctx, root)
	switch {
	case err == nil:
		return repository, nil
	case errors.Is(err, registry.ErrNoMainWorktree):
		return "", nil
	}
	return "", err
}

// writeManifest writes the manifest of a finished bundle in the backup store,
// beside it. A bundle given as a directory has none. The bundle is whole when
// this runs, so a manifest that cannot be written is a warning that names the
// file, not a failed backup. slug is the worktree's name as the registration
// read under the operation lock holds it, so a rename that finished while the
// backup waited for the lock is recorded; the hook's environment was built
// before the lock and can still carry the old name. repository is the main
// worktree's path, empty for a bare repository; when repositoryErr says it could not be found, the
// manifest is written without it and the warning names the error and the file.
func writeManifest(cctx *CommandContext, registration *registry.WorktreeRegistration, slug string, bundle preparedBundle, repository string, repositoryErr error) {
	if bundle.name == "" {
		return
	}
	file := text.Printable(bundle.store.Manifest(bundle.name))
	manifest := backupstore.Manifest{
		RepositoryID: registration.RepositoryID,
		WorktreeID:   registration.WorktreeID,
		Repository:   repository,
		Slug:         slug,
		TakenAt:      bundle.takenAt.Format(time.RFC3339),
	}
	if err := backupstore.Write(bundle.store, bundle.name, manifest); err != nil {
		cctx.Logger.Warn(text.Printable(fmt.Sprintf("The backup is whole, but its manifest %s could not be written (%v).",
			file, err)))
		return
	}
	if repositoryErr != nil {
		cctx.Logger.Warn(text.Printable(fmt.Sprintf("The manifest %s has no repository path: treerig could not find the main worktree (%v).",
			file, repositoryErr)))
	}
}

// noteKeptBackups says, after a removal, how many default backups of the
// worktree stay in the backup store, which `remove` never reaches. It counts the
// bundle directories there and says nothing when there are none or the
// directory cannot be read.
func noteKeptBackups(cctx *CommandContext, worktreeID string) {
	if cctx.Home == "" {
		return
	}
	store := layout.BackupStoreLayout(cctx.Home, worktreeID)
	entries, err := os.ReadDir(store.WorktreeDir)
	if err != nil {
		return
	}
	kept := 0
	for _, entry := range entries {
		if entry.IsDir() && backupstore.ValidName(entry.Name()) {
			kept++
		}
	}
	switch kept {
	case 0:
	case 1:
		cctx.Logger.Info(fmt.Sprintf("1 backup of this worktree stays in %s; nothing deletes it.", text.Printable(store.WorktreeDir)))
	default:
		cctx.Logger.Info(fmt.Sprintf("%d backups of this worktree stay in %s; nothing deletes them.", kept, text.Printable(store.WorktreeDir)))
	}
}

// checkManifest reads the manifest beside a bundle `restore` was given, when
// the bundle is in the backup store, and says what the backup is of. A bundle
// anywhere else, or from before manifests, has none and the hook runs with no
// notice. A manifest that is missing or does not describe the directory, or
// that belongs to another worktree, is a warning, since the bundle itself is
// all the hook needs; one from a newer treerig is a refusal, because this
// build cannot say what the restore would replace.
func checkManifest(cctx *CommandContext, ref worktree.Ref, bundle string) error {
	found, err := backupstore.Find(cctx.Home, bundle)
	if err != nil {
		return err
	}
	switch {
	case found.Path == "":
	case found.Problem != "":
		cctx.Logger.Warn(text.Printable(fmt.Sprintf("This backup has no usable manifest: %s %s. Restoring it anyway.", found.Path, found.Problem)))
	case found.Manifest.WorktreeID != ref.WorktreeID:
		different := "a different worktree"
		if found.Manifest.Slug == ref.Slug {
			different = "a different worktree with the same slug"
		}
		cctx.Logger.Warn(text.Printable(fmt.Sprintf("This is a backup of %s (%s), not this one. Restoring it replaces this worktree's data.",
			different, found.Manifest.Describe())))
	default:
		cctx.Logger.Info(text.Printable(fmt.Sprintf("Restoring the backup of %s.", found.Manifest.Describe())))
	}
	return nil
}

// prepareBundle resolves the bundle directory the hook is handed and makes it
// ready for stage. A relative dir is taken from the working directory treerig
// was run from, not the project root the hook runs in, so the hook receives
// the directory the user meant. backup creates it (or accepts an empty one),
// or with no dir makes one in the backup store; restore requires it to exist
// already, to be a finished bundle, and says so when it is empty.
func prepareBundle(cctx *CommandContext, stage config.HookStage, ref worktree.Ref, dir string, now func() time.Time) (preparedBundle, error) {
	var bundle preparedBundle
	switch {
	case dir == "" && stage == config.Backup:
		return prepareDefaultBundle(cctx, ref, now)
	case !filepath.IsAbs(dir):
		if cctx.Cwd == "" {
			return bundle, clierr.Newf("Cannot resolve the relative directory %q: this process has no working directory to resolve it from.", dir)
		}
		dir = filepath.Join(cctx.Cwd, dir)
	}
	bundle.path = filepath.Clean(dir)

	// backup prints the bundle's path alone on stdout, for
	// `dir=$(treerig backup)`, so the path must print as it is: one that
	// text.Printable would change (a tab, a line break, a control character,
	// a byte that is not UTF-8) would either reach a terminal raw or be
	// printed as a path that does not exist. Refused before anything is
	// created.
	if stage == config.Backup && text.Printable(bundle.path) != bundle.path {
		return bundle, clierr.Newf("The bundle directory %q holds a tab, a line break, a control character or a byte that is not UTF-8, so backup could not print its path as it is. Give backup a directory without one.", bundle.path)
	}

	if stage == config.Backup {
		// 0700: a bundle holds the worktree's data.
		if err := os.MkdirAll(filepath.Dir(bundle.path), 0o700); err != nil {
			return bundle, clierr.Wrap(fmt.Sprintf("Could not create %s", filepath.Dir(bundle.path)), err)
		}
		switch err := os.Mkdir(bundle.path, 0o700); {
		case err == nil:
			bundle.created = true
			return bundle, nil
		case !errors.Is(err, fs.ErrExist):
			return bundle, clierr.Wrap(fmt.Sprintf("Could not create %s", bundle.path), err)
		}
	}

	info, err := os.Stat(bundle.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return bundle, clierr.Newf("%s does not exist; %s needs an existing bundle directory.", bundle.path, stage)
	case err != nil:
		return bundle, clierr.Wrap(fmt.Sprintf("Could not read %s", bundle.path), err)
	case !info.IsDir():
		return bundle, clierr.Newf("%s is not a directory.", bundle.path)
	}
	empty, err := isEmptyDir(bundle.path)
	if err != nil {
		return bundle, clierr.Wrap(fmt.Sprintf("Could not read %s", bundle.path), err)
	}
	if stage == config.Backup {
		if !empty {
			unfinished := ""
			if _, err := os.Lstat(filepath.Join(bundle.path, incompleteMarker)); err == nil {
				unfinished = fmt.Sprintf(" (it holds a %s marker from an unfinished backup)", incompleteMarker)
			}
			return bundle, clierr.Newf("%s is not empty%s; give '%s backup' a new or empty directory.", bundle.path, unfinished, cctx.CommandName)
		}
		if info.Mode().Perm()&0o077 != 0 {
			cctx.Logger.Warn(fmt.Sprintf("%s is readable by other users (mode %04o), and a backup holds this worktree's data; consider chmod 700.",
				bundle.path, info.Mode().Perm()))
		}
		return bundle, nil
	}
	if _, err := os.Lstat(filepath.Join(bundle.path, incompleteMarker)); err == nil {
		return bundle, clierr.Newf("%s was left incomplete by a backup that did not finish (it holds a %s file). "+
			"Make another backup, or delete that file if you know the bundle is complete.", bundle.path, incompleteMarker)
	}
	if empty {
		cctx.Logger.Warn(fmt.Sprintf("%s is empty, so there is nothing to restore; running the restore hook anyway.", bundle.path))
	}
	return bundle, checkManifest(cctx, ref, bundle.path)
}

// isEmptyDir reports whether the directory at path holds nothing.
func isEmptyDir(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil {
		if errors.Is(err, io.EOF) {
			return true, nil
		}
		return false, err
	}
	return false, nil
}
