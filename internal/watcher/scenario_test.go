package watcher_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

var (
	working = rex.StatusRecord{State: "working", App: "claude-code"}
	idle    = rex.StatusRecord{State: "idle", App: "claude-code"}
	blocked = rex.StatusRecord{State: "blocked", Kind: "permission", App: "claude-code", Msg: "approve Bash: ls"}
)

const (
	needsYou = string(triage.SectionNeedsYou)
	active   = string(triage.SectionActive)
	settled  = string(triage.SectionSettled)
	snoozed  = string(triage.SectionSnoozed)
	pinned   = string(triage.SectionPinned)
)

// launched is a launched agent's record, begun an hour before t0, with no
// worktree.
func launched(session, dir string) state.Record {
	return state.Record{Harness: "claude", Name: "fix-login", Dir: dir, RexSession: session, Began: unixtime.At(t0.Add(-time.Hour))}
}

// inWorktree is launched for an agent working in its own worktree at dir.
func inWorktree(session, dir string) state.Record {
	r := launched(session, dir)
	r.Worktree, r.Branch = dir, "fix-login"
	return r
}

func hasStatus(status triage.Status) func(snapshot.Row) bool {
	return func(r snapshot.Row) bool { return r.Status == status }
}

func headline(state state.PRState) func(snapshot.Row) bool {
	return func(r snapshot.Row) bool { pr, ok := r.Headline(); return ok && pr.State == state }
}

// The spec's "one agent's life", steps 3 to 6.
func TestOneAgentsLife(t *testing.T) {
	tw := newTestWatcher(t)
	repo := newRepo(t, "fix-login")
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	app := tw.rex.AddApp("Rex", work)
	tw.edit(func(st *state.State) { st.Records["a1"] = inWorktree(work, repo) })
	tw.start()

	row, section := tw.waitRow("a1", hasStatus(triage.StatusStarting))
	require.Equal(t, active, section)
	require.Equal(t, "fix-login", row.Label)
	require.True(t, row.Launched)
	require.Equal(t, repo, row.Dir)
	require.Equal(t, []string{work, tab, block}, []string{row.RexSession, row.RexWindow, row.RexBlock})

	// 3. Claude reports working, then blocked on a permission prompt.
	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))
	tw.clock.Advance(time.Minute)
	tw.status(work, block, blocked)
	row = tw.waitSection("a1", needsYou)
	require.Equal(t, triage.StatusBlocked, row.Status)
	require.Equal(t, snapshot.KindPermission, row.Kind)
	require.Equal(t, "approve Bash: ls", row.Detail)
	require.True(t, row.Unread)
	require.Equal(t, triage.StatusBlocked, tw.state().Entries["a1"].LastStatus)

	// 4. You show the tab: the agent is seen and moves to Active.
	tw.clock.Advance(time.Minute)
	require.NoError(t, tw.rex.Display(app, work, tab))
	row = tw.waitSection("a1", active)
	require.True(t, row.Read)
	entry := tw.state().Entries["a1"]
	require.Equal(t, tw.clock.Now(), entry.AcknowledgedAt.UTC())
	require.Equal(t, tw.clock.Now(), entry.LastVisitedAt.UTC())

	// 5. The agent opens a pull request from its branch and ends its turn.
	tw.gh.set(912, ghPR{state: "OPEN"}, "fix-login")
	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))
	tw.status(work, block, idle)
	row, _ = tw.waitRow("a1", headline(state.PRStateOpen))
	require.Equal(t, 912, row.PullRequests[0].Number)
	require.Equal(t, []state.PullRequest{{
		URL: prURL(912), Number: 912, Title: "PR 912", State: state.PRStateOpen,
		Health: triage.HealthClean, Source: state.SourceBranch,
	}}, tw.state().PullRequests["a1"])

	// 6. It merges while you look elsewhere: the tab closes and it settles.
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0.Add(2 * time.Minute)}, "fix-login")
	tw.clock.Advance(pulls.RefreshAfter)
	row = tw.waitSection("a1", settled)
	require.Empty(t, row.RexBlock)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
	require.Equal(t, tw.clock.Now(), tw.state().Entries["a1"].SettledAt.UTC())
	tw.waitLog("closed a tab")
	require.Contains(t, tw.log.String(), "#912 merged")
}

