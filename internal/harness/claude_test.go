package harness_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestClaudeSessions(t *testing.T) {
	began := time.Date(2026, 11, 23, 10, 0, 0, 0, time.Local)
	dir := t.TempDir()
	other := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(dir, link))

	t.Run("exact pid match wins over newer session in the same directory", func(t *testing.T) {
		home := t.TempDir()
		writeClaudeSession(t, home, 1001, "mine", dir, began)
		writeClaudeSession(t, home, 1002, "newer", dir, began.Add(time.Minute))

		id, ok, err := harness.ClaudeSessions{}.FindSessionID(t.Context(), harness.SessionQuery{Home: home, Dir: dir, PID: 1001})
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "mine", id)
	})

	t.Run("falls back to newest active session in dir when pid has no file", func(t *testing.T) {
		home := t.TempDir()
		writeClaudeSession(t, home, 1001, "old", dir, began)
		writeClaudeSession(t, home, 1002, "newest", dir, began.Add(time.Minute))
		writeClaudeSession(t, home, 1003, "elsewhere", other, began.Add(2*time.Minute))

		id, ok, err := harness.ClaudeSessions{}.FindSessionID(t.Context(), harness.SessionQuery{Home: home, Dir: link, PID: 9999})
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "newest", id)
	})

	t.Run("respects began for active sessions", func(t *testing.T) {
		home := t.TempDir()
		writeClaudeSession(t, home, 1001, "earlier", dir, began.Add(-time.Second))

		_, ok, err := harness.ClaudeSessions{}.FindSessionID(t.Context(), harness.SessionQuery{Home: home, Dir: dir, Began: began})
		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("falls back to newest transcript for an exited session", func(t *testing.T) {
		home := t.TempDir()
		realDir, err := filepath.EvalSymlinks(dir)
		require.NoError(t, err)
		project := filepath.Join(home, ".claude", "projects", encodeForTest(realDir))
		require.NoError(t, os.MkdirAll(project, 0o755))
		oldFile := filepath.Join(project, "sess-old.jsonl")
		newFile := filepath.Join(project, "sess-new.jsonl")
		require.NoError(t, os.WriteFile(oldFile, []byte("{}\n"), 0o600))
		require.NoError(t, os.WriteFile(newFile, []byte("{}\n"), 0o600))
		require.NoError(t, os.Chtimes(oldFile, began, began))
		require.NoError(t, os.Chtimes(newFile, began.Add(time.Minute), began.Add(time.Minute)))

		id, ok, err := harness.ClaudeSessions{}.FindSessionID(t.Context(), harness.SessionQuery{Home: home, Dir: link})
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "sess-new", id)
	})

	t.Run("returns false when no sessions exist", func(t *testing.T) {
		_, ok, err := harness.ClaudeSessions{}.FindSessionID(t.Context(), harness.SessionQuery{Home: t.TempDir(), Dir: dir})
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func writeClaudeSession(t *testing.T, home string, pid int, sessionID, cwd string, started time.Time) {
	t.Helper()
	dir := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"cwd":%q,"startedAt":%d}`, pid, sessionID, cwd, started.UnixMilli())
	require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600))
}

func encodeForTest(dir string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return '-'
	}, filepath.Clean(dir))
}
