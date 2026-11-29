package verbs_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func startFamily(t *testing.T, w *world) (repo, rootID, kidID string) {
	t.Helper()
	repo = newRepo(t)
	start := func(prompt string) string {
		a, err := w.inbox.Start(t.Context(), verbs.StartRequest{Prompt: prompt, Dir: repo, Session: w.session, Worktree: true})
		require.NoError(t, err)
		return a.Key
	}
	rootID = start("the root")
	view, err := w.rex.View(t.Context(), w.session)
	require.NoError(t, err)
	w.env["REX_SESSION"], w.env["REX_BLOCK"] = w.session, view.Windows[0].Blocks[0].ID
	kidID = start("the kid")
	delete(w.env, "REX_BLOCK")
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries[rootID] = triage.Entry{Alias: "family"}
		st.PullRequests[kidID] = []state.PullRequest{{URL: "https://github.com/o/r/pull/1"}}
		return nil
	}))
	return repo, rootID, kidID
}

func TestDeleteRemovesTheWholeFamily(t *testing.T) {
	w := newWorld(t)
	repo, _, kid := startFamily(t, w)
	w.tab(t, "zsh", "shell")

	a, members, err := w.inbox.Delete(t.Context(), verbs.Target{Key: kid})

	require.NoError(t, err)
	require.Equal(t, "family", a.Name)
	require.Equal(t, 2, members)
	require.Equal(t, []string{"shell"}, w.labels(t))
	st := w.state(t)
	require.Empty(t, st.Records)
	require.Empty(t, st.Entries)
	require.Empty(t, st.PullRequests)
	require.NoDirExists(t, filepath.Join(repo, ".worktrees", "root"))
	require.NoDirExists(t, filepath.Join(repo, ".worktrees", "kid"))
	require.Equal(t, "main", git(t, repo, "branch", "--format=%(refname:short)"))
	require.Equal(t, []string{
		filepath.Join(repo, ".worktrees", "root"),
		filepath.Join(repo, ".worktrees", "kid"),
	}, w.truster.untrusted)
}

func TestDeleteRefusesAWorktreeWithWorkInIt(t *testing.T) {
	cases := []struct {
		name string
		make func(t *testing.T, path string)
		want string
	}{
		{
			name: "uncommitted changes",
			make: func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(filepath.Join(path, "new.txt"), []byte("x"), 0o644))
			},
			want: "has uncommitted changes",
		},
		{
			name: "an unpushed commit",
			make: func(t *testing.T, path string) {
				git(t, path, "commit", "--quiet", "--allow-empty", "-m", "mine")
			},
			want: "has commits that are on no other branch",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			repo, root, kid := startFamily(t, w)
			kidPath := filepath.Join(repo, ".worktrees", "kid")
			c.make(t, kidPath)
			before := w.state(t)

			_, _, err := w.inbox.Delete(t.Context(), verbs.Target{Key: root})

			require.ErrorContains(t, err, "worktree "+kidPath+" "+c.want)
			require.Equal(t, before, w.state(t))
			require.Equal(t, []string{rex.AgentLabel(root), rex.AgentLabel(kid)}, w.labels(t))
			require.DirExists(t, filepath.Join(repo, ".worktrees", "root"))
			require.DirExists(t, kidPath)
			require.Empty(t, w.truster.untrusted)
		})
	}
}

func TestDeleteAFoundAgent(t *testing.T) {
	w := newWorld(t)
	block := w.find(t)
	_, _, err := w.inbox.TogglePin(t.Context(), verbs.Target{Block: block})
	require.NoError(t, err)

	_, _, err = w.inbox.Delete(t.Context(), verbs.Target{Block: block})

	require.NoError(t, err)
	require.Empty(t, w.labels(t))
	require.Empty(t, w.state(t).Entries)
}

func TestCycleMemberActsOnItself(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a", state.Record{Name: "alpha", Parent: "b"}, true)
	w.launch(t, "b", state.Record{Name: "beta", Parent: "a"}, true)

	_, err := w.inbox.Settle(t.Context(), verbs.Target{Key: "a"})
	require.NoError(t, err)
	require.Equal(t, []string{rex.AgentLabel("b")}, w.labels(t))
	require.False(t, w.entry(t, "a").SettledAt.IsZero())
	require.True(t, w.entry(t, "b").SettledAt.IsZero())

	a, members, err := w.inbox.Delete(t.Context(), verbs.Target{Key: "a"})
	require.NoError(t, err)
	require.Equal(t, "a", a.Key)
	require.Equal(t, 1, members)
	require.NotContains(t, w.state(t).Records, "a")
	require.Contains(t, w.state(t).Records, "b")
	require.Equal(t, []string{rex.AgentLabel("b")}, w.labels(t))
}

type countingRex struct {
	verbs.Rex
	sessions int
}

func (c *countingRex) Sessions(ctx context.Context) ([]rex.Session, error) {
	c.sessions++
	return c.Rex.Sessions(ctx)
}

func TestDeleteFamilyChecksRootAndScansRexOnce(t *testing.T) {
	w := newWorld(t)
	settledAt := w.inbox.Now().Add(-15 * 24 * time.Hour)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Records["root"] = state.Record{Harness: "claude", Name: "root", Dir: "/r", Began: unixtime.At(settledAt)}
		st.Records["kid"] = state.Record{Harness: "claude", Name: "kid", Dir: "/r", Parent: "root", Began: unixtime.At(settledAt.Add(time.Minute))}
		st.Entries["root"] = triage.Entry{SettledAt: unixtime.At(settledAt)}
		st.Entries["kid"] = triage.Entry{SettledAt: unixtime.At(settledAt)}
		return nil
	}))
	counted := &countingRex{Rex: w.rex}
	w.inbox.Rex = counted

	// A non-root key is refused without touching Rex or state.
	require.Error(t, w.inbox.DeleteFamily(t.Context(), "kid"))
	require.Zero(t, counted.sessions)
	require.Contains(t, w.state(t).Records, "root")

	// Deleting the due root scans Rex sessions once, not twice.
	require.NoError(t, w.inbox.DeleteFamily(t.Context(), "root"))
	require.Equal(t, 1, counted.sessions)
	require.Empty(t, w.state(t).Records)
}
