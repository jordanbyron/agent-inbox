package watcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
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
