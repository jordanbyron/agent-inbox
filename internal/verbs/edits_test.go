package verbs_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func TestSnooze(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)
	until := began.Add(3 * time.Hour)

	_, _, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.SnoozeFor(until))

	require.NoError(t, err)
	require.Equal(t, triage.SnoozeFor(until), w.entry(t, "a1").Snooze)

	_, _, err = w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.Snooze{Kind: triage.SnoozeUntilPR})
	require.ErrorIs(t, err, verbs.ErrNoOpenPR, "refuses until-pr with no open PR")

	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.PullRequests["a1"] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/41", Number: 41, Source: state.SourceLinked},
		}
		return nil
	}))
	_, _, err = w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.Snooze{Kind: triage.SnoozeUntilPR})
	require.ErrorIs(t, err, verbs.ErrNoOpenPR, "refuses until-pr when PR state is unknown")

	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.PullRequests["a1"] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/42", Number: 42, State: state.PRStateOpen, Health: triage.HealthClean, Source: state.SourceBranch},
		}
		return nil
	}))
	_, watched, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.Snooze{Kind: triage.SnoozeUntilPR})
	require.NoError(t, err)
	require.Len(t, watched, 1)
	require.Equal(t, 42, watched[0].Number)
	require.Equal(t, triage.SnoozeUntilPR, w.entry(t, "a1").Snooze.Kind)
	require.Contains(t, w.entry(t, "a1").Snooze.PRs, "https://github.com/o/r/pull/42")
}

func TestWakeEndsASnooze(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)
	_, _, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "a1"}, triage.SnoozeForWoken())
	require.NoError(t, err)

	_, restored, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.False(t, restored)
	e := w.entry(t, "a1")
	require.False(t, e.Snoozed(began.Add(time.Hour)))
	require.Equal(t, began.Add(time.Hour), e.RevivedAt.Time)
	require.Empty(t, w.rex.Started())
}

func TestWakeRestoresASettledAgent(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)

	_, restored, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.True(t, restored)
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
}

func TestWakeReopensAShelvedAgentAndEndsItsSnooze(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{SessionID: "s-1"}, false)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.EditEntry("a1", func(e *triage.Entry) {
			e.SetSnooze(triage.SnoozeForWoken())
			e.Shelve(began)
		})
		return nil
	}))

	_, restored, err := w.inbox.Wake(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.False(t, restored, "a shelved agent is woken, not restored")
	require.Equal(t, []string{rex.AgentLabel("a1")}, w.labels(t))
	e := w.entry(t, "a1")
	require.False(t, e.Shelved())
	require.True(t, e.Snooze.IsZero())
}

func TestTogglePin(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)

	_, pinned, err := w.inbox.TogglePin(t.Context(), verbs.Target{Key: "a1"})
	require.NoError(t, err)
	require.True(t, pinned)
	require.Equal(t, began.Add(time.Hour), w.entry(t, "a1").PinnedAt.Time)

	_, pinned, err = w.inbox.TogglePin(t.Context(), verbs.Target{Key: "a1"})
	require.NoError(t, err)
	require.False(t, pinned)
	require.False(t, w.entry(t, "a1").Pinned())
}

func TestAliasAndClearIt(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{Name: "fix-login"}, true)

	a, err := w.inbox.Alias(t.Context(), verbs.Target{Key: "a1"}, "  login  ")
	require.NoError(t, err)
	require.Equal(t, "login", a.Name)

	a, err = w.inbox.Alias(t.Context(), verbs.Target{Key: "a1"}, "")
	require.NoError(t, err)
	require.Equal(t, "fix-login", a.Name)
	require.Empty(t, w.entry(t, "a1").Alias)
}

