package watcher_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

// mergedAgent starts a watcher on one launched agent, idle in its own tab
// with pull request 912 already found and open, and the app showing
// another tab.
func mergedAgent(t *testing.T) (tw *testWatcher, app, work, editor, tab string) {
	tw = newTestWatcher(t)
	work = tw.rex.AddSession("work")
	editor, _ = tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	app = tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.set(912, ghPR{state: "OPEN"}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.clock.Advance(time.Second)
	tw.waitRow("a1", headline(state.PRStateOpen))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	return tw, app, work, editor, tab
}

func TestAutoSettleDiscoversHiddenHyperlinkInSharedCheckout(t *testing.T) {
	cases := []struct {
		name     string
		closedAt time.Time
		settles  bool
	}{
		{name: "merged after the agent began", closedAt: t0, settles: true},
		{name: "merged before the agent began stays a mention", closedAt: t0.Add(-2 * time.Hour), settles: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tw := newTestWatcher(t)
			work := tw.rex.AddSession("work")
			editor, _ := tw.tab(work, "")
			tab, block := tw.tab(work, "agent-inbox:a1")
			app := tw.rex.AddApp("Rex", work)
			tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
			tw.gh.set(1156, ghPR{state: "MERGED", closedAt: c.closedAt}, "")
			tw.rex.SetCapture(block, "Opened \x1b[0m\x1b[38;5;6m\x1b]8;;"+prURL(1156)+"\x1b\\PR #1156\x1b[0m\x1b]8;;\x1b\\ for review.\r\n")
			tw.start()
			require.NoError(t, tw.rex.Display(app, work, editor))
			tw.waitLog(heardApp)

			tw.status(work, block, working)
			tw.waitRow("a1", hasStatus(triage.StatusWorking))
			tw.status(work, block, idle)
			tw.waitRow("a1", func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
			tw.clock.Advance(time.Second)

			if c.settles {
				row := tw.waitSection("a1", settled)
				require.Equal(t, 1156, row.PullRequests[0].Number)
				require.Equal(t, state.SourceCapture, row.PullRequests[0].Source)
				require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
				return
			}
			row, section := tw.waitRow("a1", headline(state.PRStateMerged))
			require.Equal(t, active, section)
			require.Equal(t, 1156, row.PullRequests[0].Number)
			require.Equal(t, state.SourceCapture, row.PullRequests[0].Source)
			tw.heartbeat()
			require.Empty(t, tw.rex.ClosedWindows())
		})
	}
}

func TestAutoSettleHeldWhileTabShown(t *testing.T) {
	tw, app, work, editor, tab := mergedAgent(t)
	require.NoError(t, tw.rex.Display(app, work, tab))
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.Read })

	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitRow("a1", headline(state.PRStateMerged))
	require.Empty(t, tw.rex.ClosedWindows(), "the tab you are looking at stays open")

	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
}

func TestAutoSettleHeldWhilePinned(t *testing.T) {
	tw, _, _, _, _ := mergedAgent(t)
	tw.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	tw.waitSection("a1", pinned)

	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitRow("a1", headline(state.PRStateMerged))
	require.Empty(t, tw.rex.ClosedWindows())
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())

	tw.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	tw.waitSection("a1", settled)
}

func TestAutoSettleNeverClosesFoundAgent(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	_, block := tw.tab(work, "")
	app := tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.gh.set(77, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.rex.SetCapture(block, "Opened "+prURL(77)+"\n")
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.start()

	tw.waitRow(block, func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
	tw.clock.Advance(time.Second)
	row, section := tw.waitRow(block, headline(state.PRStateMerged))
	require.Equal(t, active, section)
	require.Equal(t, state.SourceCapture, row.PullRequests[0].Source)
	require.Empty(t, tw.rex.ClosedWindows())
	require.NotContains(t, tw.log.String(), "closed a tab")
}

// A blocked root is no reason to hold a tab, but a record at work or in
// error under it is.
func TestAutoSettleHeldWhileAnyRecordWorksOrFails(t *testing.T) {
	cases := []struct {
		name   string
		child  string
		closes bool
	}{
		{name: "a finished sub-agent", child: "done", closes: true},
		{name: "a sub-agent at work", child: "working"},
		{name: "a sub-agent in error", child: "error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tw := newTestWatcher(t)
			work := tw.rex.AddSession("work")
			editor, _ := tw.tab(work, "")
			tab, block := tw.tab(work, "agent-inbox:a1")
			app := tw.rex.AddApp("Rex", work)
			require.NoError(t, tw.rex.SetStatus(work, block, blocked))
			require.NoError(t, tw.rex.SetStatus(work, block, rex.StatusRecord{ID: "sub", State: c.child}))
			tw.gh.set(912, ghPR{state: "OPEN"}, "")
			tw.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
			})
			tw.start()
			require.NoError(t, tw.rex.Display(app, work, editor))
			tw.waitLog(heardApp)
			tw.clock.Advance(time.Second)
			tw.waitRow("a1", headline(state.PRStateOpen))

			tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			tw.clock.Advance(pulls.RefreshAfter)
			if c.closes {
				tw.waitSection("a1", settled)
				require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
				return
			}
			tw.waitRow("a1", headline(state.PRStateMerged))
			require.Empty(t, tw.rex.ClosedWindows())
		})
	}
}

