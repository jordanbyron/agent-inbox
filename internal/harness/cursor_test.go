package harness_test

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

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestCursorSessions(t *testing.T) {
	began := time.Date(2026, 12, 10, 13, 22, 24, 500_000_000, time.UTC)
	dir := t.TempDir()
	other := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(dir, link))

	cases := []struct {
		name  string
		chats []cursorChat
		dir   string
		want  string
	}{
		{name: "no chats at all"},
		{
			name: "the one in the agent's directory",
			chats: []cursorChat{
				{id: "mine", cwd: dir, created: began.Add(2 * time.Second)},
				{id: "elsewhere", cwd: other, created: began.Add(3 * time.Second)},
			},
			want: "mine",
		},
		{
			name: "the newest of several",
			chats: []cursorChat{
				{id: "first", cwd: dir, created: began.Add(time.Second)},
				{id: "second", cwd: dir, created: began.Add(time.Minute)},
			},
			want: "second",
		},
		{
			name:  "not one from before the agent began",
			chats: []cursorChat{{id: "old", cwd: dir, created: began.Add(-2 * time.Second)}},
		},
		{
			name:  "one created in the same second as began",
			chats: []cursorChat{{id: "same-sec", cwd: dir, created: began.Truncate(time.Second).Add(100 * time.Millisecond)}},
			want:  "same-sec",
		},
		{
			name:  "through a symlinked query directory",
			chats: []cursorChat{{id: "linked", cwd: dir, created: began.Add(time.Second)}},
			dir:   link,
			want:  "linked",
		},
		{
			name:  "when meta recorded a symlinked directory",
			chats: []cursorChat{{id: "meta-link", cwd: link, created: began.Add(time.Second)}},
			dir:   dir,
			want:  "meta-link",
		},
		{
			name: "ignoring subagent chats",
			chats: []cursorChat{
				{id: "root", cwd: dir, created: began.Add(time.Second)},
				{id: "sub", cwd: dir, created: began.Add(time.Minute), subagent: true},
			},
			want: "root",
		},
		{
			name: "skipping a meta file still being written",
			chats: []cursorChat{
				{id: "good", cwd: dir, created: began.Add(time.Second)},
				{id: "partial", cwd: dir, created: began.Add(time.Minute), partial: true},
			},
			want: "good",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			for _, ch := range c.chats {
				ch.write(t, home)
			}
			agentDir := dir
			if c.dir != "" {
				agentDir = c.dir
			}

			id, ok, err := harness.CursorSessions{}.FindSessionID(t.Context(), harness.SessionQuery{
				Home:  home,
				Dir:   agentDir,
				Began: began,
			})

			require.NoError(t, err)
			require.Equal(t, c.want != "", ok)
			require.Equal(t, c.want, id)
		})
	}
}

func TestCursorTitles(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 13, 22, 24, 0, time.UTC)

	cases := []struct {
		name      string
		chats     []cursorChat
		sessionID string
		want      string
	}{
		{name: "empty session id"},
		{name: "unsafe session id", sessionID: "../evil"},
		{name: "missing chat", sessionID: "missing"},
		{
			name:      "untitled chat",
			chats:     []cursorChat{{id: "c1", cwd: dir, created: now}},
			sessionID: "c1",
		},
		{
			name:      "titled chat",
			chats:     []cursorChat{{id: "c1", cwd: dir, created: now, title: "E2E Test Note"}},
			sessionID: "c1",
			want:      "E2E Test Note",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			for _, ch := range c.chats {
				ch.write(t, home)
			}
			title, ok, err := harness.CursorTitles{}.FindTitle(t.Context(), harness.TitleQuery{
				Home:      home,
				SessionID: c.sessionID,
			})
			require.NoError(t, err)
			require.Equal(t, c.want != "", ok)
			require.Equal(t, c.want, title)
		})
	}
}

