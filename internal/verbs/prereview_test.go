package verbs_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// authored is a world with a launched agent, "author", stopped in a tab
// with a commit on a branch of its own, and a harness, "strict", that has
// a read-only mode.
func authored(t *testing.T) (w *world, dir, block string) {
	t.Helper()
	w = newWorld(t)
	w.inbox.Config.Harnesses = append(w.inbox.Config.Harnesses, harness.Harness{
		Name:              "strict",
		App:               "strict",
		Start:             []string{"strict", "--mode", "{permissions}", "--model", "{model}", "--effort", "{effort}", "--", "{prompt}"},
		Resume:            []string{"strict", "--resume"},
		ReviewPermissions: "read-only",
	})
	dir = newRepo(t)
	git(t, dir, "switch", "--quiet", "-c", "fix-login")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "fix the login")
	block = w.launch(t, "author", state.Record{Name: "fix-login", Dir: dir}, true)
	w.status(triage.StatusDone)
	return w, dir, block
}

// status lists the author in the snapshot as the watcher would.
func (w *world) status(status triage.Status) {
	w.snap = snapshot.New("test", map[triage.Section][]snapshot.Row{
		triage.SectionActive: {{Key: "author", Label: "fix-login", Status: status, Launched: true}},
	}, snapshot.SortDefault)
}

func survey(t *testing.T, dir string) prereview.Changes {
	t.Helper()
	changes, err := prereview.Survey(t.Context(), worktree.ExecGit{}, dir)
	require.NoError(t, err)
	return changes
}

func TestPreReviewStartsAReviewerInTheAuthorsDirectory(t *testing.T) {
	w, dir, _ := authored(t)
	changes := survey(t, dir)

	a, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})

	require.NoError(t, err)
	require.Equal(t, "pre-review: fix-login", a.Name)
	st := w.state(t)
	rec := st.Records[a.Key]
	require.Equal(t, state.Record{
		Harness:    "fake",
		SessionID:  rec.SessionID,
		Name:       "pre-review: fix-login",
		Dir:        dir,
		Parent:     "author",
		Reviewer:   true,
		RexSession: w.session,
		Began:      unixtime.At(began.Add(time.Hour)),
	}, rec, "the author's harness, with no worktree of its own")
	require.Len(t, rec.SessionID, 36, "a conversation of its own")
	require.Equal(t, []rex.StartOptions{{
		SessionID:   w.session,
		Command:     []string{"fake", "--session-id", rec.SessionID, "--name", "pre-review: fix-login", "--", prereview.Prompt(changes)},
		Dir:         dir,
		BlockLabel:  "agent-inbox:" + a.Key,
		WindowLabel: "pre-review: fix-login",
	}}, w.rex.Started())
	require.Empty(t, w.rex.Shown())
	require.Equal(t, triage.Review{
		Reviewer:  a.Key,
		StartedAt: unixtime.At(began.Add(time.Hour)),
		Changes:   changes.Fingerprint,
	}, st.Entries["author"].Review)
	require.Equal(t, []string{"author", a.Key}, st.Family("author"))
}

func TestPreReviewChoosesTheReviewersHarness(t *testing.T) {
	cases := []struct {
		name string
		cfg  func(*verbs.Inbox)
		req  verbs.PreReviewRequest
		want []string
	}{
		{
			name: "the config's, in its read-only mode",
			cfg: func(in *verbs.Inbox) {
				in.Config.PreReview.Harness, in.Config.PreReview.Model, in.Config.PreReview.Effort = "strict", "big", "high"
			},
			want: []string{"strict", "--mode", "read-only", "--model", "big", "--effort", "high", "--"},
		},
		{
			name: "the request's over the config's",
			cfg: func(in *verbs.Inbox) {
				in.Config.PreReview.Harness, in.Config.PreReview.Model = "late", "big"
			},
			req:  verbs.PreReviewRequest{Harness: "strict", Model: "small"},
			want: []string{"strict", "--mode", "read-only", "--model", "small", "--"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, _, _ := authored(t)
			c.cfg(w.inbox)

			_, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, c.req)

			require.NoError(t, err)
			command := w.rex.Started()[0].Command
			require.Equal(t, c.want, command[:len(command)-1])
		})
	}
}

