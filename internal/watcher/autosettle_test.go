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
func mergedAgent(t *testing.T) (h *harness, app, work, editor, tab string) {
	h = newHarness(t)
	work = h.rex.AddSession("work")
	editor, _ = h.tab(work, "")
	tab, block := h.tab(work, "agent-inbox:a1")
	app = h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.gh.set(912, ghPR{state: "OPEN"}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.waitLog(heardApp)
	h.clock.Advance(time.Second)
	h.waitRow("a1", headline(state.PRStateOpen))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	return h, app, work, editor, tab
}

func TestAutoSettleHeldWhileTabShown(t *testing.T) {
	h, app, work, editor, tab := mergedAgent(t)
	require.NoError(t, h.rex.Display(app, work, tab))
	h.waitRow("a1", func(r snapshot.Row) bool { return r.Read })

	h.clock.Advance(pulls.RefreshAfter)
	h.waitRow("a1", headline(state.PRStateMerged))
	require.Empty(t, h.rex.ClosedWindows(), "the tab you are looking at stays open")

	require.NoError(t, h.rex.Display(app, work, editor))
	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
}

func TestAutoSettleHeldWhilePinned(t *testing.T) {
	h, _, _, _, _ := mergedAgent(t)
	h.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	h.waitSection("a1", pinned)

	h.clock.Advance(pulls.RefreshAfter)
	h.waitRow("a1", headline(state.PRStateMerged))
	require.Empty(t, h.rex.ClosedWindows())
	require.True(t, h.state().Entries["a1"].SettledAt.IsZero())

	h.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	h.waitSection("a1", settled)
}

func TestAutoSettleNeverClosesFoundAgent(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	_, block := h.tab(work, "")
	app := h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.Display(app, work, editor))
	h.gh.set(77, ghPR{state: "MERGED", closedAt: t0}, "")
	h.rex.SetCapture(block, "Opened "+prURL(77)+"\n")
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.start()

	h.waitRow(block, func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
	h.clock.Advance(time.Second)
	row, section := h.waitRow(block, headline(state.PRStateMerged))
	require.Equal(t, active, section)
	require.Equal(t, state.SourceCapture, row.PullRequests[0].Source)
	require.Empty(t, h.rex.ClosedWindows())
	require.NotContains(t, h.log.String(), "closed a tab")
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
			h := newHarness(t)
			work := h.rex.AddSession("work")
			editor, _ := h.tab(work, "")
			tab, block := h.tab(work, "agent-inbox:a1")
			app := h.rex.AddApp("Rex", work)
			require.NoError(t, h.rex.SetStatus(work, block, blocked))
			require.NoError(t, h.rex.SetStatus(work, block, rex.StatusRecord{ID: "sub", State: c.child}))
			h.gh.set(912, ghPR{state: "OPEN"}, "")
			h.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
			})
			h.start()
			require.NoError(t, h.rex.Display(app, work, editor))
			h.waitLog(heardApp)
			h.clock.Advance(time.Second)
			h.waitRow("a1", headline(state.PRStateOpen))

			h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			h.clock.Advance(pulls.RefreshAfter)
			if c.closes {
				h.waitSection("a1", settled)
				require.Equal(t, []string{tab}, h.rex.ClosedWindows())
				return
			}
			h.waitRow("a1", headline(state.PRStateMerged))
			require.Empty(t, h.rex.ClosedWindows())
		})
	}
}

func TestAutoSettleClosesTheTabWithItsParkedInbox(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	tab, block := h.tab(work, "agent-inbox:a1")
	_, err := h.rex.AddBlock(work, tab, rex.ParkedLabel)
	require.NoError(t, err)
	app := h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.clock.Advance(time.Second)

	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
}

