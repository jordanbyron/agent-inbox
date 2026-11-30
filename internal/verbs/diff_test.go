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

func pullRequest(n int, st state.PRState, head, base string) state.PullRequest {
	return state.PullRequest{URL: "https://github.com/o/r/pull/" + string(rune('0'+n)), Number: n, State: st, HeadRef: head, BaseRef: base}
}

func stackedRepo(t *testing.T) string {
	t.Helper()
	repo := newRepo(t)
	git(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	git(t, repo, "checkout", "--quiet", "-b", "feat-1")
	git(t, repo, "commit", "--quiet", "--allow-empty", "-m", "layer 1")
	git(t, repo, "update-ref", "refs/remotes/origin/feat-1", "HEAD")
	git(t, repo, "branch", "only-local")
	git(t, repo, "checkout", "--quiet", "-b", "feat-2")
	return repo
}

func TestDiffOpensRexdiffBesideTheAgent(t *testing.T) {
	open, draft, merged := state.PRStateOpen, state.PRStateDraft, state.PRStateMerged
	cases := []struct {
		name  string
		dirty bool
		prs   []state.PullRequest
		want  verbs.Diff
	}{
		{name: "a clean tree, the branch", want: verbs.Diff{Scope: verbs.ScopeBranch}},
		{name: "edits, the uncommitted ones", dirty: true, want: verbs.Diff{Scope: verbs.ScopeUncommitted}},
		{
			name: "a stacked pull request, against origin's copy of the layer below", prs: []state.PullRequest{pullRequest(2, open, "feat-2", "feat-1")},
			want: verbs.Diff{Scope: verbs.ScopeBranch, Base: "origin/feat-1"},
		},
		{
			name: "a base only the local repository has", prs: []state.PullRequest{pullRequest(2, draft, "feat-2", "only-local")},
			want: verbs.Diff{Scope: verbs.ScopeBranch, Base: "only-local"},
		},
		{
			name: "the default branch is left to rexdiff, so its picker stays free", prs: []state.PullRequest{pullRequest(2, open, "feat-2", "main")},
			want: verbs.Diff{Scope: verbs.ScopeBranch},
		},
		{
			name: "the pull request from the checked-out branch, not the first", prs: []state.PullRequest{
				pullRequest(1, open, "feat-1", "only-local"), pullRequest(2, open, "feat-2", "feat-1"),
			},
			want: verbs.Diff{Scope: verbs.ScopeBranch, Base: "origin/feat-1"},
		},
		{name: "a base git doesn't know", prs: []state.PullRequest{pullRequest(2, open, "feat-2", "gone")}, want: verbs.Diff{Scope: verbs.ScopeBranch}},
		{name: "a merged pull request", prs: []state.PullRequest{pullRequest(2, merged, "feat-2", "feat-1")}, want: verbs.Diff{Scope: verbs.ScopeBranch}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.inbox.Rexdiff = "/opt/bin/rexdiff"
			repo := stackedRepo(t)
			if c.dirty {
				require.NoError(t, os.WriteFile(filepath.Join(repo, "new.txt"), []byte("x"), 0o600))
			}
			block := w.launch(t, "a1", state.Record{Dir: repo}, true)
			w.list(snapshot.Row{Key: "a1", Launched: true, Status: triage.StatusIdle, PullRequests: c.prs})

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
			shown := w.rex.Shown()
			require.Len(t, shown, 1)
			require.Equal(t, w.state(t).Diffs["a1"], shown[0], "the rexdiff is shown and remembered")
			require.NotEqual(t, block, shown[0])
		})
	}
}

func TestDiffUsesTheRememberedPullRequestsBeforeTheWatcherListsThem(t *testing.T) {
	w := newWorld(t)
	repo := stackedRepo(t)
	w.launch(t, "a1", state.Record{Dir: repo}, true)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.MergePullRequests("a1", []state.PullRequest{pullRequest(2, state.PRStateOpen, "feat-2", "feat-1")})
		return nil
	}))

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, verbs.Diff{Scope: verbs.ScopeBranch, Base: "origin/feat-1"}, got)
	require.Equal(t, "rexdiff", w.rex.Beside()[0].Command[0], "with no path set, the pane's PATH finds it")
}

func TestDiffOnAFoundAgentUsesItsDirectory(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	block := w.tab(t, "claude", "")
	w.list(snapshot.Row{Key: block, Label: "claude", Dir: repo, RexSession: w.session, RexBlock: block})

	a, _, err := w.inbox.Diff(t.Context(), verbs.Target{Block: block})

	require.NoError(t, err)
	require.Equal(t, "claude", a.Name)
	require.Equal(t, repo, w.rex.Beside()[0].Dir)
	require.NotEmpty(t, w.state(t).Diffs[block])
}

func TestDiffShowsTheRexdiffItOpenedLast(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Dir: newRepo(t)}, true)
	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
	require.NoError(t, err)
	opened := w.state(t).Diffs["a1"]

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.True(t, got.Existing)
	require.Len(t, w.rex.Beside(), 1)
	require.Equal(t, []string{opened, opened}, w.rex.Shown())
}

// rexdiff labels its own block and never takes the label back, so a shell
// that once ran it looks like one.
func TestDiffIgnoresAPaneLabeledRexdiffThatItDidNotOpen(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Dir: newRepo(t)}, false)
	window, err := w.rex.AddWindow(w.session, "a1")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, "rexdiff")
	require.NoError(t, err)

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.False(t, got.Existing)
	require.Len(t, w.rex.Beside(), 1)
}

func TestSettlingClosesTheRexdiffWithTheTab(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Dir: newRepo(t)}, true)
	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
	require.NoError(t, err)

	_, err = w.inbox.Settle(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Empty(t, w.labels(t), "the whole tab closed")
}

func TestDiffRefuses(t *testing.T) {
	t.Run("an agent with no block", func(t *testing.T) {
		w := newWorld(t)
		w.launch(t, "a1", state.Record{}, false)
		_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
		require.ErrorContains(t, err, "a1 has no block to diff beside")
	})
	t.Run("a directory outside git, whatever the agent's status", func(t *testing.T) {
		for _, status := range []triage.Status{triage.StatusIdle, triage.StatusWorking} {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{}, true)
			w.list(snapshot.Row{Key: "a1", Launched: true, Status: status})
			_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"})
			require.ErrorContains(t, err, "reading the git status")
			require.Empty(t, w.rex.Beside())
		}
	})
}
