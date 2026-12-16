package watcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

const claudeSession = "0e5f3c2a-7d41-4c1b-9a8e-2f6b1d0c9e73"

func (tw *testWatcher) claudeTitles(titles ...string) {
	tw.t.Helper()
	dir := filepath.Join(tw.home, ".claude", "projects", "-work")
	require.NoError(tw.t, os.MkdirAll(dir, 0o755))
	body := ""
	for _, title := range titles {
		body += `{"type":"ai-title","aiTitle":"` + title + `","sessionId":"` + claudeSession + `"}` + "\n"
	}
	require.NoError(tw.t, os.WriteFile(filepath.Join(dir, claudeSession+".jsonl"), []byte(body), 0o600))
}

func (tw *testWatcher) windowLabel(session, window string) string {
	tw.t.Helper()
	view, err := tw.rex.View(tw.t.Context(), session)
	require.NoError(tw.t, err)
	for _, w := range view.Windows {
		if w.ID == window {
			return w.Label
		}
	}
	return ""
}

func labeled(label string) func(snapshot.Row) bool {
	return func(r snapshot.Row) bool { return r.Label == label }
}

func TestALaunchedAgentTakesClaudesTitle(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, err := tw.rex.AddWindow(work, "fix-login")
	require.NoError(t, err)
	_, err = tw.rex.AddBlock(work, tab, "agent-inbox:a1")
	require.NoError(t, err)
	tw.edit(func(st *state.State) {
		rec := launched(work, t.TempDir())
		rec.SessionID = claudeSession
		st.Records["a1"] = rec
	})
	tw.start()
	tw.waitRow("a1", labeled("fix-login"))

	tw.claudeTitles("Clone the repo", "Fix the login redirect loop")
	tw.clock.Advance(30 * time.Second)
	tw.waitRow("a1", labeled("Fix the login redirect loop"))
	require.Equal(t, "Fix the login redirect loop", tw.state().Records["a1"].Title)
	require.Eventually(t, func() bool { return tw.windowLabel(work, tab) == "Fix the login redirect loop" }, waitFor, time.Millisecond)

	// A tab renamed by hand keeps its name; the row still follows Claude.
	require.NoError(t, tw.rex.SetWindowLabel(t.Context(), work, tab, "mine"))
	tw.claudeTitles("Fix the Safari login redirect")
	tw.clock.Advance(30 * time.Second)
	tw.waitRow("a1", labeled("Fix the Safari login redirect"))
	require.Equal(t, "mine", tw.windowLabel(work, tab))
}

func TestLaunchedAgentWithoutTitleFinderUsesAndPersistsOSCTitle(t *testing.T) {
	tw := newTestWatcher(t)
	tw.cfg.Harnesses = append(tw.cfg.Harnesses, harness.Harness{
		Name:   "prguide",
		App:    "prguide",
		Start:  []string{"prguide", "{prompt}"},
		Resume: []string{"prguide", "--resume"},
	})
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) {
		rec := launched(work, t.TempDir())
		rec.Harness = "prguide"
		rec.Name = "https-github-com-acme-widgets-pull-9"
		st.Records["a1"] = rec
	})
	tw.start()
	tw.waitRow("a1", labeled("https-github-com-acme-widgets-pull-9"))
	require.Empty(t, tw.state().Records["a1"].Title)

	// OSC 7501 title overrides launch name and persists to the record.
	tw.status(work, block, rex.StatusRecord{
		State: "working",
		App:   "prguide",
		Title: "Review acme/widgets#9 - Fix it",
	})
	tw.waitRow("a1", labeled("Review acme/widgets#9 - Fix it"))
	require.Equal(t, "Review acme/widgets#9 - Fix it", tw.state().Records["a1"].Title)

	// Updated OSC 7501 title replaces the persisted title.
	tw.status(work, block, rex.StatusRecord{
		State: "working",
		App:   "prguide",
		Title: "Review acme/widgets#9 - Ready",
	})
	tw.waitRow("a1", labeled("Review acme/widgets#9 - Ready"))
	require.Equal(t, "Review acme/widgets#9 - Ready", tw.state().Records["a1"].Title)

	// An OSC 7501 update with no title keeps the persisted title.
	tw.status(work, block, rex.StatusRecord{State: "idle", App: "prguide"})
	tw.waitRow("a1", hasStatus(triage.StatusIdle))
	row, _ := tw.waitRow("a1", labeled("Review acme/widgets#9 - Ready"))
	require.Equal(t, "Review acme/widgets#9 - Ready", row.Label)
	require.Equal(t, "Review acme/widgets#9 - Ready", tw.state().Records["a1"].Title)

	// Manual alias wins over the OSC 7501 title, and clearing it restores it.
	tw.entry("a1", func(e *triage.Entry) { e.Alias = "acme-9" })
	tw.waitRow("a1", labeled("acme-9"))
	tw.entry("a1", func(e *triage.Entry) { e.Alias = "" })
	tw.waitRow("a1", labeled("Review acme/widgets#9 - Ready"))

	// Closing the pane keeps the persisted OSC title instead of reverting to the launch URL.
	require.NoError(t, tw.rex.ExitBlock(work, block))
	row, _ = tw.waitRow("a1", func(r snapshot.Row) bool { return r.Closed })
	require.Empty(t, row.RexBlock)
	require.Equal(t, "Review acme/widgets#9 - Ready", row.Label)
	require.Equal(t, "Review acme/widgets#9 - Ready", tw.state().Records["a1"].Title)

	// Settling the agent also keeps the persisted OSC title.
	tw.entry("a1", func(e *triage.Entry) { e.Settle(t0) })
	row = tw.waitSection("a1", settled)
	require.Equal(t, "Review acme/widgets#9 - Ready", row.Label)
	require.Equal(t, "Review acme/widgets#9 - Ready", tw.state().Records["a1"].Title)
}