func TestAutoSettleClosesTheTabWithTheRexdiffBesideTheAgent(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	tab, block := h.tab(work, "agent-inbox:a1")
	diff, err := h.rex.AddBlock(work, tab, "rexdiff")
	require.NoError(t, err)
	app := h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
		st.Diffs["a1"] = diff
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.clock.Advance(time.Second)

	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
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
			h := newHarness(t)
			work := h.rex.AddSession("work")
			editor, _ := h.tab(work, "")
			tab, block := h.tab(work, "agent-inbox:a1")
			_, err := h.rex.AddBlock(work, tab, rex.ParkedLabel)
			require.NoError(t, err)
			sub, err := h.rex.AddBlock(work, tab, "opus-review")
			require.NoError(t, err)
			require.NoError(t, h.rex.SetDir(work, sub, c.subDir))
			app := h.rex.AddApp("Rex", work)
			require.NoError(t, h.rex.SetStatus(work, block, idle))
			require.NoError(t, h.rex.SetStatus(work, sub, c.sub))
			h.gh.set(912, ghPR{state: "OPEN"}, "")
			h.gh.set(77, ghPR{state: "OPEN"}, "")
			h.rex.SetCapture(sub, "Reviewing "+prURL(77)+"\n")
			h.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
			})
			if c.secondAgent {
				second, err := h.rex.AddBlock(work, tab, "agent-inbox:a2")
				require.NoError(t, err)
				require.NoError(t, h.rex.SetStatus(work, second, working))
				h.edit(func(st *state.State) { st.Records["a2"] = launched(work, "/r/app") })
			}
			h.start()
			require.NoError(t, h.rex.Display(app, work, editor))
			h.waitLog(heardApp)
			h.clock.Advance(time.Second)
			h.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == c.subDir && r.Parent == c.parent })
			h.waitRow("a1", headline(state.PRStateOpen))
			if c.sub == idle {
				h.waitRow(sub, func(r snapshot.Row) bool { return len(r.PullRequests) == 1 })
			}

			h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			h.clock.Advance(pulls.RefreshAfter)
			switch c.closes {
			case "the tab":
				h.waitSection("a1", settled)
				require.Equal(t, []string{tab}, h.rex.ClosedWindows(), "the sub-agent's open pull request holds nothing")
				require.Empty(t, h.rex.ClosedBlocks())
			case "the agent":
				h.waitSection("a1", settled)
				require.Empty(t, h.rex.ClosedWindows())
				require.Equal(t, []string{block}, h.rex.ClosedBlocks())
			default:
				h.waitRow("a1", headline(state.PRStateMerged))
				require.Empty(t, h.rex.ClosedWindows())
				require.Empty(t, h.rex.ClosedBlocks())
			}
		})
	}
}

func TestAnAdoptedSubAgentOutlivesTheAgentOnItsOwn(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	tab, block := h.tab(work, "agent-inbox:a1")
	sub, err := h.rex.AddBlock(work, tab, "opus-review")
	require.NoError(t, err)
	require.NoError(t, h.rex.SetDir(work, sub, "/r/app"))
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	require.NoError(t, h.rex.SetStatus(work, sub, blocked))
	h.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	h.start()
	h.waitRow(sub, func(r snapshot.Row) bool { return r.Parent == "a1" })

	require.NoError(t, h.rex.CloseBlock(t.Context(), work, block))

	h.waitSection("a1", settled)
	row := h.waitSection(sub, needsYou)
	require.Empty(t, row.Parent)
	require.Equal(t, map[string]string{sub: ""}, h.state().Adopted)
}

func TestASubAgentIsAdoptedOnceRexSaysWhereItWorks(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	tab, block := h.tab(work, "agent-inbox:a1")
	sub, err := h.rex.AddBlock(work, tab, "opus-review")
	require.NoError(t, err)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	require.NoError(t, h.rex.SetStatus(work, sub, working))
	h.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	h.start()
	h.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == "" && r.Parent == "" })
	require.NoError(t, h.rex.SetStatus(work, sub, idle))
	h.waitRow(sub, hasStatus(triage.StatusIdle))
	require.NoError(t, h.rex.SetStatus(work, sub, working))
	h.waitRow(sub, hasStatus(triage.StatusWorking))
	require.Equal(t, 1, h.rex.ProcessAsked(sub), "not asked again on every event")

	require.NoError(t, h.rex.SetDir(work, sub, "/r/app"))
	h.clock.Advance(time.Second)
	require.NoError(t, h.rex.SetStatus(work, sub, idle))

	h.waitRow(sub, func(r snapshot.Row) bool { return r.Dir == "/r/app" && r.Parent == "a1" })
}

