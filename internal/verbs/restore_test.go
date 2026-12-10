package verbs_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rex/rextest"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func TestRestoreResumesInTheSameLabelAndDirectory(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	w.launch(t, "a1", state.Record{Name: "fix-login", SessionID: "s-1", Dir: dir}, false)
	merged := state.PullRequest{URL: "https://github.com/o/r/pull/1", State: state.PRStateMerged, ResolvedAt: unixtime.At(began)}
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{SettledAt: unixtime.At(began)}
		st.PullRequests["a1"] = []state.PullRequest{merged}
		return nil
	}))

	_, err := w.inbox.Restore(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []rex.StartOptions{{
		SessionID:   w.session,
		Command:     []string{"fake", "--resume", "s-1"},
		Dir:         dir,
		BlockLabel:  "agent-inbox:a1",
		WindowLabel: "fix-login",
	}}, w.rex.Started())
	e := w.entry(t, "a1")
	require.True(t, e.SettledAt.IsZero())
	require.Equal(t, []string{merged.URL}, e.RevivedPRs)
}

func TestRestoreLooksTheSessionIDUp(t *testing.T) {
	cases := []struct {
		name  string
		found string
		want  []string
	}{
		{name: "found", found: "s-9", want: []string{"late", "resume", "s-9"}},
		{name: "not found", found: "", want: []string{"late", "resume", "--last"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			dir := t.TempDir()
			w.launch(t, "a1", state.Record{Harness: "late", Dir: dir}, false)
			w.finder.id = c.found

			_, err := w.inbox.Restore(t.Context(), verbs.Target{Key: "a1"})

			require.NoError(t, err)
			require.Equal(t, []harness.SessionQuery{{Home: "/home/test", Dir: dir, Began: began}}, w.finder.asked)
			require.Equal(t, c.want, w.rex.Started()[0].Command)
			require.Equal(t, c.found, w.state(t).Records["a1"].SessionID)
		})
	}
}

func TestRestoreInANewSessionWhenItsOwnIsGone(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	require.NoError(t, w.rex.RemoveSession(w.session))

	_, err := w.inbox.Restore(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Len(t, w.rex.Started(), 1)
	require.NotEqual(t, w.session, w.state(t).Records["a1"].RexSession)
}

func TestRestoreRefuses(t *testing.T) {
	cases := []struct {
		name   string
		target func(t *testing.T, w *world) verbs.Target
		want   string
	}{
		{
			name: "a missing worktree",
			target: func(t *testing.T, w *world) verbs.Target {
				gone := t.TempDir()
				require.NoError(t, os.Remove(gone))
				w.launch(t, "a1", state.Record{Dir: gone, Worktree: gone, Branch: "b"}, false)
				return verbs.Target{Key: "a1"}
			},
			want: "its worktree",
		},
		{
			name: "a found agent",
			target: func(t *testing.T, w *world) verbs.Target {
				return verbs.Target{Block: w.find(t)}
			},
			want: "nothing to restore it from",
		},
		{
			name: "a running agent",
			target: func(t *testing.T, w *world) verbs.Target {
				w.launch(t, "a1", state.Record{}, true)
				return verbs.Target{Key: "a1"}
			},
			want: "already running",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			target := c.target(t, w)

			_, err := w.inbox.Restore(t.Context(), target)

			require.ErrorContains(t, err, c.want)
			require.Empty(t, w.rex.Started())
		})
	}
}

func TestOpenReattachesDetachedBlock(t *testing.T) {
	t.Run("launched agent with parked inbox", func(t *testing.T) {
		w := newWorld(t)
		w.inbox.Parked = []string{"/opt/agent-inbox"}
		block := w.launch(t, "a1", state.Record{Name: "fix-login", SessionID: "s-1"}, true)
		require.NoError(t, w.rex.DetachBlock(t.Context(), w.session, block))

		_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})

		require.NoError(t, err)
		require.Empty(t, w.rex.Started(), "live detached block is re-attached, not resumed")
		require.Equal(t, []rex.AttachOptions{{
			SessionID:     w.session,
			BlockID:       block,
			WindowLabel:   "fix-login",
			Parked:        []string{"/opt/agent-inbox"},
			WidthFraction: verbs.ParkedWidth,
		}}, w.rex.Attached())
		require.Equal(t, []string{block}, w.rex.Shown())
		require.Equal(t, []string{rex.ParkedLabel, rex.AgentLabel("a1")}, w.labels(t))
	})

	t.Run("found agent", func(t *testing.T) {
		w := newWorld(t)
		block := w.find(t)
		require.NoError(t, w.rex.DetachBlock(t.Context(), w.session, block))

		_, err := w.inbox.Open(t.Context(), verbs.Target{Key: block})

		require.NoError(t, err)
		require.Len(t, w.rex.Attached(), 1)
		require.Equal(t, block, w.rex.Attached()[0].BlockID)
		require.Equal(t, []string{block}, w.rex.Shown())
	})
}