func TestAutoSettleClosesTheTabWithItsParkedInbox(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	_, err := tw.rex.AddBlock(work, tab, rex.ParkedLabel)
	require.NoError(t, err)
	app := tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.clock.Advance(time.Second)

	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
}

func TestAutoSettleAdoptsASubAgentSplitIntoTheTab(t *testing.T) {
	cases := []struct {
		name        string
		subDir      string
		sub         rex.StatusRecord
		secondAgent bool
		parent      string
		closes      string
	}{
		{name: "a finished sub-agent in the agent's directory", subDir: "/r/app/sub", sub: idle, parent: "a1", closes: "the tab"},
		{name: "a sub-agent at work", subDir: "/r/app", sub: working, parent: "a1", closes: "nothing"},
		{name: "an agent working somewhere else", subDir: "/r/other", sub: idle, closes: "the agent"},
		{name: "a tab of two launched agents", subDir: "/r/app", sub: idle, secondAgent: true, closes: "the agent"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tw := newTestWatcher(t)
			work := tw.rex.AddSession("work")
			editor, _ := tw.tab(work, "")
			tab, block := tw.tab(work, "agent-inbox:a1")
			_, err := tw.rex.AddBlock(work, tab, rex.ParkedLabel)
			require.NoError(t, err)
			sub, err := tw.rex.AddBlock(work, tab, "opus-review")
			require.NoError(t, err)
			require.NoError(t, tw.rex.SetDir(work, sub, c.subDir))
			app := tw.rex.AddApp("Rex", work)
			require.NoError(t, tw.rex.SetStatus(work, block, idle))
			require.NoError(t, tw.rex.SetStatus(work, sub, c.sub))
			tw.gh.set(912, ghPR{state: "OPEN"}, "")
			tw.gh.set(77, ghPR{state: "OPEN"}, "")
			tw.rex.SetCapture(sub, "Reviewing "+prURL(77)+"\n")
			tw.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
			})
			if c.secondAgent {
				second, err := tw.rex.AddBlock(work, tab, "agent-inbox:a2")
				require.NoError(t, err)
				require.NoError(t, tw.rex.SetStatus(work, second, working))
				tw.edit(func(st *state.State) { st.Records["a2"] = launched(work, "/r/app") })
			}
			tw.start()
			require.NoError(t, tw.rex.Display(app, work, editor))
			tw.waitLog(heardApp)
			tw.clock.Advance(time.Second)
			tw.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == c.subDir && r.Parent == c.parent })
			tw.waitRow("a1", headline(state.PRStateOpen))
			if c.sub == idle {
				tw.waitRow(sub, func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
			}

			tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			tw.clock.Advance(pulls.RefreshAfter)
			switch c.closes {
			case "the tab":
				tw.waitSection("a1", settled)
				require.Equal(t, []string{tab}, tw.rex.ClosedWindows(), "the sub-agent's open pull request holds nothing")
				require.Empty(t, tw.rex.ClosedBlocks())
			case "the agent":
				tw.waitSection("a1", settled)
				require.Empty(t, tw.rex.ClosedWindows())
				require.Equal(t, []string{block}, tw.rex.ClosedBlocks())
			default:
				tw.waitRow("a1", headline(state.PRStateMerged))
				require.Empty(t, tw.rex.ClosedWindows())
				require.Empty(t, tw.rex.ClosedBlocks())
			}
		})
	}
}

func TestAnAdoptedSubAgentOutlivesTheAgentOnItsOwn(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, block := tw.tab(work, "agent-inbox:a1")
	sub, err := tw.rex.AddBlock(work, tab, "opus-review")
	require.NoError(t, err)
	require.NoError(t, tw.rex.SetDir(work, sub, "/r/app"))
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	require.NoError(t, tw.rex.SetStatus(work, sub, blocked))
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.waitRow(sub, func(r snapshot.Row) bool { return r.Parent == "a1" })

	require.NoError(t, tw.rex.CloseBlock(t.Context(), work, block))

	tw.waitRow("a1", func(r snapshot.Row) bool { return r.Closed })
	row := tw.waitSection(sub, needsYou)
	require.Empty(t, row.Parent)
	require.Equal(t, map[string]string{sub: ""}, tw.state().Adopted)
}