func TestAutoSettleClosesOnlyTheAgentInASplitTab(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	tab, block := h.tab(work, "agent-inbox:a1")
	shell, err := h.rex.AddBlock(work, tab, "")
	require.NoError(t, err)
	app := h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.clock.Advance(time.Second)

	h.waitSection("a1", settled)
	require.Empty(t, h.rex.ClosedWindows())
	require.Equal(t, []string{block}, h.rex.ClosedBlocks())
	view, err := h.rex.View(t.Context(), work)
	require.NoError(t, err)
	require.Len(t, view.Windows, 2)
	require.Equal(t, shell, view.Windows[1].Blocks[0].ID, "the shell beside the agent stays")
}

// Rex says which tab an app shows only when the app next sizes a block,
// so a watcher that has just started or reconnected doesn't know yet.
func TestAutoSettleWaitsToHearWhatEachAppShows(t *testing.T) {
	cases := []struct {
		name   string
		before func(h *harness, app, work, editor string)
	}{
		{name: "a watcher just started"},
		{
			name: "a watcher that lost its event stream",
			before: func(h *harness, app, work, editor string) {
				require.NoError(h.t, h.rex.Display(app, work, editor))
				h.rex.GoAway()
				h.waitLog("reconnecting")
				h.clock.Advance(time.Second)
				h.waitLog("reconnected")
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			work := h.rex.AddSession("work")
			editor, _ := h.tab(work, "")
			tab, block := h.tab(work, "agent-inbox:a1")
			app := h.rex.AddApp("Rex", work)
			require.NoError(t, h.rex.SetStatus(work, block, idle))
			h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
			pr := state.PullRequest{URL: prURL(912), Number: 912, State: state.PRStateOpen, Source: state.SourceCapture}
			h.edit(func(st *state.State) {
				st.Records["a1"] = launched(work, "/r/app")
				st.PullRequests["a1"] = []state.PullRequest{pr}
			})
			h.start()
			if c.before != nil {
				c.before(h, app, work, editor)
			}

			h.edit(func(st *state.State) {
				pr.State, pr.ResolvedAt = state.PRStateMerged, unixtime.At(t0)
				st.PullRequests["a1"] = []state.PullRequest{pr}
			})
			h.waitRow("a1", headline(state.PRStateMerged))
			require.Empty(t, h.rex.ClosedWindows(), "the app may be showing the tab")
			held := heldBy("Rex (" + app + ")")
			h.waitLog(held)
			h.heartbeat()
			require.Equal(t, 1, strings.Count(h.log.String(), held), "the hold is logged once")

			require.NoError(t, h.rex.Display(app, work, editor))
			h.waitSection("a1", settled)
			require.Equal(t, []string{tab}, h.rex.ClosedWindows())
		})
	}
}

// heldBy is the log line for a1 held by apps.
func heldBy(apps string) string {
	return `msg="holding a tab open until each Rex app shows a tab" agent=a1 apps="` + apps + `"`
}

func TestAutoSettleLogsAHoldAgainWhenWhatHoldsItChanges(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	tab, block := h.tab(work, "agent-inbox:a1")
	mac := h.rex.AddApp("Mac", work)
	require.NoError(t, h.rex.SetStatus(work, block, idle))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
	})
	h.start()
	h.waitLog(heldBy("Mac (" + mac + ")"))

	phone := h.rex.AddApp("Phone", work)
	require.NoError(t, h.rex.Display(mac, work, editor))
	byPhone := heldBy("Phone (" + phone + ")")
	h.waitLog(byPhone)

	h.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	h.waitSection("a1", pinned)
	h.entry("a1", func(e *triage.Entry) { e.TogglePin(t0) })
	require.Eventually(t, func() bool { return strings.Count(h.log.String(), byPhone) == 2 }, waitFor, time.Millisecond,
		"a hold that ends and starts again is logged again:\n%s", h.log)
	require.Empty(t, h.rex.ClosedWindows())

	require.NoError(t, h.rex.Display(phone, work, editor))
	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
}

// restoredAgent starts a watcher on a launched agent restored after its
// pull request merged, idle in tab old, with the app showing another tab.
func restoredAgent(t *testing.T) (h *harness, app, work, editor, old string) {
	h = newHarness(t)
	work = h.rex.AddSession("work")
	editor, _ = h.tab(work, "")
	_, old = h.tab(work, "agent-inbox:a1")
	app = h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, old, idle))
	h.gh.set(912, ghPR{state: "MERGED", closedAt: t0}, "")
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
		st.Entries["a1"] = triage.Entry{RevivedAt: unixtime.At(t0), RevivedPRs: []string{prURL(912)}}
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.waitLog(heardApp)
	h.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == old })
	return h, app, work, editor, old
}

