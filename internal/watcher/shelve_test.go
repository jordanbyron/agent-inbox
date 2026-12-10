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
	_, rootBlock := tw.tab(work, "agent-inbox:a1")
	_, childBlock := tw.tab(work, "agent-inbox:a2")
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
	require.ElementsMatch(t, []string{rootBlock, childBlock}, tw.rex.DetachedBlocks())
	require.Empty(t, tw.rex.ClosedBlocks(), "snooze detaches instead of killing")
	tw.waitSection("a1", snoozed)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero(), "a shelved agent is not settled")

	tw.clock.Advance(10 * time.Minute)
	require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 2 }, waitFor, time.Millisecond)
	asked, blocks := tw.reopener.reopened()
	require.Equal(t, []string{"a1", "a2"}, asked)
	require.Equal(t, rootBlock, blocks["a1"], "re-attaches the live detached block")
	require.Equal(t, childBlock, blocks["a2"], "re-attaches the live detached child")
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == rootBlock && r.RexWindow != "" && !r.Closed })
	require.Eventually(t, func() bool {
		e := tw.state().Entries["a1"]
		return !e.Shelved() && e.Snooze.IsZero()
	}, waitFor, time.Millisecond)
}

// Detaching keeps the agent running, so working, starting and found agents
// can all be shelved right away; only a tab the app is currently displaying
// holds its family open.
func TestSnoozeDetachesImmediatelyUnlessShown(t *testing.T) {
	t.Run("working agents detach while keeping live status", func(t *testing.T) {
		tw := newTestWatcher(t)
		work := tw.rex.AddSession("work")
		editor, _ := tw.tab(work, "")
		_, block := tw.tab(work, "agent-inbox:a1")
		app := tw.rex.AddApp("Rex", work)
		tw.edit(func(st *state.State) {
			st.Records["a1"] = launched(work, "/r/app")
		})
		tw.start()
		require.NoError(t, tw.rex.Display(app, work, editor))
		tw.waitLog(heardApp)
		tw.status(work, block, working)
		tw.waitRow("a1", hasStatus(triage.StatusWorking))

		tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
		require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
		require.Equal(t, []string{block}, tw.rex.DetachedBlocks())
		row := tw.waitSection("a1", snoozed)
		require.Equal(t, block, row.RexBlock)
		require.Empty(t, row.RexWindow)
		require.Equal(t, triage.StatusWorking, row.Status)

		// Becoming blocked while detached wakes the snooze and re-attaches the block.
		tw.status(work, block, blocked)
		require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 1 }, waitFor, time.Millisecond)
		row, sec := tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexWindow != "" })
		require.Equal(t, needsYou, sec)
		require.Equal(t, block, row.RexBlock)
	})

	t.Run("shown tab holds until you look elsewhere", func(t *testing.T) {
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
		require.NoError(t, tw.rex.Display(app, work, tab))
		tw.waitLog(heardApp)
		require.Eventually(t, func() bool { return !tw.state().Entries["a1"].LastVisitedAt.IsZero() }, waitFor, time.Millisecond)
		tw.status(work, block, idle)
		tw.waitSection("a1", snoozed)
		tw.heartbeat()
		require.Empty(t, tw.rex.DetachedBlocks())

		require.NoError(t, tw.rex.Display(app, work, editor))
		require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
		require.Equal(t, []string{block}, tw.rex.DetachedBlocks())
	})
}

func TestSnoozeDetachesAndReattachesFoundAgent(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	_, block := tw.tab(work, "")
	app := tw.rex.AddApp("Rex", work)
	tw.status(work, block, idle)
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.waitSection(block, active)

	tw.entry(block, func(e *triage.Entry) { e.SetSnooze(triage.SnoozeFor(t0.Add(time.Minute))) })
	require.Eventually(t, func() bool { return tw.state().Entries[block].Shelved() }, waitFor, time.Millisecond)
	require.Equal(t, []string{block}, tw.rex.DetachedBlocks())
	tw.waitSection(block, snoozed)

	tw.clock.Advance(time.Minute)
	require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == 1 }, waitFor, time.Millisecond)
	row, sec := tw.waitRow(block, func(r snapshot.Row) bool { return r.RexWindow != "" })
	require.Equal(t, active, sec)
	require.Equal(t, block, row.RexBlock)
}

func TestDetachedAgentStaysLiveWithoutSnooze(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, block := tw.tab(work, "agent-inbox:a1")
	_, err := tw.rex.AddBlock(work, tab, rex.ParkedLabel)
	require.NoError(t, err)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, working)
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.Status == triage.StatusWorking && r.RexWindow == tab })

	// Detaching (as Cmd+W does) leaves the agent live and closes the parked-only tab.
	require.NoError(t, tw.rex.DetachBlock(t.Context(), work, block))
	row, _ := tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == block && r.RexWindow == "" })
	require.False(t, row.Closed)
	require.Equal(t, triage.StatusWorking, row.Status)
	tw.waitLog("closed a tab left with only the parked inbox")
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())

	// Live status updates keep arriving while detached.
	tw.status(work, block, blocked)
	row = tw.waitSection("a1", needsYou)
	require.Equal(t, block, row.RexBlock)
	require.Empty(t, row.RexWindow)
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

	require.NoError(t, tw.rex.ExitBlock(work, block))
	require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())
}

// A wake that lands while the watcher detaches the tab for the snooze it
// ends re-attaches the tab, rather than leaving it detached.
func TestAWakeDuringTheCloseReopensTheTab(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	_, block := tw.tab(work, "agent-inbox:a1")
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
	require.Equal(t, []string{block}, tw.rex.DetachedBlocks())
	e := tw.state().Entries["a1"]
	require.True(t, e.SettledAt.IsZero(), "the wake is not lost to a settle")
	require.True(t, e.Snooze.IsZero())
}

func TestSnoozeDetachesFamilyWithFoundSubAgent(t *testing.T) {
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
	require.Eventually(t, func() bool {
		st := tw.state()
		return st.Entries["a1"].Shelved() && st.Entries[sub].Shelved()
	}, waitFor, time.Millisecond)
	require.ElementsMatch(t, []string{block, sub}, tw.rex.DetachedBlocks())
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