// Rex.app attaches to every session, so the active window of a session it
// isn't displaying must not count as seen.
func TestSeenIsTheTabAnAppDisplays(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, block := tw.tab(work, "agent-inbox:a1")
	other := tw.rex.AddSession("other")
	elsewhere, _ := tw.tab(other, "")
	app := tw.rex.AddApp("Rex", work, other)
	require.NoError(t, tw.rex.SetStatus(work, block, blocked))
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()

	row := tw.waitSection("a1", needsYou)
	require.False(t, row.Read, "with nothing displayed yet, nothing is seen, though the tab is its session's active one")

	require.NoError(t, tw.rex.Display(app, other, elsewhere))
	again := blocked
	again.Msg = "approve Bash: pwd"
	tw.status(work, block, again)
	_, section := tw.waitRow("a1", func(r snapshot.Row) bool { return r.Detail == again.Msg })
	require.Equal(t, needsYou, section, "the app shows another session")

	require.NoError(t, tw.rex.Show(t.Context(), work, block))
	row = tw.waitSection("a1", active)
	require.True(t, row.Read)
	require.Equal(t, tab, row.RexWindow)

	require.NoError(t, tw.rex.Display(app, other, elsewhere))
	tw.clock.Advance(time.Minute)
	tw.status(work, block, working)
	tw.status(work, block, blocked)
	tw.waitSection("a1", needsYou)
}

func TestFoundAgentComesAndGoes(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, shell := tw.tab(work, "")
	tw.start()
	require.Empty(t, tw.waitSnapshot(func(snapshot.Snapshot) bool { return true }).Rows(), "a plain shell is no agent")

	tw.status(work, shell, rex.StatusRecord{State: "working", App: "claude-code", Title: "Tidy the README"})
	row, section := tw.waitRow(shell, hasStatus(triage.StatusWorking))
	require.Equal(t, active, section)
	require.False(t, row.Launched)
	require.Equal(t, "claude", row.Harness)
	require.Equal(t, "Tidy the README", row.Label)
	require.Contains(t, tw.state().Entries, shell)

	tw.entry(shell, func(e *triage.Entry) { e.Alias = "readme" })
	tw.waitRow(shell, func(r snapshot.Row) bool { return r.Label == "readme" })

	require.NoError(t, tw.rex.ExitBlock(work, shell))
	tw.waitSnapshot(func(s snapshot.Snapshot) bool { return len(s.Rows()) == 0 })
	require.NotContains(t, tw.state().Entries, shell, "a found agent's entry goes with its block")
}

func TestBuildToolIsNoAgent(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, build := tw.tab(work, "")
	_, agent := tw.tab(work, "")
	tw.start()

	tw.status(work, build, rex.StatusRecord{State: "working", App: "cargo"})
	tw.status(work, agent, idle)
	tw.waitRow(agent, hasStatus(triage.StatusIdle))
	require.Len(t, tw.waitSnapshot(func(snapshot.Snapshot) bool { return true }).Rows(), 1)
}

func TestSnoozeWakesByTimer(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, idle)
	tw.waitSection("a1", active)

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeFor(t0.Add(10 * time.Minute))) })
	tw.waitSection("a1", snoozed)

	tw.clock.Advance(10 * time.Minute)
	tw.waitSection("a1", active)
	require.Eventually(t, func() bool { return tw.state().Entries["a1"].Snooze.IsZero() }, waitFor, time.Millisecond, "the watcher records the wake")
}

func TestSnoozeWakesWhenBlocked(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) })
	tw.waitSection("a1", snoozed)

	tw.status(work, block, blocked)
	tw.waitSection("a1", needsYou)
	require.True(t, tw.state().Entries["a1"].Snooze.IsZero())
}