func TestShelvedAgentWithoutTitleFinderKeepsPersistedOSCTitle(t *testing.T) {
	tw := newTestWatcher(t)
	tw.cfg.Harnesses = append(tw.cfg.Harnesses, harness.Harness{
		Name:   "prguide",
		App:    "prguide",
		Start:  []string{"prguide", "{prompt}"},
		Resume: []string{"prguide", "--resume"},
	})
	work := tw.rex.AddSession("work")
	app := tw.rex.AddApp("Rex", work)
	editor, _ := tw.tab(work, "editor")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) {
		rec := launched(work, t.TempDir())
		rec.Harness = "prguide"
		rec.Name = "https-github-com-acme-widgets-pull-9"
		st.Records["a1"] = rec
	})
	tw.start()
	require.NoError(t, tw.rex.Display(app, work, editor))

	tw.status(work, block, rex.StatusRecord{
		State: "idle",
		App:   "prguide",
		Title: "Review acme/widgets#9 - Fix it",
	})
	tw.waitRow("a1", labeled("Review acme/widgets#9 - Fix it"))

	tw.entry("a1", func(e *triage.Entry) { e.SetSnooze(triage.SnoozeFor(t0.Add(time.Hour))) })
	require.Eventually(t, func() bool { return tw.state().Entries["a1"].Shelved() }, waitFor, time.Millisecond)
	row := tw.waitSection("a1", snoozed)
	require.Empty(t, row.RexWindow)
	require.Equal(t, "Review acme/widgets#9 - Fix it", row.Label)

	require.NoError(t, tw.rex.ExitBlock(work, block))
	row, _ = tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == "" })
	require.Equal(t, "Review acme/widgets#9 - Fix it", row.Label)
}

func TestLaunchedAgentWithTitleFinderPrefersHarnessTitleOverOSCTitle(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, err := tw.rex.AddWindow(work, "fix-login")
	require.NoError(t, err)
	block, err := tw.rex.AddBlock(work, tab, "agent-inbox:a1")
	require.NoError(t, err)
	tw.edit(func(st *state.State) {
		rec := launched(work, t.TempDir())
		rec.SessionID = claudeSession
		st.Records["a1"] = rec
	})
	tw.start()
	tw.waitRow("a1", labeled("fix-login"))

	// Before TitleFinder finds a title, OSC 7501 title beats the launch name
	// without being persisted into the TitleFinder-managed record.Title.
	tw.status(work, block, rex.StatusRecord{
		State: "working",
		App:   "claude-code",
		Title: "OSC working title",
	})
	tw.waitRow("a1", labeled("OSC working title"))
	require.Empty(t, tw.state().Records["a1"].Title)

	// Once TitleFinder finds a title, it beats the OSC 7501 title.
	tw.claudeTitles("Fix the login redirect loop")
	tw.clock.Advance(30 * time.Second)
	tw.waitRow("a1", labeled("Fix the login redirect loop"))
	require.Equal(t, "Fix the login redirect loop", tw.state().Records["a1"].Title)

	// Subsequent OSC 7501 titles do not override the harness TitleFinder title.
	tw.status(work, block, rex.StatusRecord{
		State: "idle",
		App:   "claude-code",
		Title: "Later OSC title",
	})
	tw.waitRow("a1", hasStatus(triage.StatusIdle))
	row, _ := tw.waitRow("a1", labeled("Fix the login redirect loop"))
	require.Equal(t, "Fix the login redirect loop", row.Label)
	require.Equal(t, "Fix the login redirect loop", tw.state().Records["a1"].Title)

	// Manual alias still wins over both harness title and OSC 7501 title.
	tw.entry("a1", func(e *triage.Entry) { e.Alias = "login" })
	tw.waitRow("a1", labeled("login"))
}