func TestLink(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)
	found := state.PullRequest{URL: "https://github.com/o/r/pull/1", Number: 1, Source: state.SourceBranch}
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.PullRequests["a1"] = []state.PullRequest{found}
		return nil
	}))

	_, url, err := w.inbox.Link(t.Context(), verbs.Target{Key: "a1"}, "o/r#7")
	require.NoError(t, err)
	require.Equal(t, "https://github.com/o/r/pull/7", url)
	linked := state.PullRequest{URL: url, Number: 7, Source: state.SourceLinked}
	got, ok := w.state(t).LinkedPullRequest("a1")
	require.True(t, ok)
	require.Equal(t, linked, got)
	require.Equal(t, []state.PullRequest{found, linked}, w.state(t).PullRequests["a1"])

	_, url, err = w.inbox.Link(t.Context(), verbs.Target{Key: "a1"}, "https://github.com/o/r/pull/8")
	require.NoError(t, err)
	require.Equal(t, []state.PullRequest{found, {URL: url, Number: 8, Source: state.SourceLinked}}, w.state(t).PullRequests["a1"])

	_, url, err = w.inbox.Link(t.Context(), verbs.Target{Key: "a1"}, "")
	require.NoError(t, err)
	require.Empty(t, url)
	_, ok = w.state(t).LinkedPullRequest("a1")
	require.False(t, ok)
	require.Equal(t, []state.PullRequest{found}, w.state(t).PullRequests["a1"])
}

func TestLinkRefusesWhatIsNotAPullRequest(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)

	_, _, err := w.inbox.Link(t.Context(), verbs.Target{Key: "a1"}, "https://example.com")

	require.ErrorContains(t, err, "not a pull request link")
	require.Empty(t, w.state(t).Entries)
}

func TestSettleClosesEveryMembersTab(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "root", state.Record{}, true)
	w.launch(t, "kid", state.Record{Parent: "root"}, true)
	w.launch(t, "done", state.Record{Parent: "root"}, false)
	w.tab(t, "zsh", "shell")

	_, err := w.inbox.Settle(t.Context(), verbs.Target{Key: "kid"})

	require.NoError(t, err)
	require.Equal(t, []string{"shell"}, w.labels(t))
	require.Len(t, w.rex.ClosedWindows(), 2)
	st := w.state(t)
	for _, key := range []string{"root", "kid", "done"} {
		require.Equal(t, began.Add(time.Hour), st.Entries[key].SettledAt.Time, key)
	}
}

func TestSettleClosesDetachedSnoozedFamily(t *testing.T) {
	w := newWorld(t)
	rootBlock := w.launch(t, "root", state.Record{}, true)
	kidBlock := w.launch(t, "kid", state.Record{Parent: "root"}, true)
	w.tab(t, "zsh", "shell")
	_, _, err := w.inbox.Snooze(t.Context(), verbs.Target{Key: "root"}, triage.SnoozeForWoken())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{rootBlock, kidBlock}, w.rex.DetachedBlocks())

	_, err = w.inbox.Settle(t.Context(), verbs.Target{Key: "kid"})

	require.NoError(t, err)
	require.Equal(t, []string{"shell"}, w.labels(t))
	require.ElementsMatch(t, []string{rootBlock, kidBlock}, w.rex.ClosedBlocks())
	st := w.state(t)
	require.True(t, st.Entries["root"].Snooze.IsZero())
	require.False(t, st.Entries["root"].Shelved())
	require.Equal(t, began.Add(time.Hour), st.Entries["root"].SettledAt.Time)
	require.Equal(t, began.Add(time.Hour), st.Entries["kid"].SettledAt.Time)
}

func TestDetachHidesPaneAndClosesParkedInbox(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, false)
	window, err := w.rex.AddWindow(w.session, "a1")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.ParkedLabel)
	require.NoError(t, err)
	block, err := w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)

	_, err = w.inbox.Detach(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []string{block}, w.rex.DetachedBlocks())
	require.Equal(t, []string{window}, w.rex.ClosedWindows())
	view, err := w.rex.View(t.Context(), w.session)
	require.NoError(t, err)
	require.Empty(t, view.Windows)
	require.Equal(t, []rex.Block{{ID: block, Label: rex.AgentLabel("a1")}}, view.Detached)

	// Detaching an already-detached agent is a no-op.
	_, err = w.inbox.Detach(t.Context(), verbs.Target{Key: "a1"})
	require.NoError(t, err)
	require.Equal(t, []string{block}, w.rex.DetachedBlocks())
}