func TestPreReviewShowsTheReviewerWhenAsked(t *testing.T) {
	w, _, _ := authored(t)

	_, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{Show: true})

	require.NoError(t, err)
	require.Len(t, w.rex.Shown(), 1)
}

func TestPreReviewRefuses(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, w *world, dir, block string) verbs.Target
		want  string
	}{
		{
			name: "an agent it did not start",
			setup: func(t *testing.T, w *world, _, _ string) verbs.Target {
				return verbs.Target{Block: w.find(t)}
			},
			want: "not started by agent-inbox",
		},
		{
			name: "an agent with no tab",
			setup: func(t *testing.T, w *world, _, block string) verbs.Target {
				require.NoError(t, w.rex.CloseBlock(t.Context(), w.session, block))
				return verbs.Target{Key: "author"}
			},
			want: "fix-login has no tab",
		},
		{
			name: "an agent at work",
			setup: func(_ *testing.T, w *world, _, _ string) verbs.Target {
				w.status(triage.StatusWorking)
				return verbs.Target{Key: "author"}
			},
			want: "fix-login is still working",
		},
		{
			name: "an agent being pre-reviewed",
			setup: func(t *testing.T, w *world, _, _ string) verbs.Target {
				_, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})
				require.NoError(t, err)
				return verbs.Target{Key: "author"}
			},
			want: "fix-login is already being pre-reviewed by pre-review: fix-login",
		},
		{
			name: "an agent that changed nothing",
			setup: func(t *testing.T, _ *world, dir, _ string) verbs.Target {
				git(t, dir, "switch", "--quiet", "main")
				return verbs.Target{Key: "author"}
			},
			want: "no changes to pre-review",
		},
		{
			name: "a harness it does not know",
			setup: func(_ *testing.T, w *world, _, _ string) verbs.Target {
				w.inbox.Config.PreReview.Harness = "gemini"
				return verbs.Target{Key: "author"}
			},
			want: `no harness "gemini"`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, dir, block := authored(t)
			target := c.setup(t, w, dir, block)
			before := w.state(t)
			started := len(w.rex.Started())

			_, err := w.inbox.PreReview(t.Context(), target, verbs.PreReviewRequest{})

			require.ErrorContains(t, err, c.want)
			require.Equal(t, before, w.state(t))
			require.Len(t, w.rex.Started(), started)
		})
	}
}

func TestPreReviewThatCannotStartLeavesNothingBehind(t *testing.T) {
	w, _, _ := authored(t)
	before := w.state(t)
	w.inbox.Rex = refusingRex{w.rex}

	_, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})

	require.ErrorContains(t, err, "starting pre-review: fix-login in Rex: no room")
	require.Equal(t, before, w.state(t))
}

func TestPreReviewAgainReplacesTheLastReviewer(t *testing.T) {
	w, dir, _ := authored(t)
	first, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})
	require.NoError(t, err)
	require.NoError(t, prereview.WriteFindings(t.Context(), worktree.ExecGit{}, dir, "1. A bug."))
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.EditEntry("author", func(e *triage.Entry) {
			e.ReportReview(first.Key, triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1}, began)
		})
		return nil
	}))

	second, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: first.Key}, verbs.PreReviewRequest{})

	require.NoError(t, err, "aimed at the reviewer, it reviews the author again")
	st := w.state(t)
	require.NotContains(t, st.Records, first.Key)
	require.Equal(t, "author", st.Records[second.Key].Parent)
	require.Equal(t, second.Key, st.Entries["author"].Review.Reviewer)
	require.True(t, st.Entries["author"].Review.Pending())
	require.Equal(t, []string{"agent-inbox:author", "agent-inbox:" + second.Key}, w.labels(t), "the first reviewer's tab closed")
	_, found, err := prereview.ReadFindings(dir)
	require.NoError(t, err)
	require.False(t, found, "the last round's findings went with it")
}

