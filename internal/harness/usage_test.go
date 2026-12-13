package harness_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

// fakeAsker answers each program with the lines in its reply, giving the
// first one the caller takes, and remembers what it was asked.
type fakeAsker struct {
	replies  map[string]string
	argv     [][]string
	requests [][]string
}

func (f *fakeAsker) Ask(_ context.Context, argv, requests []string, answers func([]byte) bool) ([]byte, error) {
	f.argv, f.requests = append(f.argv, argv), append(f.requests, requests)
	reply, ok := f.replies[argv[0]]
	if !ok {
		return nil, errors.New("exec: " + argv[0] + ": not found")
	}
	for line := range bytes.Lines([]byte(reply)) {
		if line = bytes.TrimSuffix(line, []byte("\n")); answers(line) {
			return line, nil
		}
	}
	return nil, errors.New(argv[0] + " ended without answering")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "usage", name))
	require.NoError(t, err)
	return string(body)
}

func builtin(t *testing.T, name string) harness.Harness {
	t.Helper()
	r, ok := harness.Builtins().Named(name)
	require.True(t, ok)
	return r
}

func at(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	require.NoError(t, err)
	return parsed
}

const week = 7 * 24 * time.Hour

func TestClaudeUsage(t *testing.T) {
	ask := &fakeAsker{replies: map[string]string{
		"claude": `{"type":"system","subtype":"init"}` + "\n" + fixture(t, "claude.json"),
	}}

	windows, err := builtin(t, "claude").Usage.Usage(t.Context(), "claude", ask)

	require.NoError(t, err)
	require.Equal(t, []harness.Window{
		{Span: 5 * time.Hour, UsedPercent: 2, Resets: at(t, "2026-12-13T23:10:00.016637+00:00")},
		{Span: week, UsedPercent: 7, Resets: at(t, "2026-12-18T04:00:00.016657+00:00")},
		{Span: week, UsedPercent: 6, Resets: at(t, "2026-12-18T04:00:00.016819+00:00"), Scope: "Fable", Models: []string{"Fable"}},
	}, windows)
	require.Contains(t, ask.argv[0], "--no-session-persistence", "it leaves no session behind")
	require.Equal(t, []string{"--setting-sources", "project"}, ask.argv[0][2:4], "it runs none of the user's hooks")
}

func TestClaudeUsageRefused(t *testing.T) {
	ask := &fakeAsker{replies: map[string]string{
		"claude": `{"type":"control_response","response":{"subtype":"error","request_id":"usage","error":"not logged in"}}`,
	}}

	_, err := builtin(t, "claude").Usage.Usage(t.Context(), "claude", ask)

	require.EqualError(t, err, "claude: not logged in")
}

func TestCodexUsage(t *testing.T) {
	ask := &fakeAsker{replies: map[string]string{
		"codex": `{"id":1,"result":{"userAgent":"codex"}}` + "\n" + fixture(t, "codex.json"),
	}}

	windows, err := builtin(t, "codex").Usage.Usage(t.Context(), "codex", ask)

	require.NoError(t, err)
	require.Equal(t, []harness.Window{{Span: 30 * 24 * time.Hour, UsedPercent: 6, Resets: time.Unix(1797954255, 0)}}, windows)
	require.Equal(t, []string{"codex", "app-server"}, ask.argv[0])
	require.Len(t, ask.requests[0], 3, "it says hello before it asks")
}

func TestCodexUsageOnAPaidPlan(t *testing.T) {
	reply := `{"id":2,"result":{"rateLimitsByLimitId":{"codex":{"limitId":"codex","planType":"plus",` +
		`"primary":{"usedPercent":41.6,"resetsAt":1797954255},"secondary":{"usedPercent":12,"windowDurationMins":10080}},` +
		`"codex_other":{"limitId":"codex_other","primary":{"usedPercent":99}}}}}`
	ask := &fakeAsker{replies: map[string]string{"codex": reply}}

	windows, err := builtin(t, "codex").Usage.Usage(t.Context(), "codex", ask)

	require.NoError(t, err)
	require.Equal(t, []harness.Window{
		{Span: 5 * time.Hour, UsedPercent: 42, Resets: time.Unix(1797954255, 0)},
		{Span: week, UsedPercent: 12},
	}, windows, "the primary window is five hours when unsaid, and a single model's limit is left out")
}

