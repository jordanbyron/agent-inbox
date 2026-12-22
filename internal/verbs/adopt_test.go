package verbs_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func TestAdoptRunningBlockInPlace(t *testing.T) {
	w := newWorld(t)
	w.inbox.Parked = []string{"/opt/agent-inbox"}
	dir := tempDir(t)
	win, err := w.rex.AddWindow(w.session, "")
	require.NoError(t, err)
	block, err := w.rex.AddBlock(w.session, win, "")
	require.NoError(t, err)
	require.NoError(t, w.rex.SetStatus(w.session, block, rex.StatusRecord{
		State: "idle", App: "late", Title: "Refactor auth",
	}))
	require.NoError(t, w.rex.SetProcess(w.session, block, rex.Process{PID: 4242, Name: "late", Dir: dir}))
	w.finder.id = "sess-42"

	// Give the found block an existing triage entry, pull request and parent.
	w.launch(t, "mom", state.Record{}, true)
	pr := state.PullRequest{URL: "https://github.com/o/r/pull/9", Number: 9, Source: state.SourceCapture}
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries[block] = triage.Entry{Alias: "auth", PinnedAt: unixtime.At(began)}
		st.PullRequests[block] = []state.PullRequest{pr}
		st.Adopt(block, "mom")
		return nil
	}))

	a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{Block: block, Show: true})

	require.NoError(t, err)
	require.Len(t, a.Key, 6)
	require.Equal(t, "auth", a.Name)
	require.True(t, a.Launched)

	st := w.state(t)
	require.Equal(t, state.Record{
		Harness:    "late",
		SessionID:  "sess-42",
		Name:       "Refactor auth",
		Dir:        dir,
		Parent:     "mom",
		RexSession: w.session,
		Began:      unixtime.At(began.Add(time.Hour)),
	}, st.Records[a.Key])
	require.Equal(t, []harness.SessionQuery{{Home: "/home/test", Dir: dir, PID: 4242}}, w.finder.asked)

	// Migrated entry, PRs and Adopted cleanly from block id to agent id.
	require.NotContains(t, st.Entries, block)
	require.NotContains(t, st.PullRequests, block)
	require.NotContains(t, st.Adopted, block)
	require.True(t, st.Entries[a.Key].Pinned())
	require.Equal(t, "auth", st.Entries[a.Key].Alias)
	require.Equal(t, []state.PullRequest{pr}, st.PullRequests[a.Key])

	// Block relabeled, default tab labeled, inbox parked, tab shown.
	view, err := w.rex.View(t.Context(), w.session)
	require.NoError(t, err)
	require.Equal(t, "Refactor auth", view.Windows[0].Label)
	require.Equal(t, rex.AgentLabel(a.Key), view.Windows[0].Blocks[0].Label)
	require.Equal(t, rex.ParkedLabel, view.Windows[0].Blocks[1].Label)
	require.Equal(t, []string{block}, w.rex.Shown())
}

func TestAdoptSelfFromEnv(t *testing.T) {
	t.Run("detects harness from process argv0 when OSC 7501 is absent", func(t *testing.T) {
		w := newWorld(t)
		dir := tempDir(t)
		block := w.tab(t, "my custom tab", "")
		require.NoError(t, w.rex.SetProcess(w.session, block, rex.Process{
			PID: 777, Name: "node", Argv0: "/usr/local/bin/late", Dir: dir,
		}))
		w.env["REX_BLOCK"] = block

		a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{})

		require.NoError(t, err)
		rec := w.state(t).Records[a.Key]
		require.Equal(t, "late", rec.Harness)
		require.Equal(t, filepath.Base(dir), rec.Name)

		view, err := w.rex.View(t.Context(), w.session)
		require.NoError(t, err)
		require.Equal(t, "my custom tab", view.Windows[0].Label, "keeps an existing tab label when --name is omitted")
	})

	t.Run("does not double-park when the tab already has a parked inbox", func(t *testing.T) {
		w := newWorld(t)
		w.inbox.Parked = []string{"/opt/agent-inbox"}
		dir := tempDir(t)
		win, err := w.rex.AddWindow(w.session, "agent")
		require.NoError(t, err)
		block, err := w.rex.AddBlock(w.session, win, "")
		require.NoError(t, err)
		_, err = w.rex.AddBlock(w.session, win, rex.ParkedLabel)
		require.NoError(t, err)
		require.NoError(t, w.rex.SetStatus(w.session, block, rex.StatusRecord{State: "idle", App: "late"}))
		require.NoError(t, w.rex.SetDir(w.session, block, dir))
		w.env["REX_BLOCK"] = block

		_, err = w.inbox.Adopt(t.Context(), verbs.AdoptRequest{Name: "my-agent"})

		require.NoError(t, err)
		require.Empty(t, w.rex.Parked())
		view, err := w.rex.View(t.Context(), w.session)
		require.NoError(t, err)
		require.Equal(t, "my-agent", view.Windows[0].Label, "relabels the tab when --name is explicit")
	})
}