func TestSnoozeUntilPRWakesOnPRChanges(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	app := tw.rex.AddApp(work)
	editor, _ := tw.tab(work, "editor")
	tab, block := tw.tab(work, "agent-inbox:a1")
	tw.gh.set(42, ghPR{state: "OPEN", mergeStateStatus: "BLOCKED"}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(42), Number: 42, State: state.PRStateOpen, Health: triage.HealthClean, Source: state.SourceLinked,
		}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.status(work, block, idle)
	row := tw.waitSection("a1", active)
	require.True(t, row.CanSnoozePR)

	snoozePR := func() {
		tw.edit(func(st *state.State) {
			var open []triage.PullRequest
			for _, pr := range st.WatchableOpenPRs("a1") {
				open = append(open, pr.Triage())
			}
			st.EditEntry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForPRs(open)) })
		})
	}

	// Each snooze closes the idle tab, and each wake reopens it, where the
	// resumed agent reports idle again.
	snoozeAndShelve := func() {
		snoozePR()
		tw.waitSection("a1", snoozed)
		require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
	}
	reopenedIdle := func(times int) string {
		require.Eventually(t, func() bool { asked, _ := tw.reopener.reopened(); return len(asked) == times }, waitFor, time.Millisecond)
		_, blocks := tw.reopener.reopened()
		tw.status(work, blocks["a1"], idle)
		return blocks["a1"]
	}
	// The re-attached agent finds each nudge typed at its prompt, on the same
	// live block.
	var sent int
	nudged := func(block, want string) {
		sent++
		require.Eventually(t, func() bool { return len(tw.rex.Sent(block)) >= sent }, waitFor, time.Millisecond)
		got := tw.rex.Sent(block)
		require.Equal(t, want, got[sent-1])
		require.Empty(t, tw.state().Entries["a1"].PRNudge)
	}

	// Snooze until PR changes; a clean refresh keeps it snoozed.
	snoozeAndShelve()
	row = tw.waitSection("a1", snoozed)
	require.Equal(t, triage.SnoozeUntilPR, row.Snooze.Kind)

	// A reviewer leaves a comment thread: it wakes straight into Needs you.
	tw.gh.set(42, ghPR{state: "OPEN", mergeStateStatus: "BLOCKED", unresolved: 1, commentAt: t0.Add(time.Minute)}, "")
	tw.clock.Advance(pulls.RefreshAfter)
	row = tw.waitSection("a1", needsYou)
	require.True(t, tw.state().Entries["a1"].Snooze.IsZero())
	require.Equal(t, 1, row.PullRequests[0].UnresolvedThreads)
	require.True(t, row.PRWoke)
	nudged(reopenedIdle(1), "There are new review comments on "+prURL(42)+". Read them and address them.")

	// Snooze again after seeing it; unprotected repo reaching mergeStateStatus CLEAN wakes it.
	snoozeAndShelve()
	tw.gh.set(42, ghPR{state: "OPEN", mergeStateStatus: "CLEAN", unresolved: 1, commentAt: t0.Add(time.Minute)}, "")
	tw.clock.Advance(pulls.RefreshAfter)
	row = tw.waitSection("a1", needsYou)
	require.True(t, row.PullRequests[0].Ready)
	nudged(reopenedIdle(2), prURL(42)+" is ready to merge.")

	// Snooze again; merging clears the snooze and auto-settles the live
	// detached block directly without flashing a tab back open.
	snoozeAndShelve()
	tw.gh.set(42, ghPR{state: "MERGED", closedAt: tw.clock.Now()}, "")
	tw.clock.Advance(pulls.RefreshAfter)
	require.Eventually(t, func() bool { return !tw.state().Entries["a1"].SettledAt.IsZero() }, waitFor, time.Millisecond)
	tw.waitSection("a1", settled)
	require.Equal(t, []string{block, block, block}, tw.rex.DetachedBlocks(), "three snoozes each detached the block")
	require.Equal(t, []string{block}, tw.rex.ClosedBlocks(), "auto-settle closed the detached block")
	_ = tab
}

