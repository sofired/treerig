package procid

import (
	"slices"
	"testing"
)

func TestMarked(t *testing.T) {
	const project = "treerig-0123456789abcdef01234567"
	const worktree = "2b41d9d4-ed88-49c1-be9c-5439bdf6a431"
	markers := Markers{Project: project, WorktreeID: worktree}

	t.Run("finds this worktree's processes by whole project token or exact environment marker only", func(t *testing.T) {
		scanned := []Proc{
			{PID: 1, Args: []string{"docker", "compose", "--project-name", project, "up"}},
			{PID: 2, Args: []string{"sh", "seed.sh"}, Env: []string{"TREERIG_WORKTREE_ID=" + worktree}, EnvRead: true},
			{PID: 3, Args: []string{"docker", "exec", "x"}, Env: []string{"COMPOSE_PROJECT_NAME=" + project}, EnvRead: true},
			{PID: 4, Args: []string{"docker", "compose", "--project-name", project + "0"}},
			{PID: 5, Args: []string{"--project-name=" + project}},
			{PID: 6, Args: []string{"sh"}, Env: []string{"TREERIG_WORKTREE_ID=" + worktree + "x", "OTHER=1"}, EnvRead: true},
			{PID: 7, Args: []string{"sh"}},
		}
		got := Marked(scanned, markers)
		want := []int{1, 2, 3}
		if len(got) != len(want) {
			t.Fatalf("got %v", got)
		}
		for i, p := range got {
			if p.PID != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	})

	t.Run("looks for no marker left empty", func(t *testing.T) {
		scanned := []Proc{
			// sshd's rewritten process title, read through kern.procargs2.
			{PID: 1, Args: []string{"sshd-session: runner@notty", "", ""}},
			{PID: 2, Args: []string{"sh"}, Env: []string{"COMPOSE_PROJECT_NAME="}, EnvRead: true},
			{PID: 3, Args: []string{"sh"}, Env: []string{"TREERIG_WORKTREE_ID="}, EnvRead: true},
			{PID: 4, Args: []string{"sh"}, Env: []string{"TREERIG_WORKTREE_ID=" + worktree}, EnvRead: true},
			{PID: 5, Args: []string{"docker", "compose", "-p", project, ""}},
		}
		for _, tc := range []struct {
			markers Markers
			want    []int
		}{
			{Markers{WorktreeID: worktree}, []int{4}},
			{Markers{Project: project}, []int{5}},
			{Markers{}, nil},
		} {
			var got []int
			for _, p := range Marked(scanned, tc.markers) {
				got = append(got, p.PID)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Marked(%+v) = %v, want %v", tc.markers, got, tc.want)
			}
		}
	})
}
