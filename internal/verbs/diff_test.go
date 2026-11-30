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

			_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")

			require.NoError(t, err)
			require.Equal(t, c.want.Scope, got.Scope)
			require.Equal(t, c.want.Base, got.Base)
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

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")

	require.NoError(t, err)
	require.Equal(t, verbs.ScopeBranch, got.Scope)
	require.Equal(t, "origin/feat-1", got.Base)
	require.Equal(t, "rexdiff", w.rex.Beside()[0].Command[0], "with no path set, the pane's PATH finds it")
}

func TestDiffOnAFoundAgentUsesItsDirectory(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	block := w.tab(t, "claude", "")
	w.list(snapshot.Row{Key: block, Label: "claude", Dir: repo, RexSession: w.session, RexBlock: block})

	a, _, err := w.inbox.Diff(t.Context(), verbs.Target{Block: block}, "")

	require.NoError(t, err)
	require.Equal(t, "claude", a.Name)
	require.Equal(t, repo, w.rex.Beside()[0].Dir)
	require.NotEmpty(t, w.state(t).Diffs[block])
}

func TestDiffShowsTheRexdiffItOpenedLast(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Dir: newRepo(t)}, true)
	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")
	require.NoError(t, err)
	opened := w.state(t).Diffs["a1"]

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")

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

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")

	require.NoError(t, err)
	require.False(t, got.Existing)
	require.Len(t, w.rex.Beside(), 1)
}

func TestSettlingClosesTheRexdiffWithTheTab(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Dir: newRepo(t)}, true)
	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")
	require.NoError(t, err)

	_, err = w.inbox.Settle(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Empty(t, w.labels(t), "the whole tab closed")
}

func subAgentStack(t *testing.T) (main, layer1, layer2 string) {
	t.Helper()
	main = stackedRepo(t)
	git(t, main, "checkout", "--quiet", "-b", "coordinator", "main")
	layer1, layer2 = filepath.Join(tempDir(t), "layer-1"), filepath.Join(tempDir(t), "layer-2")
	git(t, main, "worktree", "add", "--quiet", layer1, "feat-1")
	git(t, main, "worktree", "add", "--quiet", layer2, "feat-2")
	return main, layer1, layer2
}

func TestDiffShowsALayerFromTheSubAgentsWorktree(t *testing.T) {
	stack := []state.PullRequest{
		pullRequest(1, state.PRStateOpen, "feat-1", "main"),
		pullRequest(2, state.PRStateOpen, "feat-2", "feat-1"),
	}
	cases := []struct {
		name     string
		prs      []state.PullRequest
		pick     string
		wantDir  func(main, layer1, layer2 string) string
		wantBase string
		wantPR   int
	}{
		{name: "the upper layer, by number", prs: stack, pick: "#2", wantDir: func(_, _, l2 string) string { return l2 }, wantBase: "origin/feat-1", wantPR: 2},
		{name: "the bottom layer, by link, left on rexdiff's default base", prs: stack, pick: stack[0].URL, wantDir: func(_, l1, _ string) string { return l1 }, wantPR: 1},
		{name: "unpicked with one pull request, from its worktree", prs: stack[1:], wantDir: func(_, _, l2 string) string { return l2 }, wantBase: "origin/feat-1", wantPR: 2},
		{name: "unpicked with several, none checked out here", prs: stack, wantDir: func(m, _, _ string) string { return m }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			main, layer1, layer2 := subAgentStack(t)
			block := w.launch(t, "a1", state.Record{Dir: main}, true)
			w.list(snapshot.Row{Key: "a1", Launched: true, PullRequests: c.prs})

			_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, c.pick)

			require.NoError(t, err)
			dir := c.wantDir(main, layer1, layer2)
			require.Equal(t, dir, got.Dir)
			require.Equal(t, c.wantBase, got.Base)
			require.Equal(t, c.wantPR, got.PullRequest.Number)
			opened := w.rex.Beside()[0]
			require.Equal(t, dir, opened.Dir)
			require.Equal(t, dir, opened.Command[len(opened.Command)-1])
			require.Equal(t, []string{"rexdiff", "-agent", block}, opened.Command[:3], "comments go to the main agent")
		})
	}
}

func TestPickingALayerReplacesTheRexdiff(t *testing.T) {
	w := newWorld(t)
	main, _, layer2 := subAgentStack(t)
	w.launch(t, "a1", state.Record{Dir: main}, true)
	w.list(snapshot.Row{Key: "a1", Launched: true, PullRequests: []state.PullRequest{
		pullRequest(1, state.PRStateOpen, "feat-1", "main"),
		pullRequest(2, state.PRStateOpen, "feat-2", "feat-1"),
	}})
	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "1")
	require.NoError(t, err)
	first := w.state(t).Diffs["a1"]

	_, got, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "2")

	require.NoError(t, err)
	require.Equal(t, layer2, got.Dir)
	require.Contains(t, w.rex.ClosedBlocks(), first)
	require.Len(t, w.labels(t), 2, "the agent and one rexdiff")
	require.NotEqual(t, first, w.state(t).Diffs["a1"])
}

func TestDiffRefusesALayerItCannotShow(t *testing.T) {
	w := newWorld(t)
	main, _, _ := subAgentStack(t)
	w.launch(t, "a1", state.Record{Dir: main}, true)
	w.list(snapshot.Row{Key: "a1", Launched: true, PullRequests: []state.PullRequest{
		pullRequest(3, state.PRStateOpen, "feat-3", "feat-2"),
		pullRequest(4, state.PRStateMerged, "feat-2", "feat-1"),
	}})

	_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "#3")
	require.ErrorContains(t, err, "no worktree has feat-3 checked out")
	_, _, err = w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "#4")
	require.ErrorContains(t, err, "has no open pull request #4")
	require.Empty(t, w.rex.Beside())
}

func TestDiffRefuses(t *testing.T) {
	t.Run("an agent with no block", func(t *testing.T) {
		w := newWorld(t)
		w.launch(t, "a1", state.Record{}, false)
		_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")
		require.ErrorContains(t, err, "a1 has no block to diff beside")
	})
	t.Run("a directory outside git, whatever the agent's status", func(t *testing.T) {
		for _, status := range []triage.Status{triage.StatusIdle, triage.StatusWorking} {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{}, true)
			w.list(snapshot.Row{Key: "a1", Launched: true, Status: status})
			_, _, err := w.inbox.Diff(t.Context(), verbs.Target{Key: "a1"}, "")
			require.ErrorContains(t, err, "reading the git status")
			require.Empty(t, w.rex.Beside())
		}
	})
}