func TestCursorStatus(t *testing.T) {
	began := time.Date(2026, 12, 10, 13, 22, 24, 0, time.UTC)
	dir := t.TempDir()
	const sid = "48624c88-07a2-472f-ace5-42dcee444019"

	cases := []struct {
		name       string
		lines      []string
		subagents  map[string][]string
		sessionID  string
		writeMeta  bool
		want       []harness.StatusRecord
		wantErr    bool
		skipCreate bool
	}{
		{
			name:       "no transcript yet",
			sessionID:  sid,
			skipCreate: true,
		},
		{
			name:      "empty transcript",
			sessionID: sid,
		},
		{
			name:      "working after user prompt",
			sessionID: sid,
			lines:     []string{`{"role":"user","message":{"content":[{"type":"text","text":"hi"}]}}`},
			want:      []harness.StatusRecord{{State: "working"}},
		},
		{
			name:      "working during tool use",
			sessionID: sid,
			lines: []string{
				`{"role":"user","message":{"content":[{"type":"text","text":"run tests"}]}}`,
				`{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Shell","input":{"command":"go test"}}]}}`,
			},
			want: []harness.StatusRecord{{State: "working"}},
		},
		{
			name:      "done on turn_ended success",
			sessionID: sid,
			lines: []string{
				`{"role":"assistant","message":{"content":[{"type":"text","text":"all done"}]}}`,
				`{"type":"turn_ended","status":"success"}`,
				"",
			},
			want: []harness.StatusRecord{{State: "done"}},
		},
		{
			name:      "idle on turn_ended aborted",
			sessionID: sid,
			lines: []string{
				`{"type":"turn_ended","status":"aborted","error":"User aborted/interrupted manually."}`,
			},
			want: []harness.StatusRecord{{State: "idle"}},
		},
		{
			name:      "error on turn_ended error",
			sessionID: sid,
			lines: []string{
				`{"type":"turn_ended","status":"error","error":"Connection failed repeatedly"}`,
			},
			want: []harness.StatusRecord{{State: "error", Msg: "Connection failed repeatedly"}},
		},
		{
			name:      "blocked on AskQuestion uses first question prompt",
			sessionID: sid,
			lines: []string{
				`{"role":"assistant","message":{"content":[{"type":"text","text":"Pick one"},{"type":"tool_use","name":"AskQuestion","input":{"questions":[{"id":"q1","prompt":"Which option?"}]}}]}}`,
			},
			want: []harness.StatusRecord{{State: "blocked", Kind: "question", Msg: "Which option?"}},
		},
		{
			name:      "blocked on AskQuestion prefers title",
			sessionID: sid,
			lines: []string{
				`{"role":"assistant","message":{"content":[{"type":"tool_use","name":"AskQuestion","input":{"title":"Confirm deploy","questions":[{"id":"q1","prompt":"Proceed?"}]}}]}}`,
			},
			want: []harness.StatusRecord{{State: "blocked", Kind: "question", Msg: "Confirm deploy"}},
		},
		{
			name:      "working again after AskQuestion answered",
			sessionID: sid,
			lines: []string{
				`{"role":"assistant","message":{"content":[{"type":"tool_use","name":"AskQuestion","input":{"questions":[{"id":"q1","prompt":"Which?"}]}}]}}`,
				`{"role":"assistant","message":{"content":[{"type":"text","text":"Continuing"}]}}`,
			},
			want: []harness.StatusRecord{{State: "working"}},
		},
		{
			name:      "long transcript line exceeding initial read chunk",
			sessionID: sid,
			lines: []string{
				`{"role":"user","message":{"content":[{"type":"text","text":"` + strings.Repeat("x", 20000) + `"}]}}`,
				`{"role":"assistant","message":{"content":[{"type":"text","text":"` + strings.Repeat("y", 20000) + `"}]}}`,
			},
			want: []harness.StatusRecord{{State: "working"}},
		},
		{
			name:      "active subagents reported as working children, finished ones omitted",
			sessionID: sid,
			lines:     []string{`{"role":"assistant","message":{"content":[{"type":"text","text":"waiting"}]}}`},
			subagents: map[string][]string{
				"sub-active": {`{"role":"user","message":{"content":[{"type":"text","text":"check"}]}}`},
				"sub-done":   {`{"role":"assistant","message":{"content":[]}}`, `{"type":"turn_ended","status":"success"}`},
			},
			want: []harness.StatusRecord{
				{State: "working"},
				{ID: "sub-active", State: "working"},
			},
		},
		{
			name:      "discovers session id from meta.json when query omits it",
			writeMeta: true,
			lines:     []string{`{"type":"turn_ended","status":"success"}`},
			want:      []harness.StatusRecord{{State: "done"}},
		},
		{
			name:      "malformed last line returns an error",
			sessionID: sid,
			lines:     []string{`{"type":"turn_ended"`},
			wantErr:   true,
		},
		{
			name:       "unsafe session id is ignored",
			sessionID:  "*",
			skipCreate: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			if c.writeMeta {
				cursorChat{id: sid, cwd: dir, created: began.Add(time.Second)}.write(t, home)
			}
			if !c.skipCreate {
				writeCursorTranscript(t, home, "Users-test-project", sid, c.lines)
				for subID, subLines := range c.subagents {
					writeCursorSubagentTranscript(t, home, "Users-test-project", sid, subID, subLines)
				}
			}

			got, err := harness.CursorStatus{}.FindStatus(t.Context(), harness.StatusQuery{
				Home:      home,
				Dir:       dir,
				SessionID: c.sessionID,
				Began:     began,
			})
			if c.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.want, got)
		})
	}
}

type cursorChat struct {
	id       string
	cwd      string
	title    string
	created  time.Time
	subagent bool
	partial  bool
}

func (c cursorChat) write(t *testing.T, home string) {
	t.Helper()
	sum := md5.Sum([]byte(c.cwd))
	dir := filepath.Join(home, ".cursor", "chats", hex.EncodeToString(sum[:]), c.id)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	payload := map[string]any{
		"schemaVersion":   1,
		"createdAtMs":     c.created.UnixMilli(),
		"hasConversation": true,
		"cwd":             c.cwd,
	}
	if c.title != "" {
		payload["title"] = c.title
	}
	if c.subagent {
		payload["isSubagent"] = true
	}
	data, err := json.Marshal(payload)
	require.NoError(t, err)
	if c.partial {
		data = data[:len(data)/2]
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meta.json"), data, 0o600))
}

func writeCursorTranscript(t *testing.T, home, project, sessionID string, lines []string) {
	t.Helper()
	dir := filepath.Join(home, ".cursor", "projects", project, "agent-transcripts", sessionID)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	body := ""
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n"
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, sessionID+".jsonl"), []byte(body), 0o600))
}

func writeCursorSubagentTranscript(t *testing.T, home, project, sessionID, subID string, lines []string) {
	t.Helper()
	dir := filepath.Join(home, ".cursor", "projects", project, "agent-transcripts", sessionID, "subagents")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	body := strings.Join(lines, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, subID+".jsonl"), []byte(body), 0o600))
}