func TestAdoptOwnsLinkedWorktree(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	wtPath := filepath.Join(repo, ".worktrees", "existing-fix")
	git(t, repo, "worktree", "add", "--no-track", "-b", "existing-fix", wtPath, "HEAD")

	block := w.tab(t, "work", "")
	require.NoError(t, w.rex.SetStatus(w.session, block, rex.StatusRecord{State: "idle", App: "late"}))
	require.NoError(t, w.rex.SetDir(w.session, block, wtPath))

	a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{Block: block})

	require.NoError(t, err)
	rec := w.state(t).Records[a.Key]
	require.Equal(t, wtPath, rec.Worktree)
	require.Equal(t, "existing-fix", rec.Branch)
	require.Equal(t, repo, rec.Repo)
	require.Equal(t, "existing-fix", rec.Name)

	// Because agent-inbox owns the worktree, Delete removes it and its branch.
	_, _, err = w.inbox.Delete(t.Context(), verbs.Target{Key: a.Key})
	require.NoError(t, err)
	require.NoDirExists(t, wtPath)
	require.Empty(t, git(t, repo, "branch", "--list", "existing-fix"))
}

func TestAdoptMainCheckoutDoesNotOwnWorktree(t *testing.T) {
	w := newWorld(t)
	repo := newRepo(t)
	block := w.tab(t, "work", "")
	require.NoError(t, w.rex.SetStatus(w.session, block, rex.StatusRecord{State: "idle", App: "late"}))
	require.NoError(t, w.rex.SetDir(w.session, block, repo))

	a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{Block: block})

	require.NoError(t, err)
	rec := w.state(t).Records[a.Key]
	require.Equal(t, repo, rec.Dir)
	require.Empty(t, rec.Worktree)
	require.Empty(t, rec.Branch)
	require.Empty(t, rec.Repo)
}

func TestAdoptExternalSession(t *testing.T) {
	t.Run("resumes in a new Rex tab with explicit session id", func(t *testing.T) {
		w := newWorld(t)
		w.inbox.Parked = []string{"/opt/agent-inbox"}
		repo := newRepo(t)
		w.truster.roots = []string{repo}
		wtPath := filepath.Join(repo, ".worktrees", "ext-work")
		git(t, repo, "worktree", "add", "--no-track", "-b", "ext-work", wtPath, "HEAD")

		a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{
			Harness:   "fake",
			SessionID: "ext-123",
			Dir:       wtPath,
			Name:      "Resume ext",
			Session:   "work",
			Show:      true,
		})

		require.NoError(t, err)
		require.Equal(t, "Resume ext", a.Name)
		rec := w.state(t).Records[a.Key]
		require.Equal(t, state.Record{
			Harness:    "fake",
			SessionID:  "ext-123",
			Name:       "Resume ext",
			Dir:        wtPath,
			Worktree:   wtPath,
			Branch:     "ext-work",
			Repo:       repo,
			RexSession: w.session,
			Began:      unixtime.At(began.Add(time.Hour)),
		}, rec)
		require.Equal(t, []rex.StartOptions{{
			SessionID:   w.session,
			Command:     []string{"fake", "--resume", "ext-123"},
			Dir:         wtPath,
			BlockLabel:  rex.AgentLabel(a.Key),
			WindowLabel: "Resume ext",
		}}, w.rex.Started())
		require.Equal(t, []string{wtPath}, w.truster.trusted)
		require.Len(t, w.rex.Parked(), 1)
		require.Len(t, w.rex.Shown(), 1)
	})

	t.Run("from a plain shell Rex pane, external flags open a new tab in its session", func(t *testing.T) {
		w := newWorld(t)
		shell := w.tab(t, "zsh", "")
		w.env["REX_BLOCK"] = shell
		dir := tempDir(t)
		w.finder.id = "found-9"

		a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{
			Harness:        "late",
			Dir:            dir,
			DefaultSession: w.session,
		})

		require.NoError(t, err)
		require.Equal(t, "found-9", w.state(t).Records[a.Key].SessionID)
		require.Equal(t, []rex.StartOptions{{
			SessionID:   w.session,
			Command:     []string{"late", "resume", "found-9"},
			Dir:         dir,
			BlockLabel:  rex.AgentLabel(a.Key),
			WindowLabel: filepath.Base(dir),
		}}, w.rex.Started())
	})

	t.Run("falls back to ResumeLatest when session id is not found", func(t *testing.T) {
		w := newWorld(t)
		dir := tempDir(t)

		a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{
			Resume:  true,
			Harness: "late",
			Dir:     dir,
			Session: w.session,
		})

		require.NoError(t, err)
		require.Empty(t, w.state(t).Records[a.Key].SessionID)
		require.Equal(t, []string{"late", "resume", "--last"}, w.rex.Started()[0].Command)
	})

	t.Run("rollback on Rex failure forgets record without deleting the existing worktree", func(t *testing.T) {
		w := newWorld(t)
		w.inbox.Rex = refusingRex{w.rex}
		repo := newRepo(t)
		wtPath := filepath.Join(repo, ".worktrees", "keep-me")
		git(t, repo, "worktree", "add", "--no-track", "-b", "keep-me", wtPath, "HEAD")

		_, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{
			Harness:   "fake",
			SessionID: "s-1",
			Dir:       wtPath,
			Session:   w.session,
		})

		require.ErrorContains(t, err, "no room")
		require.Empty(t, w.state(t).Records)
		require.DirExists(t, wtPath, "Adopt must never delete a worktree it did not create")
		require.NotEmpty(t, git(t, repo, "branch", "--list", "keep-me"))
	})
}