func TestAutoPreReview(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, w *world, dir string)
		want  bool
	}{
		{name: "an agent that stopped with new work", setup: func(*testing.T, *world, string) {}, want: true},
		{
			name: "not the work already pre-reviewed",
			setup: func(t *testing.T, w *world, dir string) {
				w.review(t, triage.Review{Reviewer: "gone", Changes: survey(t, dir).Fingerprint, Verdict: triage.VerdictClean})
			},
		},
		{
			name: "new work since the last pre-review",
			setup: func(t *testing.T, w *world, _ string) {
				w.review(t, triage.Review{Reviewer: "gone", Changes: "older", Rounds: 1, Verdict: triage.VerdictFindings})
			},
			want: true,
		},
		{
			name: "not past max_rounds",
			setup: func(t *testing.T, w *world, _ string) {
				w.review(t, triage.Review{Reviewer: "gone", Changes: "older", Rounds: 2, Verdict: triage.VerdictFindings})
			},
		},
		{
			name: "not while one is under way",
			setup: func(t *testing.T, w *world, _ string) {
				w.review(t, triage.Review{Reviewer: "gone", Changes: "older"})
			},
		},
		{
			name:  "not an agent back at work",
			setup: func(_ *testing.T, w *world, _ string) { w.status(triage.StatusWorking) },
		},
		{
			name: "not an agent that changed nothing",
			setup: func(t *testing.T, _ *world, dir string) {
				git(t, dir, "switch", "--quiet", "main")
			},
		},
		{
			name: "not a snoozed family",
			setup: func(t *testing.T, w *world, _ string) {
				_, _, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "author"}, triage.SnoozeForWoken())
				require.NoError(t, err)
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, dir, _ := authored(t)
			w.inbox.Config.PreReview.Hold = true
			c.setup(t, w, dir)
			before := w.state(t)

			started, err := w.inbox.AutoPreReview(t.Context(), "author")

			require.NoError(t, err)
			require.Equal(t, c.want, started)
			if !c.want {
				require.Equal(t, before, w.state(t))
				require.Empty(t, w.rex.Started())
				return
			}
			review := w.entry(t, "author").Review
			require.True(t, review.Pending())
			require.True(t, review.Hold, "as the config says")
			require.Equal(t, before.Entries["author"].Review.Rounds+1, review.Rounds)
		})
	}
}

func (w *world) review(t *testing.T, review triage.Review) {
	t.Helper()
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.EditEntry("author", func(e *triage.Entry) { e.Review = review })
		return nil
	}))
}

func TestAutoPreReviewNeverReviewsAReviewerOrWhatItStarted(t *testing.T) {
	w, dir, _ := authored(t)
	reviewer, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})
	require.NoError(t, err)
	w.launch(t, "helper", state.Record{Parent: reviewer.Key, Dir: dir}, true)

	for _, key := range []string{reviewer.Key, "helper", "nobody"} {
		started, err := w.inbox.AutoPreReview(t.Context(), key)

		require.NoError(t, err)
		require.False(t, started, key)
	}
	require.Len(t, w.rex.Started(), 1)
}

func TestFindings(t *testing.T) {
	w, dir, _ := authored(t)
	reviewer, err := w.inbox.PreReview(t.Context(), verbs.Target{Key: "author"}, verbs.PreReviewRequest{})
	require.NoError(t, err)

	_, _, err = w.inbox.Findings(t.Context(), verbs.Target{Key: "author"})
	require.ErrorContains(t, err, "fix-login has no pre-review findings")

	require.NoError(t, prereview.WriteFindings(t.Context(), worktree.ExecGit{}, dir, "1. A bug."))
	for _, key := range []string{"author", reviewer.Key} {
		a, findings, err := w.inbox.Findings(t.Context(), verbs.Target{Key: key})

		require.NoError(t, err)
		require.Equal(t, "author", a.Key, "a reviewer's findings are its author's")
		require.Equal(t, "1. A bug.\n", findings)
	}
}

func TestDeleteRemovesTheFindings(t *testing.T) {
	w, dir, _ := authored(t)
	require.NoError(t, prereview.WriteFindings(t.Context(), worktree.ExecGit{}, dir, "1. A bug."))

	_, _, err := w.inbox.Delete(t.Context(), verbs.Target{Key: "author"})

	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(dir, ".agent-inbox", "pre-review.md"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
