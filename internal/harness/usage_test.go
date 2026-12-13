package harness_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func jsonf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

func builtin(t *testing.T, name string) harness.Harness {
	t.Helper()
	r, ok := harness.Builtins().Named(name)
	require.True(t, ok)
	return r
}

func TestClaudeUsage(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	later, earlier := now.Add(time.Hour).Unix(), now.Add(-time.Hour).Unix()
	week := 7 * 24 * time.Hour
	cases := []struct {
		name  string
		files files
		env   map[string]string
		want  []harness.Window
	}{
		{"no file tells nothing", files{}, nil, nil},
		{"a file that isn't JSON tells nothing", files{"/home/.claude/rate_limits.json": "{"}, nil, nil},
		{
			"both windows, shortest first, rounded",
			files{"/home/.claude/rate_limits.json": jsonf(`{"seven_day":{"used_percentage":40.6,"resets_at":%d},"five_hour":{"used_percentage":12,"resets_at":%d}}`, later, later)},
			nil,
			[]harness.Window{
				{Span: 5 * time.Hour, UsedPercent: 12, Resets: time.Unix(later, 0)},
				{Span: week, UsedPercent: 41, Resets: time.Unix(later, 0)},
			},
		},
		{
			"a window that has reset since is left out",
			files{"/home/.claude/rate_limits.json": jsonf(`{"five_hour":{"used_percentage":90,"resets_at":%d},"seven_day":{"used_percentage":7,"resets_at":%d}}`, earlier, later)},
			nil,
			[]harness.Window{{Span: week, UsedPercent: 7, Resets: time.Unix(later, 0)}},
		},
		{
			"a window with no percentage is left out",
			files{"/home/.claude/rate_limits.json": `{"five_hour":{},"seven_day":{"used_percentage":0}}`},
			nil,
			[]harness.Window{{Span: week, UsedPercent: 0}},
		},
		{
			"CLAUDE_CONFIG_DIR moves the file",
			files{"/cfg/rate_limits.json": `{"five_hour":{"used_percentage":3}}`},
			map[string]string{"CLAUDE_CONFIG_DIR": "/cfg"},
			[]harness.Window{{Span: 5 * time.Hour, UsedPercent: 3}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, builtin(t, "claude").UsageIn(where(c.files, c.env), now))
		})
	}
}

func TestCodexUsage(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	later := now.Add(time.Hour).Unix()
	report := func(at string, used float64) string {
		return jsonf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":%v,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":20,"window_minutes":10080,"resets_at":%d}}}}`, at, used, later, later)
	}
	meta := `{"timestamp":"2026-12-01T09:00:00Z","type":"session_meta","payload":{"id":"x"}}`
	cases := []struct {
		name  string
		files files
		env   map[string]string
		want  []harness.Window
	}{
		{"no rollouts tell nothing", files{}, nil, nil},
		{"a rollout with no report tells nothing", files{"/home/.codex/sessions/2026/12/01/rollout-a.jsonl": meta}, nil, nil},
		{
			"the newest report in a rollout",
			files{"/home/.codex/sessions/2026/12/01/rollout-a.jsonl": lines(meta, report("2026-12-01T09:01:00Z", 4), report("2026-12-01T09:02:00Z", 6))},
			nil,
			[]harness.Window{
				{Span: 5 * time.Hour, UsedPercent: 6, Resets: time.Unix(later, 0)},
				{Span: 7 * 24 * time.Hour, UsedPercent: 20, Resets: time.Unix(later, 0)},
			},
		},
		{
			"an older rollout still going can hold the newest report",
			files{
				"/home/.codex/sessions/2026/11/30/rollout-a.jsonl": lines(meta, report("2026-12-01T10:00:00Z", 30)),
				"/home/.codex/sessions/2026/12/01/rollout-b.jsonl": lines(meta, report("2026-12-01T09:00:00Z", 10)),
			},
			nil,
			[]harness.Window{
				{Span: 5 * time.Hour, UsedPercent: 30, Resets: time.Unix(later, 0)},
				{Span: 7 * 24 * time.Hour, UsedPercent: 20, Resets: time.Unix(later, 0)},
			},
		},
		{
			"a plan with one window, as the free plan has",
			files{"/codex/sessions/2026/12/01/rollout-a.jsonl": jsonf(`{"timestamp":"2026-12-01T09:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":6.0,"window_minutes":43200,"resets_at":%d},"secondary":null}}}`, later)},
			map[string]string{"CODEX_HOME": "/codex"},
			[]harness.Window{{Span: 30 * 24 * time.Hour, UsedPercent: 6, Resets: time.Unix(later, 0)}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, builtin(t, "codex").UsageIn(where(c.files, c.env), now))
		})
	}
}

func TestUsageOfAHarnessThatKeepsNoRecord(t *testing.T) {
	require.Nil(t, builtin(t, "agy").UsageIn(where(files{}, nil), time.Now()))
}
