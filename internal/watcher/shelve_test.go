package watcher_test

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

func TestSnoozeShelvesTheFamilyUntilItWakes(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	rootTab, rootBlock := tw.tab(work, "agent-inbox:a1")
	childTab, childBlock := tw.tab(work, "agent-inbox:a2")
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		child := launched(work, "/r/app")
		child.Name, child.Parent = "review", "a1"
		st.Records["a2"] = child
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.status(work, rootBlock, idle)
	tw.status(work, childBlock, idle)
	tw.waitSection("a1", active)

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeFor(t0.Add(10 * time.Minute))) })
	require.Eventually(t, func() bool {
		st := tw.state()
		return st.Entries["a1"].Shelved() && st.Entries["a2"].Shelved()
	}, waitFor, time.Millisecond)
	require.ElementsMatch(t, []string{rootTab, childTab}, tw.rex.ClosedWindows())
	tw.waitSection("a1", snoozed)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero(), "a shelved agent is not settled")

	tw.clock.Advance(10 * time.Minute)
	require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 2 }, waitFor, time.Millisecond)
	asked, blocks := tw.reopener.reopened()
	require.Equal(t, []string{"a1", "a2"}, asked)
	tw.status(work, blocks["a1"], idle)
	tw.status(work, blocks["a2"], idle)
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == blocks["a1"] && !r.Closed })
	require.Eventually(t, func() bool {
		e := tw.state().Entries["a1"]
		return !e.Shelved() && e.Snooze.IsZero()
	}, waitFor, time.Millisecond)
}

// Closing a tab ends the agent in it, so the tab stays open while the agent
// works or starts, or while you look at it, and closes once that stops.
func TestSnoozeShelvesOnlyAStoppedTabOutOfSight(t *testing.T) {
	cases := []struct {
		name    string
		hold    func(tw *testWatcher, work, block, tab string, app string)
		release func(tw *testWatcher, work, block, editor string, app string)
	}{
		{
			name: "at work",
			hold: func(tw *testWatcher, work, block, _, _ string) { tw.status(work, block, working) },
			release: func(tw *testWatcher, work, block, _, _ string) {
				tw.status(work, block, idle)
			},
		},
		{
			name: "a sub-agent at work",
			hold: func(tw *testWatcher, work, block, _, _ string) {
				tw.status(work, block, rex.StatusRecord{ID: "sub", State: "working"})
				tw.status(work, block, idle)
			},
			release: func(tw *testWatcher, work, block, _, _ string) {
				tw.status(work, block, rex.StatusRecord{ID: "sub", State: "done"})
			},
		},
		{
			name: "starting",
			hold: func(*testWatcher, string, string, string, string) {},
			release: func(tw *testWatcher, work, block, _, _ string) {
				tw.status(work, block, idle)
			},
		},
		{
			name: "shown",
			hold: func(tw *testWatcher, work, block, tab, app string) {
				require.NoError(tw.t, tw.rex.Display(app, work, tab))
				require.Eventually(tw.t, func() bool { return !tw.state().Entries["a1"].LastVisitedAt.IsZero() }, waitFor, time.Millisecond)
				tw.status(work, block, idle)
			},
			release: func(tw *testWatcher, work, _, editor, app string) {
				require.NoError(tw.t, tw.rex.Display(app, work, editor))
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tw := newTestWatcher(t)
			work := tw.rex.AddSession("work")
			editor, _ := tw.tab(work, "")
			tab, block := tw.tab(work, "agent-inbox:a1")
			app := tw.rex.AddApp("Rex", work)
			tw.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.EditEntry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
			})
			tw.start()
			require.NoError(t, tw.rex.Display(app, work, editor))
			tw.waitLog(heardApp)
			c.hold(tw, work, block, tab, app)
			tw.waitSection("a1", snoozed)
			tw.heartbeat()
			require.Empty(t, tw.rex.ClosedWindows())

			c.release(tw, work, block, editor, app)
			require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
			require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
			tw.waitSection("a1", snoozed)
		})
	}
}

func TestSnoozeNeverShelvesFoundAgent(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "")
	tw.status(work, block, idle)
	tw.start()
	tw.waitSection(block, active)

	tw.entry(block, func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
	tw.waitSection(block, snoozed)
	tw.heartbeat()
	require.Empty(t, tw.rex.ClosedWindows(), "nothing could reopen a found agent's tab")
}

func TestATabClosedByHandWhileSnoozedIsShelved(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, block := tw.tab(work, "agent-inbox:a1")
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, tab))
	tw.waitLog(heardApp)
	tw.status(work, block, idle)
	tw.waitSection("a1", active)
	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
	tw.waitSection("a1", snoozed)

	require.NoError(t, tw.rex.ExitBlock(work, block, 0))
	require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())
}

// A wake that lands while the watcher closes the tab for the snooze it
// ends reopens the tab, rather than leaving it settled.
func TestAWakeDuringTheCloseReopensTheTab(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	var once sync.Once
	tw.beforeClose = func() {
		once.Do(func() {
			// What Wake does on finding the tab still open.
			tw.entry("a1", func(e *triage.Entry) { e.Revive(triage.Agent{}, t0) })
		})
	}
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.status(work, block, idle)
	tw.waitSection("a1", active)

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })

	require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 1 }, waitFor, time.Millisecond)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
	e := tw.state().Entries["a1"]
	require.True(t, e.SettledAt.IsZero(), "the wake is not lost to a settle")
	require.True(t, e.Snooze.IsZero())
}

func TestAFoundAgentInTheFamilyHoldsItsTabs(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	sub, err := tw.rex.AddBlock(work, tab, "opus-review")
	require.NoError(t, err)
	require.NoError(t, tw.rex.SetDir(work, sub, "/r/app"))
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.status(work, sub, idle)
	tw.status(work, block, idle)
	tw.waitRow(sub, func(r snapshot.Row) bool { return r.Parent == "a1" })

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
	tw.waitSection("a1", snoozed)
	tw.heartbeat()
	require.Empty(t, tw.rex.ClosedWindows(), "nothing could reopen the found sub-agent")
	require.Empty(t, tw.rex.ClosedBlocks())
}

func TestAFailedReopenIsTriedAgainLater(t *testing.T) {
	tw := newTestWatcher(t)
	tw.reopener.failures = 1
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	_, block := tw.tab(work, "agent-inbox:a1")
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.status(work, block, idle)
	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeFor(t0.Add(time.Minute))) })
	require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)

	tw.clock.Advance(time.Minute)
	tw.waitLog("trying again later")
	asked, _ := tw.reopener.reopened()
	require.Empty(t, asked)

	tw.clock.Advance(watcher.ReopenRetryAfter)
	require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 1 }, waitFor, time.Millisecond)
}
