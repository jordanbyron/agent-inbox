package harness_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestClaudeReplies(t *testing.T) {
	prompt := `{"type":"user","message":{"content":"Review it. End with PRE-REVIEW: <CLEAN>"}}`
	tool := `{"type":"assistant","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`
	result := `{"type":"user","message":{"content":[{"type":"tool_result","content":"diff"}]}}`
	thinking := `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hm"}]}}`
	cases := []struct {
		name    string
		lines   []string
		want    string
		replied bool
	}{
		{
			name: "the text of the turn's last message",
			lines: []string{
				prompt,
				`{"type":"assistant","message":{"stop_reason":"tool_use","content":[{"type":"text","text":"Let me look."}]}}`,
				tool, result, thinking,
				`{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"1. A bug.\n\nPRE-REVIEW: 1 FINDINGS"}]}}`,
				`{"type":"custom-title","customTitle":"pre-review: fix login"}`,
			},
			want:    "1. A bug.\n\nPRE-REVIEW: 1 FINDINGS",
			replied: true,
		},
		{
			name: "a reply written as several blocks",
			lines: []string{
				prompt,
				`{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"1. A bug."}]}}`,
				`{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"PRE-REVIEW: 1 FINDINGS"}]}}`,
			},
			want:    "1. A bug.\n\nPRE-REVIEW: 1 FINDINGS",
			replied: true,
		},
		{name: "only the prompt so far", lines: []string{prompt}},
		{name: "still using tools", lines: []string{prompt, tool, result, tool}},
		{
			name: "a sub-agent's reply is not the agent's",
			lines: []string{
				prompt, tool,
				`{"type":"assistant","isSidechain":true,"message":{"stop_reason":"end_turn","content":[{"type":"text","text":"sub-agent done"}]}}`,
			},
		},
		{
			name: "a new turn forgets the last reply",
			lines: []string{
				prompt,
				`{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"PRE-REVIEW: CLEAN"}]}}`,
				`{"type":"user","message":{"content":"look again"}}`,
			},
		},
		{name: "a line that is not JSON is skipped", lines: []string{prompt, `{"type":"assistant", oops`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			writeTranscript(t, home, c.lines...)

			reply, replied, err := harness.ClaudeReplies{}.FindReply(t.Context(), harness.ReplyQuery{Home: home, SessionID: titledSession})

			require.NoError(t, err)
			require.Equal(t, c.replied, replied)
			if c.replied {
				require.Equal(t, c.want, reply)
			}
		})
	}
}

func TestClaudeRepliesWithNoTranscript(t *testing.T) {
	for _, session := range []string{"", titledSession} {
		_, replied, err := harness.ClaudeReplies{}.FindReply(t.Context(), harness.ReplyQuery{Home: t.TempDir(), SessionID: session})

		require.NoError(t, err)
		require.False(t, replied)
	}
}

const rolloutSession = "01a23c40-72ac-7b90-a9e7-e0e1af154920"

func writeRollout(t *testing.T, home string, lines ...string) {
	t.Helper()
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "03")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	body := strings.Join(lines, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rollout-2026-12-03T09-13-06-"+rolloutSession+".jsonl"), []byte(body), 0o600))
}

func TestCodexReplies(t *testing.T) {
	meta := `{"type":"session_meta","payload":{"id":"` + rolloutSession + `","cwd":"/src/app"}}`
	cases := []struct {
		name    string
		lines   []string
		want    string
		replied bool
	}{
		{
			name: "the last message of the latest finished task",
			lines: []string{
				meta,
				`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"first"}}`,
				`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"task_complete"}]}}`,
				`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"1. A bug.\n\nPRE-REVIEW: 1 FINDINGS"}}`,
			},
			want:    "1. A bug.\n\nPRE-REVIEW: 1 FINDINGS",
			replied: true,
		},
		{name: "a task still running", lines: []string{meta, `{"type":"event_msg","payload":{"type":"task_started"}}`}},
		{name: "a task that failed says nothing", lines: []string{meta, `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":null,"error":{"message":"no"}}}`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			writeRollout(t, home, c.lines...)

			reply, replied, err := harness.CodexReplies{}.FindReply(t.Context(), harness.ReplyQuery{Home: home, SessionID: rolloutSession})

			require.NoError(t, err)
			require.Equal(t, c.replied, replied)
			require.Equal(t, c.want, reply)
		})
	}
}

func TestCodexRepliesWithNoRollout(t *testing.T) {
	for _, session := range []string{"", rolloutSession} {
		_, replied, err := harness.CodexReplies{}.FindReply(t.Context(), harness.ReplyQuery{Home: t.TempDir(), SessionID: session})

		require.NoError(t, err)
		require.False(t, replied)
	}
}
