package backend

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/run/fakerun"
)

// logsRuntime is a Compose runtime that runs every call through fake, so a
// test reads back the command line and the run.Spec Logs asked for.
func logsRuntime(t *testing.T, fake *fakerun.Runner) *Compose {
	t.Helper()
	runtime, _ := newRuntimeWith(t, newFake(), func(options *Options) { options.Runner = fake })
	return runtime
}

func TestLogs(t *testing.T) {
	ctx := context.Background()

	for _, tc := range []struct {
		name    string
		options LogsOptions
		args    []string
		output  run.Output
		label   string
	}{
		{"nothing set shows all of every service", LogsOptions{}, []string{"logs"}, run.Interactive, "log reader"},
		{"dev's follower", LogsOptions{Follow: true, Tail: LogTail}, []string{"logs", "--follow", "--tail", "100"}, run.Interactive, "log follower"},
		{"a follower of one service", LogsOptions{Follow: true, Services: []string{"api"}}, []string{"logs", "--follow", "api"}, run.Interactive, "log follower"},
		{"services come after every flag", LogsOptions{Services: []string{"api", "worker"}, Tail: 20, NoLogPrefix: true},
			[]string{"logs", "--tail", "20", "--no-log-prefix", "api", "worker"}, run.Interactive, "log reader"},
		{"a capture of one service's last lines", LogsOptions{Services: []string{"worker"}, Tail: 50, NoLogPrefix: true, Capture: true},
			[]string{"logs", "--tail", "50", "--no-log-prefix", "worker"}, run.Capture, "log reader"},
		{"a tail of zero leaves Compose's own default", LogsOptions{Tail: 0}, []string{"logs"}, run.Interactive, "log reader"},
	} {
		t.Run("asks Compose for the flags the options name: "+tc.name, func(t *testing.T) {
			fake := &fakerun.Runner{}

			if _, err := logsRuntime(t, fake).Logs(ctx, ref, tc.options); err != nil {
				t.Fatalf("Logs = %v", err)
			}

			calls := fake.Calls()
			want := append([]string{"compose", "--project-name", project}, tc.args...)
			if len(calls) != 1 || !slices.Equal(calls[0].Args, want) {
				t.Fatalf("calls = %v, want one `docker %s`", fake.Argv(), strings.Join(want, " "))
			}
			if calls[0].Output != tc.output || calls[0].Label != tc.label || !calls[0].AllowFailure {
				t.Fatalf("output %v, label %q, allow failure %v; want %v, %q, true",
					calls[0].Output, calls[0].Label, calls[0].AllowFailure, tc.output, tc.label)
			}
		})
	}

	t.Run("returns what a capture read, and Compose's exit code for the caller to judge", func(t *testing.T) {
		fake := &fakerun.Runner{Handler: func(context.Context, run.Spec) (run.Result, error) {
			return run.Result{Stdout: "boom\n", Stderr: "warning\n", ExitCode: 3}, nil
		}}

		result, err := logsRuntime(t, fake).Logs(ctx, ref, LogsOptions{Tail: 10, Capture: true})

		if err != nil {
			t.Fatalf("Logs = %v, want a non-zero exit returned as the Result", err)
		}
		if result.Stdout != "boom\n" || result.Stderr != "warning\n" || result.ExitCode != 3 {
			t.Fatalf("result = %+v, want the captured output and exit 3", result)
		}
	})

	t.Run("refuses a capture with no tail, and runs nothing", func(t *testing.T) {
		fake := &fakerun.Runner{}

		_, err := logsRuntime(t, fake).Logs(ctx, ref, LogsOptions{Capture: true})

		if err == nil || !strings.Contains(err.Error(), "needs a Tail") {
			t.Fatalf("Logs = %v, want a refusal to capture every container's whole history", err)
		}
		if calls := fake.Calls(); len(calls) != 0 {
			t.Fatalf("calls = %v, want none", fake.Argv())
		}
	})

	t.Run("refuses to capture a follower, and runs nothing", func(t *testing.T) {
		fake := &fakerun.Runner{}

		_, err := logsRuntime(t, fake).Logs(ctx, ref, LogsOptions{Follow: true, Capture: true})

		if err == nil || !strings.Contains(err.Error(), "cannot be captured") {
			t.Fatalf("Logs = %v, want a refusal to capture a follower", err)
		}
		if calls := fake.Calls(); len(calls) != 0 {
			t.Fatalf("calls = %v, want none", fake.Argv())
		}
	})
}