// A restore opens its new tab before it writes the state, so the watcher
// can read the restore before it hears of the tab.
func TestARestoreOutlivesTheCloseBeforeIt(t *testing.T) {
	h, app, work, editor, old := restoredAgent(t)
	require.NoError(t, h.rex.ExitBlock(work, old, 0))
	h.rex.GoAway()
	_, restored := h.tab(work, "agent-inbox:a1")
	h.waitLog("reconnecting")

	entry := h.state().Entries["a1"]
	require.True(t, entry.SettledAt.IsZero(), "the restore is kept")
	require.Equal(t, t0, entry.RevivedAt.UTC())

	h.clock.Advance(time.Second)
	h.waitLog("reconnected")
	require.NoError(t, h.rex.Display(app, work, editor))
	require.NoError(t, h.rex.SetStatus(work, restored, idle))
	h.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == restored && r.Status == triage.StatusIdle })
	require.Empty(t, h.rex.ClosedWindows(), "the restore holds until a new pull request resolves")
}

func TestARestoredAgentWhoseTabClosesSettles(t *testing.T) {
	h, _, work, _, old := restoredAgent(t)
	require.NoError(t, h.rex.ExitBlock(work, old, 0))
	h.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == "" })

	h.clock.Advance(time.Second)
	require.Eventually(t, func() bool { return !h.state().Entries["a1"].SettledAt.IsZero() }, waitFor, time.Millisecond)
}

func TestAutoSettleHoldsForARestoredChild(t *testing.T) {
	h := newHarness(t)
	work := h.rex.AddSession("work")
	editor, _ := h.tab(work, "")
	_, rootBlock := h.tab(work, "agent-inbox:a1")
	_, childBlock := h.tab(work, "agent-inbox:a2")
	app := h.rex.AddApp("Rex", work)
	require.NoError(t, h.rex.SetStatus(work, rootBlock, idle))
	require.NoError(t, h.rex.SetStatus(work, childBlock, idle))
	h.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		child := launched(work, "/r/app-child")
		child.Parent = "a1"
		st.Records["a2"] = child
		st.PullRequests["a1"] = []state.PullRequest{{
			URL: prURL(912), Number: 912, State: state.PRStateMerged, ResolvedAt: unixtime.At(t0), Source: state.SourceCapture,
		}}
		st.Entries["a2"] = triage.Entry{RevivedAt: unixtime.At(t0), RevivedPRs: []string{prURL(912)}}
	})
	h.start()
	require.NoError(t, h.rex.Display(app, work, editor))
	h.waitLog(heardApp)
	h.heartbeat()

	require.Empty(t, h.rex.ClosedWindows(), "the child was restored to ask it something")
}

// What the watcher can't record it hasn't fully seen, so it doesn't act on it.
func TestAutoSettleWaitsWhileTheStateCantBeWritten(t *testing.T) {
	h, _, _, _, tab := mergedAgent(t)
	require.NoError(t, os.Chmod(h.dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(h.dir, 0o700) })
	const failed = "recording what Rex shows"

	h.clock.Advance(pulls.RefreshAfter)
	h.waitLog(failed)
	h.clock.Advance(time.Second)
	require.Eventually(t, func() bool { return strings.Count(h.log.String(), failed) >= 2 }, waitFor, time.Millisecond)
	require.Empty(t, h.rex.ClosedWindows())

	require.NoError(t, os.Chmod(h.dir, 0o700))
	h.clock.Advance(time.Second)
	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
}

func TestAHungGHCallGivesUpAndIsTriedAgain(t *testing.T) {
	watcher.ShortenTimeouts(t, 10*time.Millisecond)
	h, _, _, _, tab := mergedAgent(t)
	h.gh.mu.Lock()
	h.gh.hangs = 1
	h.gh.mu.Unlock()

	h.clock.Advance(pulls.RefreshAfter)
	h.waitLog("context deadline exceeded")
	h.clock.Advance(pulls.RefreshAfter)
	h.waitSection("a1", settled)
	require.Equal(t, []string{tab}, h.rex.ClosedWindows())
}