func TestAgyUsage(t *testing.T) {
	ask := &fakeAsker{replies: map[string]string{"agy": fixture(t, "agy.json")}}

	windows, err := builtin(t, "agy").Usage.Usage(t.Context(), "agy", ask)

	require.NoError(t, err)
	gemini := []string{
		"Gemini 4 Neon", "Gemini 4 Carbon", "Gemini 4 Hydrogen",
		"Orchestrator (Neon)", "Orchestrator (Carbon)", "Orchestrator (Argon)",
	}
	require.Equal(t, []harness.Window{
		{Span: week, UsedPercent: 24, Resets: at(t, "2026-12-20T02:11:27Z"), Scope: "Gemini Models", Models: gemini},
		{Span: 5 * time.Hour, UsedPercent: 7, Resets: at(t, "2026-12-13T22:49:41Z"), Scope: "Gemini Models", Models: gemini},
	}, windows, "the Claude and GPT group, untouched, has no window started")
	require.Contains(t, ask.argv[0], "/dev/null", "it leaves no log behind")
	require.Nil(t, ask.requests[0], "it writes nothing to agy")
}

func TestAskUsage(t *testing.T) {
	ask := &fakeAsker{replies: map[string]string{"claude": fixture(t, "claude.json")}}

	usage, err := harness.Builtins().AskUsage(t.Context(), ask)

	require.Len(t, usage["claude"], 3)
	require.NotContains(t, usage, "codex")
	require.ErrorContains(t, err, "asking codex for its usage: exec: codex: not found")
	require.ErrorContains(t, err, "asking agy for its usage")
	require.NotContains(t, err.Error(), "cursor", "cursor can't be asked")
}

func TestUsageFor(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	session := harness.Window{Span: 5 * time.Hour, UsedPercent: 2}
	weekly := harness.Window{Span: week, UsedPercent: 7, Resets: now.Add(time.Hour)}
	fable := harness.Window{Span: week, UsedPercent: 6, Scope: "Fable", Models: []string{"Fable"}}
	gemini := harness.Window{Span: week, UsedPercent: 22, Scope: "Gemini Models", Models: []string{"Gemini 4 Neon"}}
	reset := harness.Window{Span: 5 * time.Hour, UsedPercent: 90, Resets: now.Add(-time.Second)}
	cases := []struct {
		name    string
		windows []harness.Window
		model   string
		want    []harness.Window
	}{
		{"none", nil, "opus", nil},
		{"a model with no limit of its own sees the shared ones, shortest first", []harness.Window{weekly, fable, session}, "claude-opus-5-5", []harness.Window{session, weekly}},
		{"a model with its own limit sees it after them", []harness.Window{fable, weekly, session}, "claude-fable-5-2", []harness.Window{session, weekly, fable}},
		{"by alias too", []harness.Window{fable}, "fable", []harness.Window{fable}},
		{"a model not known may be limited by any", []harness.Window{fable, session}, "", []harness.Window{session, fable}},
		{"a group's member is found in a longer id", []harness.Window{gemini}, "gemini-4-neon-high", []harness.Window{gemini}},
		{"a window that has reset is left out", []harness.Window{reset, weekly}, "", []harness.Window{weekly}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, harness.UsageFor(c.windows, c.model, now))
		})
	}
}

func TestProgramsAsk(t *testing.T) {
	programs := harness.Programs{Dir: t.TempDir()}
	script := `read line; echo noise; echo "got $line"; sleep 30`

	line, err := programs.Ask(t.Context(), []string{"sh", "-c", script}, []string{"hello"}, func(l []byte) bool {
		return bytes.HasPrefix(l, []byte("got"))
	})

	require.NoError(t, err)
	require.Equal(t, "got hello", string(line), "it answers without waiting for the program to end")

	_, err = programs.Ask(t.Context(), []string{"sh", "-c", "echo nothing"}, nil, func([]byte) bool { return false })
	require.EqualError(t, err, "sh ended without answering")
}
