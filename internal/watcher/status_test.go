package watcher_test

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

const cursorSession = "48624c88-07a2-472f-ace5-42dcee444019"

func (tw *testWatcher) writeCursorMeta(cwd, title string, created time.Time) {
	tw.t.Helper()
	sum := md5.Sum([]byte(cwd))
	dir := filepath.Join(tw.home, ".cursor", "chats", hex.EncodeToString(sum[:]), cursorSession)
	require.NoError(tw.t, os.MkdirAll(dir, 0o700))
	payload := map[string]any{
		"schemaVersion":   1,
		"createdAtMs":     created.UnixMilli(),
		"hasConversation": true,
		"cwd":             cwd,
	}
	if title != "" {
		payload["title"] = title
	}
	data, err := json.Marshal(payload)
	require.NoError(tw.t, err)
	require.NoError(tw.t, os.WriteFile(filepath.Join(dir, "meta.json"), data, 0o600))
}

func (tw *testWatcher) writeCursorTranscript(lines ...string) {
	tw.t.Helper()
	dir := filepath.Join(tw.home, ".cursor", "projects", "Users-test-work", "agent-transcripts", cursorSession)
	require.NoError(tw.t, os.MkdirAll(dir, 0o700))
	body := strings.Join(lines, "\n") + "\n"
	require.NoError(tw.t, os.WriteFile(filepath.Join(dir, cursorSession+".jsonl"), []byte(body), 0o600))
}

func (tw *testWatcher) writeCursorSubagent(subID string, lines ...string) {
	tw.t.Helper()
	dir := filepath.Join(tw.home, ".cursor", "projects", "Users-test-work", "agent-transcripts", cursorSession, "subagents")
	require.NoError(tw.t, os.MkdirAll(dir, 0o700))
	body := strings.Join(lines, "\n") + "\n"
	require.NoError(tw.t, os.WriteFile(filepath.Join(dir, subID+".jsonl"), []byte(body), 0o600))
}

func TestCursorStatusInferredAndAutoSettled(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	editor, _ := tw.tab(work, "editor")
	tab, err := tw.rex.AddWindow(work, "Add a note to the e2e")
	require.NoError(t, err)
	_, err = tw.rex.AddBlock(work, tab, "agent-inbox:a1")
	require.NoError(t, err)
	app := tw.rex.AddApp("Rex", work)
	repo := newRepo(t, "add-note-e2e")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = state.Record{
			Harness:    "cursor",
			Name:       "Add a note to the e2e",
			Dir:        repo,
			Worktree:   repo,
			Branch:     "add-note-e2e",
			RexSession: work,
			Began:      unixtime.At(t0),
		}
		st.PullRequests["a1"] = []state.PullRequest{{
			URL:        prURL(438),
			Number:     438,
			State:      state.PRStateMerged,
			ResolvedAt: unixtime.At(t0.Add(time.Minute)),
			Source:     state.SourceBranch,
		}}
	})
	tw.start()

	// App is looking elsewhere, so auto-settle is free to run once done.
	require.NoError(t, tw.rex.Display(app, work, editor))
	tw.waitLog(heardApp)

	// No transcript yet: stays starting and does not settle.
	tw.waitRow("a1", hasStatus(triage.StatusStarting))
	tw.clock.Advance(2 * time.Second)
	tw.heartbeat()
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())

	// Cursor starts working and writes meta.json + transcript: watcher learns
	// SessionID and reports working without settling.
	tw.writeCursorMeta(repo, "E2E Test Note", t0.Add(time.Second))
	tw.writeCursorTranscript(`{"role":"user","message":{"content":[{"type":"text","text":"add a note"}]}}`)
	tw.clock.Advance(2 * time.Second)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))
	require.Equal(t, cursorSession, tw.state().Records["a1"].SessionID)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero())

	// AskQuestion puts it into Needs You (and holds while a subagent works).
	tw.writeCursorSubagent("sub-1", `{"role":"user","message":{"content":[{"type":"text","text":"explore"}]}}`)
	tw.writeCursorTranscript(
		`{"role":"assistant","message":{"content":[{"type":"tool_use","name":"AskQuestion","input":{"questions":[{"id":"q1","prompt":"Include CI too?"}]}}]}}`,
	)
	tw.clock.Advance(2 * time.Second)
	row, sec := tw.waitRow("a1", hasStatus(triage.StatusBlocked))
	require.Equal(t, needsYou, sec)
	require.Equal(t, snapshot.KindQuestion, row.Kind)
	require.Equal(t, "Include CI too?", row.Detail)
	require.True(t, tw.state().Entries["a1"].SettledAt.IsZero(), "active subagent holds auto-settle")

	// Title scan retitles the row and tab once SessionID is known.
	tw.clock.Advance(30 * time.Second)
	tw.waitRow("a1", labeled("E2E Test Note"))
	require.Eventually(t, func() bool { return tw.windowLabel(work, tab) == "E2E Test Note" }, waitFor, time.Millisecond)

	// Once both the subagent and root finish, the merged PR auto-settles it.
	tw.writeCursorSubagent("sub-1", `{"type":"turn_ended","status":"success"}`)
	tw.writeCursorTranscript(`{"type":"turn_ended","status":"success"}`)
	tw.clock.Advance(2 * time.Second)
	tw.waitSection("a1", settled)
	require.False(t, tw.state().Entries["a1"].SettledAt.IsZero())
	require.Contains(t, tw.rex.ClosedWindows(), tab)
}

func TestNativeOSC7501BeatsInferredCursorStatus(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	dir := t.TempDir()
	tw.edit(func(st *state.State) {
		st.Records["a1"] = state.Record{
			Harness:    "cursor",
			SessionID:  cursorSession,
			Name:       "Cursor test",
			Dir:        dir,
			RexSession: work,
			Began:      unixtime.At(t0),
		}
	})
	tw.writeCursorTranscript(`{"type":"turn_ended","status":"success"}`)
	tw.start()

	tw.clock.Advance(2 * time.Second)
	tw.waitRow("a1", hasStatus(triage.StatusDone))

	// If Cursor ever emits native OSC 7501, Rex's record wins immediately
	// and subsequent polls do not overwrite it.
	tw.status(work, block, rex.StatusRecord{App: "cursor", State: "working"})
	tw.waitRow("a1", hasStatus(triage.StatusWorking))

	tw.clock.Advance(2 * time.Second)
	tw.heartbeat()
	row, _ := tw.waitRow("a1", hasStatus(triage.StatusWorking))
	require.Equal(t, triage.StatusWorking, row.Status)
}