func TestAdoptRefuses(t *testing.T) {
	cases := []struct {
		name string
		req  func(t *testing.T, w *world) verbs.AdoptRequest
		want string
	}{
		{
			name: "block with resume",
			req:  func(*testing.T, *world) verbs.AdoptRequest { return verbs.AdoptRequest{Block: "b:1", Resume: true} },
			want: "cannot use --block with --resume",
		},
		{
			name: "block with session",
			req:  func(*testing.T, *world) verbs.AdoptRequest { return verbs.AdoptRequest{Block: "b:1", Session: "work"} },
			want: "cannot use --block with --session",
		},
		{
			name: "nothing outside Rex",
			req:  func(*testing.T, *world) verbs.AdoptRequest { return verbs.AdoptRequest{} },
			want: "no agent given",
		},
		{
			name: "plain shell pane with no flags",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				w.env["REX_BLOCK"] = w.tab(t, "zsh", "")
				return verbs.AdoptRequest{}
			},
			want: "is not an agent",
		},
		{
			name: "an already-tracked block via --block",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				block := w.launch(t, "a1", state.Record{Name: "fix-login"}, true)
				return verbs.AdoptRequest{Block: block}
			},
			want: "already tracked as fix-login (a1)",
		},
		{
			name: "an already-tracked block via $REX_BLOCK",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				w.env["REX_BLOCK"] = w.launch(t, "a1", state.Record{Name: "fix-login"}, true)
				return verbs.AdoptRequest{}
			},
			want: "already tracked as fix-login (a1)",
		},
		{
			name: "a duplicate harness session id",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				w.launch(t, "a1", state.Record{Harness: "fake", SessionID: "dup-1", Name: "existing"}, false)
				return verbs.AdoptRequest{Resume: true, Harness: "fake", SessionID: "dup-1", Dir: tempDir(t)}
			},
			want: "session dup-1 is already tracked as existing (a1)",
		},
		{
			name: "external session needing session id with none found",
			req: func(t *testing.T, _ *world) verbs.AdoptRequest {
				return verbs.AdoptRequest{Resume: true, Harness: "fake", Dir: tempDir(t)}
			},
			want: "could not find a session id",
		},
		{
			name: "block with no recognized agent and no --harness",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				return verbs.AdoptRequest{Block: w.tab(t, "zsh", "")}
			},
			want: "is not a recognized agent",
		},
		{
			name: "block with no directory",
			req: func(t *testing.T, w *world) verbs.AdoptRequest {
				block := w.tab(t, "agent", "")
				require.NoError(t, w.rex.SetStatus(w.session, block, rex.StatusRecord{State: "idle", App: "late"}))
				return verbs.AdoptRequest{Block: block}
			},
			want: "could not determine its directory",
		},
		{
			name: "missing block",
			req:  func(*testing.T, *world) verbs.AdoptRequest { return verbs.AdoptRequest{Block: "block:missing"} },
			want: "not found in Rex",
		},
		{
			name: "unknown harness",
			req: func(t *testing.T, _ *world) verbs.AdoptRequest {
				return verbs.AdoptRequest{Resume: true, Harness: "emacs", Dir: tempDir(t)}
			},
			want: `no harness "emacs"`,
		},
		{
			name: "missing directory",
			req: func(*testing.T, *world) verbs.AdoptRequest {
				return verbs.AdoptRequest{Resume: true, Harness: "late", Dir: "/no/such/dir"}
			},
			want: "is not a directory",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			req := c.req(t, w)

			_, err := w.inbox.Adopt(t.Context(), req)

			require.ErrorContains(t, err, c.want)
			require.Empty(t, w.rex.Started())
		})
	}
}

func TestAdoptUsesSnapshotRowWhenBlockStatusIsEmpty(t *testing.T) {
	w := newWorld(t)
	dir := tempDir(t)
	block := w.tab(t, "agent", "")
	w.snap = snapshot.New("test", map[triage.Section][]snapshot.Row{
		triage.SectionActive: {{Key: block, Label: "late", Harness: "late", Dir: dir, RexSession: w.session, RexBlock: block}},
	}, snapshot.SortDefault)

	a, err := w.inbox.Adopt(t.Context(), verbs.AdoptRequest{Block: block})

	require.NoError(t, err)
	rec := w.state(t).Records[a.Key]
	require.Equal(t, "late", rec.Harness)
	require.Equal(t, dir, rec.Dir)
}