func TestWakeReattachesDetachedBlockWithoutResuming(t *testing.T) {
	w := newWorld(t)
	w.inbox.Parked = []string{"/opt/agent-inbox"}
	block := w.launch(t, "a1", state.Record{Name: "fix-login", SessionID: "s-1"}, true)
	_, _, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.SnoozeForWoken())
	require.NoError(t, err)
	require.Equal(t, []string{block}, w.rex.DetachedBlocks())
	require.True(t, w.entry(t, "a1").Shelved())

	_, restored, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.False(t, restored)
	require.Empty(t, w.rex.Started())
	require.Len(t, w.rex.Attached(), 1)
	require.Equal(t, block, w.rex.Attached()[0].BlockID)
	require.False(t, w.entry(t, "a1").Shelved())
	require.True(t, w.entry(t, "a1").Snooze.IsZero())
}

func TestOpenShowsTheTargetItself(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "root", state.Record{}, true)
	kid := w.launch(t, "kid", state.Record{Parent: "root"}, true)

	_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "kid"})

	require.NoError(t, err)
	require.Equal(t, []string{kid}, w.rex.Shown())
}

func TestOpenRestoresASettledAgentFirst(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{SettledAt: unixtime.At(began)}
		return nil
	}))

	_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Len(t, w.rex.Started(), 1)
	require.Len(t, w.rex.Shown(), 1)
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
	require.True(t, w.entry(t, "a1").SettledAt.IsZero())
}

func TestReopen(t *testing.T) {
	cases := []struct {
		name    string
		entry   triage.Entry
		reopens bool
	}{
		{name: "a shelved agent whose snooze ended", entry: triage.Entry{ShelvedAt: unixtime.At(began)}, reopens: true},
		{name: "one snoozed again since", entry: triage.Entry{ShelvedAt: unixtime.At(began), Snooze: triage.SnoozeForWoken()}},
		{name: "one settled since", entry: triage.Entry{SettledAt: unixtime.At(began)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
			require.NoError(t, w.store.Update(func(st *state.State) error {
				st.Entries["a1"] = c.entry
				return nil
			}))

			require.NoError(t, w.inbox.Reopen(t.Context(), "a1"))

			if !c.reopens {
				require.Empty(t, w.rex.Started())
				require.Equal(t, c.entry, w.entry(t, "a1"))
				return
			}
			require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
			require.False(t, w.entry(t, "a1").Shelved())
		})
	}
}

// A pull request that woke the snooze still wants you once the tab is back.
func TestReopenKeepsAPullRequestWake(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	woke := unixtime.At(began.Add(time.Minute))
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{ShelvedAt: unixtime.At(began), PRWokeAt: woke}
		return nil
	}))

	require.NoError(t, w.inbox.Reopen(t.Context(), "a1"))

	e := w.entry(t, "a1")
	require.Equal(t, woke, e.PRWokeAt)
	require.True(t, e.RevivedAt.IsZero(), "reopening is not a revive")
}

func TestOpenKeepsAShelvedAgentSnoozed(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{ShelvedAt: unixtime.At(began), Snooze: triage.SnoozeForWoken()}
		return nil
	}))

	_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
	e := w.entry(t, "a1")
	require.False(t, e.Shelved())
	require.Equal(t, triage.SnoozeUntilWoken, e.Snooze.Kind)
}

func TestOpenPassesRexsRefusalOnAsIs(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)
	w.rex.AddApp("Rex", w.session)
	w.rex.SetRemoteControl(false)

	_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})

	require.ErrorIs(t, err, rex.ErrRemoteControlOff)
	require.ErrorContains(t, err, rextest.RemoteControlRefusal)
}