func TestSettleTakesTheParkedInboxWithTheTab(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, false)
	window, err := w.rex.AddWindow(w.session, "a1")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.ParkedLabel)
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)

	_, err = w.inbox.Settle(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []string{window}, w.rex.ClosedWindows())
	require.Empty(t, w.labels(t))
}

// adoptedSub opens a1's tab, with the parked inbox and a sub-agent a1
// adopted, and returns the tab and the sub-agent's block.
func (w *world) adoptedSub(t *testing.T) (window, sub string) {
	t.Helper()
	w.launch(t, "a1", state.Record{}, false)
	window, err := w.rex.AddWindow(w.session, "a1")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.ParkedLabel)
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)
	sub, err = w.rex.AddBlock(w.session, window, "review")
	require.NoError(t, err)
	w.snap = snapshot.New("test", map[triage.Section][]snapshot.Row{
		triage.SectionActive: {{Key: sub, Label: "review", Parent: "a1", RexSession: w.session, RexBlock: sub}},
	}, snapshot.SortDefault)
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.Adopt(sub, "a1")
		st.EditEntry(sub, func(e *triage.Entry) { e.Alias = "reviewer" })
		return nil
	}))
	return window, sub
}

func TestPinningAnAdoptedSubAgentPinsItsAgent(t *testing.T) {
	w := newWorld(t)
	_, sub := w.adoptedSub(t)

	a, pinned, err := w.inbox.TogglePin(t.Context(), verbs.Target{Block: sub})

	require.NoError(t, err)
	require.True(t, pinned)
	require.Equal(t, "a1", a.Key)
	require.True(t, w.entry(t, "a1").Pinned())
	require.False(t, w.entry(t, sub).Pinned())
}

func TestSettleTakesAnAdoptedSubAgentWithTheTab(t *testing.T) {
	for _, from := range []string{"the agent", "its sub-agent"} {
		t.Run(from, func(t *testing.T) {
			w := newWorld(t)
			window, sub := w.adoptedSub(t)
			target := verbs.Target{Key: "a1"}
			if from == "its sub-agent" {
				target = verbs.Target{Block: sub}
			}

			a, err := w.inbox.Settle(t.Context(), target)

			require.NoError(t, err)
			require.Equal(t, "a1", a.Key)
			require.Equal(t, []string{window}, w.rex.ClosedWindows())
			st := w.state(t)
			require.Equal(t, began.Add(time.Hour), st.Entries["a1"].SettledAt.Time)
			require.NotContains(t, st.Entries, sub)
			require.Empty(t, st.Adopted)
		})
	}
}

func TestSettleLeavesYourOtherPanesInTheWindow(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, false)
	window, err := w.rex.AddWindow(w.session, "split")
	require.NoError(t, err)
	_, err = w.rex.AddBlock(w.session, window, "shell")
	require.NoError(t, err)
	block, err := w.rex.AddBlock(w.session, window, rex.AgentLabel("a1"))
	require.NoError(t, err)

	_, err = w.inbox.Settle(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []string{block}, w.rex.ClosedBlocks())
	require.Equal(t, []string{"shell"}, w.labels(t))
}

func TestSettlingAFoundAgentForgetsIt(t *testing.T) {
	w := newWorld(t)
	block := w.find(t)
	_, err := w.inbox.Alias(t.Context(), verbs.Target{Block: block}, "mine")
	require.NoError(t, err)

	a, err := w.inbox.Settle(t.Context(), verbs.Target{Block: block})

	require.NoError(t, err)
	require.Equal(t, "mine", a.Name)
	require.Empty(t, w.labels(t))
	require.Equal(t, map[string]triage.Entry{}, w.state(t).Entries)
}
