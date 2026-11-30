package verbs_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func (w *world) list(rows ...snapshot.Row) {
	w.snap = snapshot.New("test", map[triage.Section][]snapshot.Row{triage.SectionActive: rows}, snapshot.SortDefault)
}

func openPR(base string) state.PullRequest {
	return state.PullRequest{URL: "https://github.com/o/r/pull/2", State: state.PRStateOpen, BaseRef: base}
}

func TestDiffOpensRexdiffBesideTheAgent(t *testing.T) {
	merged := openPR("feat-local")
	merged.State = state.PRStateMerged
	cases := []struct {
		name   string
		status triage.Status
		dirty  bool
		prs    []state.PullRequest
		want   verbs.Diff
	}{
		{name: "after a turn, the last turn", status: triage.StatusIdle, dirty: true, want: verbs.Diff{Scope: verbs.ScopeLastTurn}},
		{name: "done counts as after a turn", status: triage.StatusDone, want: verbs.Diff{Scope: verbs.ScopeLastTurn}},
		{name: "at work with edits, the uncommitted ones", status: triage.StatusWorking, dirty: true, want: verbs.Diff{Scope: verbs.ScopeUncommitted}},
		{name: "at work on a clean tree, the branch", status: triage.StatusWorking, want: verbs.Diff{Scope: verbs.ScopeBranch}},
		{
			name: "against the open pull request's base", status: triage.StatusBlocked, prs: []state.PullRequest{openPR("feat-local")},
			want: verbs.Diff{Scope: verbs.ScopeBranch, Base: "feat-local"},
		},
		{
			name: "a base only origin has", status: triage.StatusWorking, prs: []state.PullRequest{openPR("feat-remote")},
			want: verbs.Diff{Scope: verbs.ScopeBranch, Base: "origin/feat-remote"},
		},
		{name: "a base git doesn't know is left to rexdiff", status: triage.StatusWorking, prs: []state.PullRequest{openPR("gone")}, want: verbs.Diff{Scope: verbs.ScopeBranch}},
		{name: "a merged pull request's base is not the branch's", status: triage.StatusWorking, prs: []state.PullRequest{merged}, want: verbs.Diff{Scope: verbs.ScopeBranch}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.inbox.Rexdiff = "/opt/bin/rexdiff"
			repo := newRepo(t)
			git(t, repo, "branch", "feat-local")
			git(t, repo, "update-ref", "refs/remotes/origin/feat-remote", "HEAD")
			if c.dirty {
				require.NoError(t, os.WriteFile(filepath.Join(repo, "new.txt"), []byte("x"), 0o600))
			}
			block := w.launch(t, "a1", state.Record{Dir: repo}, true)
			w.list(snapshot.Row{Key: "a1", Launched: true, Status: c.status, PullRequests: c.prs})

			_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

			require.NoError(t, err)
			require.Equal(t, c.want, got)
			beside := w.rex.Beside()
			require.Len(t, beside, 1)
			want := []string{"/opt/bin/rexdiff", "-agent", block, "-scope", c.want.Scope}
			if c.want.Base != "" {
				want = append(want, "-base", c.want.Base)
			}
			require.Equal(t, append(want, repo), beside[0].Command)
			require.Equal(t, block, beside[0].BlockID)
			require.Equal(t, repo, beside[0].Dir)
			require.Equal(t, rex.DiffLabel, beside[0].Label)
			require.Equal(t, []string{rex.AgentLabel("a1"), rex.DiffLabel}, w.labels(t))
			require.Len(t, w.rex.Shown(), 1)
			require.NotEqual(t, block, w.rex.Shown()[0], "the rexdiff is shown, not the agent")
		})
	}
}

func TestDiffUsesTheRememberedPullRequestsBeforeTheWatcherListsThem(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	git(t, repo, "branch", "feat-local")
	w.launch(t, "a1", state.Record{Dir: repo}, true)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.MergePullRequests("a1", []state.PullRequest{openPR("feat-local")})
		return nil
	}))

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, verbs.Diff{Scope: verbs.ScopeBranch, Base: "feat-local"}, got)
	require.Equal(t, "rexdiff", w.rex.Beside()[0].Command[0], "with no path set, the pane's PATH finds it")
}

func TestDiffOnAFoundAgentUsesItsDirectory(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	block := w.tab(t, "claude", "")
	w.list(snapshot.Row{Key: block, Label: "claude", Dir: repo, Status: triage.StatusIdle, RexSession: w.session, RexBlock: block})

	a, got, err := w.inbox.Diff(t.Context(), verbs.Target{Block: block})

	require.NoError(t, err)
	require.Equal(t, "claude", a.Name)
	require.Equal(t, verbs.ScopeLastTurn, got.Scope)
	require.Equal(t, repo, w.rex.Beside()[0].Dir)
}

func TestDiffShowsTheRexdiffAlreadyBesideTheAgent(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, false)
	window, err := w.rex.AddWindow(w.session, "a1")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)
	open, err := w.rex.AddBlock(w.session, window, rex.DiffLabel)
	require.NoError(t, err)

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.True(t, got.Existing)
	require.Empty(t, w.rex.Beside())
	require.Equal(t, []string{open}, w.rex.Shown())
}

func TestDiffRefuses(t *testing.T) {
	t.Run("an agent with no block", func(t *testing.T) {
		w := newWorld(t)
		w.launch(t, "a1", state.Record{}, false)
		_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
		require.ErrorContains(t, err, "a1 has no block to diff beside")
	})
	t.Run("a directory outside git", func(t *testing.T) {
		w := newWorld(t)
		w.launch(t, "a1", state.Record{}, true)
		_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
		require.ErrorContains(t, err, "reading the git status")
		require.Empty(t, w.rex.Beside())
	})
}