func TestOpenAndCopyAPullRequest(t *testing.T) {
	w := newWorld(t)
	w.system.installed = []string{"wl-copy", "xclip"}
	url := "https://github.com/o/r/pull/1"

	require.NoError(t, w.inbox.OpenPullRequest(t.Context(), url))
	require.NoError(t, w.inbox.CopyPullRequest(t.Context(), url))

	require.Len(t, w.system.ran, 2)
	require.Equal(t, url, w.system.ran[0][1])
	require.Contains(t, []string{"open", "xdg-open"}, w.system.ran[0][0])
	require.Equal(t, []string{"wl-copy"}, w.system.ran[1])
	require.Equal(t, url, w.system.stdin[1])
}

func TestCopyWithNoClipboardProgram(t *testing.T) {
	w := newWorld(t)
	require.ErrorContains(t, w.inbox.CopyPullRequest(t.Context(), "u"), "no clipboard program")
}

func TestListActions(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, true)
	actions := w.inbox.ListActions(t.Context())
	later := began.Add(5 * time.Hour)

	require.NoError(t, actions.TogglePin("a1"))
	require.NoError(t, actions.Alias("a1", "login"))
	require.NoError(t, actions.Link("a1", "o/r#3"))
	require.NoError(t, actions.Snooze("a1", triage.SnoozeFor(later)))
	e := w.entry(t, "a1")
	require.True(t, e.Pinned())
	require.Equal(t, "login", e.Alias)
	linked, ok := w.state(t).LinkedPullRequest("a1")
	require.True(t, ok)
	require.Equal(t, "https://github.com/o/r/pull/3", linked.URL)
	require.Equal(t, later, e.Snooze.Until.Time)

	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.PullRequests["a1"] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/3", Number: 3, State: state.PRStateOpen, Health: triage.HealthClean, Source: state.SourceLinked},
		}
		return nil
	}))
	require.NoError(t, actions.Snooze("a1", triage.Snooze{Kind: triage.SnoozeUntilPR}))
	require.Contains(t, w.entry(t, "a1").Snooze.PRs, "https://github.com/o/r/pull/3")
	require.NoError(t, actions.Snooze("a1", triage.SnoozeForWoken()))
	require.Equal(t, triage.SnoozeForWoken(), w.entry(t, "a1").Snooze)
	require.NoError(t, actions.Wake("a1"))
	require.True(t, w.entry(t, "a1").Snooze.IsZero())

	require.NoError(t, actions.Open("a1"))
	require.Len(t, w.rex.Shown(), 1)
	require.NoError(t, actions.Settle("a1"))
	require.Empty(t, w.labels(t))
	require.NoError(t, actions.Wake("a1"), "u on a settled row restores it")
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
	require.NoError(t, actions.Delete("a1"))
	require.Empty(t, w.state(t).Records)

	require.ErrorContains(t, actions.Wake("a1"), `no agent "a1"`)
}

// Auto-settle weighs the whole family's pull requests, so a revive has to
// remember all of them, whichever member it brings back.
func TestReviveRemembersTheFamilysResolvedPullRequests(t *testing.T) {
	cases := []struct {
		name        string
		rootRunning bool
		target      string
	}{
		{name: "restoring the root", target: "a1"},
		{name: "restoring a closed child", rootRunning: true, target: "a2"},
		{name: "waking the running root", rootRunning: true, target: "a1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{SessionID: "s-1"}, c.rootRunning)
			w.launch(t, "a2", state.Record{SessionID: "s-2", Parent: "a1"}, false)
			merged := func(n string) state.PullRequest {
				return state.PullRequest{URL: "https://github.com/o/r/pull/" + n, State: state.PRStateMerged, ResolvedAt: unixtime.At(began)}
			}
			require.NoError(t, w.store.Update(func(st *state.State) error {
				st.PullRequests["a1"] = []state.PullRequest{merged("1")}
				st.PullRequests["a2"] = []state.PullRequest{merged("2")}
				return nil
			}))

			_, _, err := w.inbox.Wake(t.Context(), verbs.Target{Key: c.target})

			require.NoError(t, err)
			require.ElementsMatch(t, []string{merged("1").URL, merged("2").URL}, w.entry(t, c.target).RevivedPRs)
		})
	}
}