func TestSnoozeUntilPRWakesRootWhenChildPRNeedsYou(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, rootBlock := tw.tab(work, "agent-inbox:a1")
	_, childBlock := tw.tab(work, "agent-inbox:a2")
	tw.gh.set(99, ghPR{state: "OPEN", mergeStateStatus: "BLOCKED"}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		child := launched(work, "/r/app-child")
		child.Name, child.Parent = "review", "a1"
		st.Records["a2"] = child
		st.PullRequests["a2"] = []state.PullRequest{{
			URL: prURL(99), Number: 99, State: state.PRStateOpen, Health: triage.HealthClean, Source: state.SourceBranch,
		}}
	})
	tw.start()
	tw.status(work, rootBlock, idle)
	tw.status(work, childBlock, idle)
	tw.waitSection("a1", active)

	tw.edit(func(st *state.State) {
		var open []triage.PullRequest
		for _, pr := range st.WatchableOpenPRs("a1") {
			open = append(open, pr.Triage())
		}
		st.EditEntry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForPRs(open)) })
	})
	tw.waitSection("a1", snoozed)

	tw.gh.set(99, ghPR{state: "OPEN", reviewDecision: "CHANGES_REQUESTED"}, "")
	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitSection("a1", needsYou)
	require.True(t, tw.state().Entries["a1"].Snooze.IsZero())
}

func TestVerbEditReachesSnapshot(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, idle)
	tw.waitSection("a1", active)

	tw.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	row := tw.waitSection("a1", pinned)
	require.Equal(t, t0, row.PinnedAt.UTC())

	tw.entry("a1", func(e *triage.Entry) { e.Alias = "login" })
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.Label == "login" && r.Alias == "login" })
}

func TestFamilyWithBlockedChild(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, rootBlock := tw.tab(work, "agent-inbox:a1")
	_, childBlock := tw.tab(work, "agent-inbox:a2")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		child := launched(work, "/r/app-child")
		child.Name, child.Parent, child.Began = "write-tests", "a1", unixtime.At(t0.Add(-30*time.Minute))
		st.Records["a2"] = child
	})
	tw.start()

	tw.status(work, rootBlock, working)
	tw.status(work, childBlock, blocked)
	tw.waitSnapshot(func(s snapshot.Snapshot) bool {
		rows := section(s, needsYou)
		return len(rows) == 2 && rows[0].Key == "a1" && rows[1].Key == "a2" && rows[0].Status == triage.StatusWorking
	})

	require.NoError(t, tw.rex.ExitBlock(work, childBlock))
	child := tw.waitSection("a2", active)
	require.True(t, child.Closed)
	require.Equal(t, "a1", child.Parent)
	require.Equal(t, "a1", section(tw.waitSnapshot(func(snapshot.Snapshot) bool { return true }), active)[0].Key)
	require.True(t, tw.state().Entries["a2"].SettledAt.IsZero(), "closing a tab settles nothing")

	require.NoError(t, tw.rex.ExitBlock(work, rootBlock))
	tw.waitSnapshot(func(s snapshot.Snapshot) bool {
		rows := section(s, active)
		return len(rows) == 2 && rows[0].Key == "a1" && rows[0].Closed && rows[1].Closed &&
			rows[0].Status == triage.StatusIdle
	})
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())
}

// Rex restarting while no watcher runs closes every tab, and that settles
// nothing either.
func TestATabClosedWhileNoWatcherRanStaysListed(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.Entries["a1"] = triage.Entry{LastStatus: triage.StatusDone}
	})
	tw.start()

	row := tw.waitSection("a1", active)
	require.True(t, row.Closed)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())
}

func section(s snapshot.Snapshot, name string) []snapshot.Row {
	for _, sec := range s.Sections {
		if string(sec.Name) == name {
			return sec.Rows
		}
	}
	return nil
}

// An agent can open its pull request in another repository than its
// worktree's, where no branch of the worktree finds it.
func TestALaunchedAgentsScreenFindsAPullRequestItsBranchesDoNot(t *testing.T) {
	tw := newTestWatcher(t)
	repo := newRepo(t, "fix-login")
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = inWorktree(work, repo) })
	tw.gh.set(77, ghPR{state: "OPEN"}, "")
	tw.rex.SetCapture(block, "Created "+prURL(77)+"\n")
	tw.start()

	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))
	tw.status(work, block, idle)
	tw.waitRow("a1", func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
	tw.clock.Advance(time.Second)
	row, _ := tw.waitRow("a1", headline(state.PRStateOpen))
	require.Equal(t, 77, row.PullRequests[0].Number)
	require.Equal(t, state.SourceCapture, row.PullRequests[0].Source)
}