func TestASubAgentIsAdoptedOnceRexSaysWhereItWorks(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, block := tw.tab(work, "agent-inbox:a1")
	sub, err := tw.rex.AddBlock(work, tab, "opus-review")
	require.NoError(t, err)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	require.NoError(t, tw.rex.SetStatus(work, sub, working))
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == "" && r.Parent == "" })
	require.NoError(t, tw.rex.SetStatus(work, sub, idle))
	tw.waitRow(sub, hasStatus(triage.StatusIdle))
	require.NoError(t, tw.rex.SetStatus(work, sub, working))
	tw.waitRow(sub, hasStatus(triage.StatusWorking))
	require.Equal(t, 1, tw.rex.DirAsked(sub), "not asked again on every event")

	require.NoError(t, tw.rex.SetDir(work, sub, "/r/app"))
	tw.clock.Advance(time.Second)
	require.NoError(t, tw.rex.SetStatus(work, sub, idle))

	tw.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == "/r/app" && r.Parent == "a1" })
}

func TestAutoSettleClosesOnlyTheAgentInASplitTab(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	shell, err := tw.rex.AddBlock(work, tab, "")
	require.NoError(t, err)
	app := tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.clock.Advance(time.Second)

	tw.waitSection("a1", settled)
	require.Empty(t, tw.rex.ClosedWindows())
	require.Equal(t, []string{block}, tw.rex.ClosedBlocks())
	view, err := tw.rex.View(t.Context(), work)
	require.NoError(t, err)
	require.Len(t, view.Windows, 2)
	require.Equal(t, shell, view.Windows[1].Blocks[0].ID, "the shell beside the agent stays")
}

// Rex says which tab an app shows only when the app next sizes a block,
// so a watcher that has just started or reconnected doesn't know yet.
func TestAutoSettleWaitsToHearWhatEachAppShows(t *testing.T) {
	cases := []struct {
		name   string
		before func(tw *testWatcher, app, work, editor string)
	}{
		{name: "a watcher just started"},
		{
			name: "a watcher that lost its event stream",
			before: func(tw *testWatcher, app, work, editor string) {
				require.NoError(tw.t, tw.rex.Display(app, work, editor))
				tw.rex.GoAway()
				tw.waitLog("reconnecting")
				tw.clock.Advance(time.Second)
				tw.waitLog("reconnected")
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
			require.NoError(t, tw.rex.SetStatus(work, block, idle))
			tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			pr := state.PullRequest{URL: prURL(912), Number: 912, State: state.PRStateOpen, Source: state.SourceCapture}
			tw.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{pr}
			})
			tw.start()
			if c.before != nil {
				c.before(tw, app, work, editor)
			}

			tw.edit(func(st *state.State) {
				pr.State, pr.ResolvedAt = state.PRStateMerged, unixtime.At(t0)
				st.PullRequests["a1"] = []state.PullRequest{pr}
			})
			tw.waitRow("a1", headline(state.PRStateMerged))
			require.Empty(t, tw.rex.ClosedWindows(), "the app may be showing the tab")
			held := heldBy("Rex (" + app + ")")
			tw.waitLog(held)
			tw.heartbeat()
			require.Equal(t, 1, strings.Count(tw.log.String(), held), "the hold is logged once")

			require.NoError(t, tw.rex.Display(app, work, editor))
			tw.waitSection("a1", settled)
			require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
		})
	}
}

// heldBy is the log line for a1 held by apps.
func heldBy(apps string) string {
	return `msg="holding a tab open until each Rex app shows a tab" agent=a1 apps="` + apps + `"`
}

func TestAutoSettleLogsAHoldAgainWhenWhatHoldsItChanges(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	mac := tw.rex.AddApp("Mac", work)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
	})
	tw.start()
	tw.waitLog(heldBy("Mac (" + mac + ")"))

	phone := tw.rex.AddApp("Phone", work)
	require.NoError(t, tw.rex.Display(mac, work, editor))
	byPhone := heldBy("Phone (" + phone + ")")
	tw.waitLog(byPhone)

	tw.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	tw.waitSection("a1", pinned)
	tw.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	require.Eventually(t, func() bool { return strings.Count(tw.log.String(), byPhone) == 2 }, waitFor, time.Millisecond,
		"a hold that ends and starts again is logged again:\n%s", tw.log)
	require.Empty(t, tw.rex.ClosedWindows())

	require.NoError(t, tw.rex.Display(phone, work, editor))
	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
}