// When a pull request is hand-linked, it speaks for the agent alone, so
// reviving remembers only effective pull requests, not overshadowed ones.
func TestReviveUsesEffectivePullRequestsWhenLinked(t *testing.T) {
	cases := []struct {
		name    string
		running bool
	}{
		{name: "waking a running agent", running: true},
		{name: "restoring a settled agent", running: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{SessionID: "s-1"}, c.running)
			branch := state.PullRequest{
				URL:        "https://github.com/o/r/pull/1",
				State:      state.PRStateMerged,
				ResolvedAt: unixtime.At(began),
				Source:     state.SourceBranch,
			}
			linked := state.PullRequest{
				URL:        "https://github.com/o/r/pull/2",
				State:      state.PRStateMerged,
				ResolvedAt: unixtime.At(began),
				Source:     state.SourceLinked,
			}
			require.NoError(t, w.store.Update(func(st *state.State) error {
				st.PullRequests["a1"] = []state.PullRequest{branch, linked}
				return nil
			}))

			_, _, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

			require.NoError(t, err)
			require.Equal(t, []string{linked.URL}, w.entry(t, "a1").RevivedPRs)
		})
	}
}

// Every way an agent comes back in a new tab brings the inbox back beside
// it, as starting one does.
func TestBringingAnAgentBackParksTheInbox(t *testing.T) {
	settled := triage.Entry{SettledAt: unixtime.At(began)}
	shelved := triage.Entry{ShelvedAt: unixtime.At(began), Snooze: triage.SnoozeForWoken()}
	cases := []struct {
		name  string
		entry triage.Entry
		act   func(t *testing.T, w *world) error
	}{
		{name: "restore", entry: settled, act: func(t *testing.T, w *world) error {
			_, err := w.inbox.Restore(t.Context(), verbs.Target{Key: "a1"})
			return err
		}},
		{name: "open", entry: settled, act: func(t *testing.T, w *world) error {
			_, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})
			return err
		}},
		{name: "wake a settled agent", entry: settled, act: func(t *testing.T, w *world) error {
			_, _, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})
			return err
		}},
		{name: "wake a shelved agent", entry: shelved, act: func(t *testing.T, w *world) error {
			_, _, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})
			return err
		}},
		{name: "reopen", entry: triage.Entry{ShelvedAt: unixtime.At(began)}, act: func(t *testing.T, w *world) error {
			return w.inbox.Reopen(t.Context(), "a1")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.inbox.Parked = []string{"/opt/agent-inbox"}
			w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
			require.NoError(t, w.store.Update(func(st *state.State) error {
				st.Entries["a1"] = c.entry
				return nil
			}))

			require.NoError(t, c.act(t, w))

			parked := w.rex.Parked()
			require.Len(t, parked, 1)
			require.Equal(t, []string{"/opt/agent-inbox"}, parked[0].Command)
			require.Equal(t, []string{rex.AgentLabel("a1"), rex.ParkedLabel}, w.labels(t))
		})
	}
}

func TestWakeEndsTheSnoozeWhenTheInboxCantPark(t *testing.T) {
	w := newWorld(t)
	w.inbox.Rex = refusingPark{w.rex}
	w.inbox.Parked = []string{"/opt/agent-inbox"}
	w.launch(t, "a1", state.Record{Name: "fix-login", SessionID: "s-1"}, false)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{ShelvedAt: unixtime.At(began), Snooze: triage.SnoozeForWoken()}
		return nil
	}))

	_, _, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

	require.ErrorContains(t, err, "parking the inbox beside fix-login: no room")
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
	e := w.entry(t, "a1")
	require.False(t, e.Shelved())
	require.True(t, e.Snooze.IsZero(), "the agent is back, so its snooze ends")
}

func TestOpenShowsTheTabWhenTheInboxCantPark(t *testing.T) {
	w := newWorld(t)
	w.inbox.Rex = refusingPark{w.rex}
	w.inbox.Parked = []string{"/opt/agent-inbox"}
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Entries["a1"] = triage.Entry{SettledAt: unixtime.At(began)}
		return nil
	}))

	a, err := w.inbox.Open(t.Context(), verbs.Target{Key: "a1"})

	require.ErrorContains(t, err, "no room")
	require.Equal(t, "a1", a.Key)
	require.Len(t, w.rex.Shown(), 1)
}
