package cli

import (
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/unix"

	"github.com/sofired/treerig/internal/commands"
	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/lifecycle"
	"github.com/sofired/treerig/internal/logger"
	"github.com/sofired/treerig/internal/releasefetch"
	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/run/osrun"
)

// newRunner builds the runner every leaf action gets as commands.Env.Runner.
// MainProcess sets it once, at process start, to the real osrun runner; Main
// leaves it alone, so a test that wants real subprocesses sets it in TestMain.
var newRunner func(environ []string) run.Runner

// routeClient is the HTTP client `up` and `route add` wait on a router with
// (commands.Env.RouteClient). MainProcess sets it once, at process start; Main
// leaves it nil, so no in-process test sends a request to a router and the
// wait is skipped there. A redirect is an answer, so none is followed.
var routeClient *http.Client

// newRouteClient builds the client MainProcess puts in routeClient: a
// transport of its own, so no proxy from the environment is used for a
// loopback request and no connection outlives its request, and a dial that
// gives up quickly.
func newRouteClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext:       (&net.Dialer{Timeout: routeDialTimeout}).DialContext,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// routeDialTimeout is how long a connection to the router may take to open.
const routeDialTimeout = 2 * time.Second

// envBuilder returns a program.buildEnv closure: everything it closes
// over is fixed for the whole invocation except configPath, which is only
// known once --config has been parsed (see program.env). args is argv as
// cli.Main received it, program path included — commands.Env.Args, which
// `remove`'s teardown gate (#146) hands unchanged to the pinned
// binary it runs instead, and its --dev-teardown relocation (#7) to the
// standalone copy. executable and execFn become
// commands.Env's own Executable and Exec unchanged — nil from Main, so
// the gate and relocation are always skipped there; real from MainProcess, cmd/treerig's
// own entry point, the only caller allowed to let a verb replace this
// process's image. releases becomes commands.Env.Releases the same way: nil
// from Main, so no in-process test reaches the network.
func envBuilder(commandName, invocation string, console *logger.Console, getenv layout.Getenv, environ []string, stdin io.Reader, stderr io.Writer, life *lifecycle.Lifecycle, args []string, executable func() (string, error), execFn func(argv0 string, argv, envv []string) error, releases releasefetch.Fetcher, passwdHome string) func(configPath string) (*commands.Env, error) {
	return func(configPath string) (*commands.Env, error) {
		cwd, err := layout.PhysicalWd()
		if err != nil {
			return nil, err
		}
		var runner run.Runner
		if newRunner != nil {
			runner = newRunner(environ)
		}
		var chdir func(string) error
		if execFn != nil {
			chdir = os.Chdir
		}
		env := &commands.Env{
			CommandName: commandName,
			Invocation:  invocation,
			Logger:      console,
			Getenv:      getenv,
			Environ:     environ,
			OS:          runtime.GOOS,
			Arch:        runtime.GOARCH,
			Args:        args,
			Cwd:         cwd,
			ConfigPath:  configPath,
			Runner:      runner,
			Lifecycle:   life,
			Stdin:       stdin,
			Stderr:      stderr,
			StdinIsTTY:  stdinIsTTY(),
			StderrIsTTY: stderrIsTTY(),
			Executable:  executable,
			Exec:        execFn,
			Chdir:       chdir,
			Releases:    releases,
			PasswdHome:  passwdHome,
		}
		// Nil unless stdin is a file, and then on its descriptor, which is the
		// one the prompt reads from.
		env.DiscardInput = discardInputOf(stdin)
		// Set apart: a nil *http.Client in the interface field is not nil.
		if routeClient != nil {
			env.RouteClient = routeClient
		}
		return env, nil
	}
}

// discardInputOf is commands.Env.DiscardInput for stdin: the terminal flush
// on the descriptor the prompt reads from, when stdin is a file, and nil for
// any other reader, which has no terminal queue to flush. cli.Main's in-process
// tests hand it strings.Readers, so only cmd/treerig's os.Stdin gets one.
func discardInputOf(stdin io.Reader) func() error {
	file, ok := stdin.(*os.File)
	if !ok || file == nil {
		return nil
	}
	return func() error {
		conn, err := file.SyscallConn()
		if err != nil {
			return err
		}
		var flushErr error
		if err := conn.Control(func(fd uintptr) { flushErr = osrun.DiscardInput(int(fd)) }); err != nil {
			return err
		}
		return flushErr
	}
}

// osExec is commands.Env.Exec's production implementation: it replaces this
// process's image with the program at path (remove's pinned teardown
// binary, #146, or its standalone copy, #7), handing it argv and envv unchanged. golang.org/x/sys/unix.Exec wraps the
// same execve(2) internal/lock already relies on surviving fork and exec for
// an inherited lock descriptor. On success it never returns.
func osExec(path string, argv, envv []string) error { return unix.Exec(path, argv, envv) }