// restoredAgent starts a watcher on a launched agent restored after its
// pull request merged, idle in tab old, with the app showing another tab.
func restoredAgent(t *testing.T) (tw *testWatcher, app, work, editor, old string) {
	tw = newTestWatcher(t)
	work = tw.rex.AddSession("work")
	editor, _ = tw.tab(work, "")
	_, old = tw.tab(work, "agent-inbox:a1")
	app = tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, old, idle))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
		st.Entries["a1"] = triage.Entry{RevivedAt: unixtime.At(t0), RevivedPRs: []string{prURL(912)}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == old })
	return tw, app, work, editor, old
}

// A restore opens its new tab before it writes the state, so the watcher
// can read the restore before it hears of the tab.
func TestARestoreOutlivesTheCloseBeforeIt(t *testing.T) {
	tw, app, work, editor, old := restoredAgent(t)
	require.NoError(t, tw.rex.ExitBlock(work, old))
	tw.rex.GoAway()
	_, restored := tw.tab(work, "agent-inbox:a1")
	tw.waitLog("reconnecting")

	entry := tw.state().Entries["a1"]
	require.True(t, entry.SettledAt.IsZero(), "the restore is kept")
	require.Equal(t, t0, entry.RevivedAt.UTC())

	tw.clock.Advance(time.Second)
	tw.waitLog("reconnected")
	require.NoError(t, tw.rex.Display(app, work, editor))
	require.NoError(t, tw.rex.SetStatus(work, restored, idle))
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == restored && r.Status == triage.StatusIdle })
	require.Empty(t, tw.rex.ClosedWindows(), "the restore holds until a new pull request resolves")
}

// Auto-settle settles every member, a child whose tab closed earlier too,
// so the family can be reaped.
func TestAutoSettleSettlesAChildWhoseTabClosedEarlier(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	tab, block := tw.tab(work, "agent-inbox:a1")
	app := tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
		child := launched(work, "/r/app")
		child.Name, child.Parent = "review", "a1"
		st.Records["a2"] = child
		st.Entries["a2"] = triage.Entry{LastStatus: triage.StatusDone}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.clock.Advance(time.Second)

	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
	require.Eventually(t, func() bool {
		st := tw.state()
		return !st.Entries["a1"].SettledAt.IsZero() && !st.Entries["a2"].SettledAt.IsZero()
	}, waitFor, time.Millisecond)
}

func TestAutoSettleHoldsForARestoredChild(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "")
	_, rootBlock := tw.tab(work, "agent-inbox:a1")
	_, childBlock := tw.tab(work, "agent-inbox:a2")
	app := tw.rex.AddApp("Rex", work)
	require.NoError(t, tw.rex.SetStatus(work, rootBlock, idle))
	require.NoError(t, tw.rex.SetStatus(work, childBlock, idle))
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		child := launched(work, "/r/app-child")
		child.Parent = "a1"
		st.Records["a2"] = child
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
		st.Entries["a2"] = triage.Entry{RevivedAt: unixtime.At(t0), RevivedPRs: []string{prURL(912)}}
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)
	tw.heartbeat()

	require.Empty(t, tw.rex.ClosedWindows(), "the child was restored to ask it something")
}

// What the watcher can't record it hasn't fully seen, so it doesn't act on it.
func TestAutoSettleWaitsWhileTheStateCantBeWritten(t *testing.T) {
	tw, _, _, _, tab := mergedAgent(t)
	require.NoError(t, os.Chmod(tw.dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(tw.dir, 0o700) })
	const failed = "recording what Rex shows"

	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitLog(failed)
	tw.clock.Advance(time.Second)
	require.Eventually(t, func() bool { return strings.Count(tw.log.String(), failed) >= 2 }, waitFor, time.Millisecond)
	require.Empty(t, tw.rex.ClosedWindows())

	require.NoError(t, os.Chmod(tw.dir, 0o700))
	tw.clock.Advance(time.Second)
	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
}

func TestAHungGHCallGivesUpAndIsTriedAgain(t *testing.T) {
	watcher.ShortenTimeouts(t, 10*time.Millisecond)
	tw, _, _, _, tab := mergedAgent(t)
	tw.gh.mu.Lock()
	tw.gh.hangs = 1
	tw.gh.mu.Unlock()

	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitLog("context deadline exceeded")
	tw.clock.Advance(pulls.RefreshAfter)
	tw.waitSection("a1", settled)
	require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
}
