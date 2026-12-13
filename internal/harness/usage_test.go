package harness_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

// fakeAsker answers each program with the lines in its reply, giving the
// first one the caller takes, and remembers what it was asked.
type fakeAsker struct {
	replies map[string]string
	// stalls are programs that never answer, until ctx ends.
	stalls   map[string]bool
	mu       sync.Mutex
	argv     [][]string
	requests [][]string
}

func (f *fakeAsker) Ask(ctx context.Context, argv, requests []string, answers func([]byte) bool) ([]byte, error) {
	f.mu.Lock()
	f.argv, f.requests = append(f.argv, argv), append(f.requests, requests)
	f.mu.Unlock()
	if f.stalls[argv[0]] {
		<-ctx.Done()
		return nil, ctx.Err()
	}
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
		{Span: week, UsedPercent: 24, Resets: at(t, "2026-12-20T02:11:27Z"), Scope: "Gemini", Models: gemini},
		{Span: 5 * time.Hour, UsedPercent: 7, Resets: at(t, "2026-12-13T22:49:41Z"), Scope: "Gemini", Models: gemini},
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

func TestAskUsageDoesNotWaitOnAStalledHarness(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	ask := &fakeAsker{
		replies: map[string]string{"codex": fixture(t, "codex.json")},
		stalls:  map[string]bool{"claude": true},
	}

	usage, err := harness.Builtins().AskUsage(ctx, ask)

	require.Len(t, usage["codex"], 1, "codex answers while claude stalls")
	require.ErrorContains(t, err, "asking claude for its usage: context deadline exceeded")
}

func TestUsageReplies(t *testing.T) {
	cases := []struct {
		name    string
		harness string
		reply   string
		want    []harness.Window
		err     string
	}{
		{
			"a Claude limit scoped to something other than a model is left out",
			"claude",
			`{"type":"control_response","response":{"subtype":"success","request_id":"usage","response":{"rate_limits":{"limits":[` +
				`{"group":"weekly","percent_precise":7},{"group":"weekly","percent_precise":40,"scope":{"model":null,"surface":{"name":"Chats"}}}]}}}}`,
			[]harness.Window{{Span: week, UsedPercent: 7}},
			"",
		},
		{
			"Codex's answer is the reply to the ask, not one whose id only starts the same",
			"codex",
			`{"id":20,"result":{"rateLimits":{"primary":{"usedPercent":99,"windowDurationMins":300}}}}` + "\n" +
				`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":5,"windowDurationMins":300}}}}`,
			[]harness.Window{{Span: 5 * time.Hour, UsedPercent: 5}},
			"",
		},
		{
			"an agy bucket used up leaves out its remaining fraction",
			"agy",
			`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","description":"Models within this group: Gemini 4 Neon",` +
				`"buckets":[{"id":"gemini-5h","window":"5h","reset_time":"2026-12-13T22:49:41Z"}]}]}}}`,
			[]harness.Window{{Span: 5 * time.Hour, UsedPercent: 100, Resets: at(t, "2026-12-13T22:49:41Z"), Scope: "Gemini", Models: []string{"Gemini 4 Neon"}}},
			"",
		},
		{
			"an agy that sent /usage to a model as a prompt is an error",
			"agy",
			`{"conversation_id":"c1","status":"SUCCESS","response":"I can't check usage."}`,
			nil,
			"agy: /usage didn't run as a command",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ask := &fakeAsker{replies: map[string]string{c.harness: c.reply}}
			windows, err := builtin(t, c.harness).Usage.Usage(t.Context(), c.harness, ask)
			if c.err != "" {
				require.EqualError(t, err, c.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.want, windows)
		})
	}
}

func TestUsageFor(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	session := harness.Window{Span: 5 * time.Hour, UsedPercent: 2}
	weekly := harness.Window{Span: week, UsedPercent: 7, Resets: now.Add(time.Hour)}
	fable := harness.Window{Span: week, UsedPercent: 6, Scope: "Fable", Models: []string{"Fable"}}
	gemini := harness.Window{Span: week, UsedPercent: 22, Scope: "Gemini Models", Models: []string{"Gemini 4 Neon"}}
	reset := harness.Window{Span: 5 * time.Hour, UsedPercent: 90, Resets: now.Add(-time.Second)}
	thirdParty := harness.Window{Span: week, UsedPercent: 60, Scope: "Claude and GPT", Models: []string{"Claude Opus 5.5"}}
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
		{"the family nearest its limit comes first", []harness.Window{gemini, thirdParty}, "", []harness.Window{thirdParty, gemini}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, harness.UsageFor(c.windows, c.model, now))
		})
	}
}

func TestProgramsAsk(t *testing.T) {
	answer := func(l []byte) bool { return bytes.HasPrefix(l, []byte("got")) }
	cases := []struct {
		name   string
		script string
		want   string
		err    string
	}{
		{"it answers without waiting for the program to end", `read line; echo noise; echo "got $line"; sleep 30`, "got hello", ""},
		{"it runs in a new empty directory", `read line; echo "got $(pwd) $(ls -A | wc -l)"`, "", ""},
		{"a program that ends unanswered says why", `read line; echo "not logged in" >&2; exit 1`, "", "sh ended without answering: not logged in"},
		{"a program that quits before reading says why too", `echo "no such flag" >&2; exit 2`, "", "sh ended without answering: no such flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			line, err := harness.Programs{}.Ask(t.Context(), []string{"sh", "-c", c.script}, []string{"hello"}, answer)
			switch {
			case c.err != "":
				require.EqualError(t, err, c.err)
			case c.want != "":
				require.NoError(t, err)
				require.Equal(t, c.want, string(line))
			default:
				require.NoError(t, err)
				fields := strings.Fields(string(line))
				require.Equal(t, "0", fields[2], "nothing in the directory")
				require.NotEqual(t, os.TempDir(), fields[1])
				require.NoDirExists(t, fields[1], "removed once asked")
			}
		})
	}
}

func TestProgramsAskStopsWhatTheProgramStarted(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	script := `sleep 60 & echo $! > ` + pidFile + `; echo "got it"; wait`

	_, err := harness.Programs{}.Ask(t.Context(), []string{"sh", "-c", script}, nil, func(l []byte) bool {
		return bytes.HasPrefix(l, []byte("got"))
	})

	require.NoError(t, err)
	pid, err := os.ReadFile(pidFile)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run() != nil
	}, 2*time.Second, 20*time.Millisecond, "the helper it started is gone")
}

func TestProgramsAskKeepsToItsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()

	_, err := harness.Programs{}.Ask(ctx, []string{"sh", "-c", "sleep 30 & echo noise; wait"}, nil, func([]byte) bool { return false })

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 5*time.Second, "a helper holding stdout doesn't hold it up")
}
