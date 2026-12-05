package state_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

// requireEveryField makes a field added to the type fail here until the
// golden file covers it.
func requireEveryField(t *testing.T, v any) {
	t.Helper()
	val := reflect.ValueOf(v)
	for i := range val.NumField() {
		if !val.Type().Field(i).IsExported() {
			continue
		}
		require.False(t, val.Field(i).IsZero(), "%s.%s is unset", val.Type().Name(), val.Type().Field(i).Name)
	}
}

func TestStateFileGolden(t *testing.T) {
	halfPast := time.Unix(1_790_000_000, 500_000_000)
	record := state.Record{
		Harness:    "claude",
		SessionID:  "0b6c7f9e",
		Name:       "fix <the> & spec",
		Title:      "Fix the flaky billing spec",
		Dir:        "/src/app",
		Model:      "opus",
		Worktree:   "/src/app/.worktrees/fix-the-spec",
		Branch:     "fix-the-spec",
		Repo:       "/src/app",
		Parent:     "a0",
		Reviewer:   true,
		RexSession: "work",
		Began:      unixtime.At(halfPast),
	}
	entry := triage.Entry{
		Alias: "flaky",
		Snooze: triage.Snooze{
			Kind:  triage.SnoozeUntilPR,
			Until: unixtime.At(halfPast.Add(time.Hour)),
			PRs: map[string]triage.PRBaseline{
				"https://github.com/o/r/pull/7": {
					Health:           triage.HealthFailing,
					Ready:            true,
					ReviewActivityAt: unixtime.At(halfPast.Add(9 * time.Minute)),
				},
			},
		},
		LastStatus:     triage.StatusDone,
		StateSince:     unixtime.At(halfPast.Add(2 * time.Minute)),
		PinnedAt:       unixtime.At(halfPast.Add(3 * time.Minute)),
		SettledAt:      unixtime.At(halfPast.Add(4 * time.Minute)),
		ShelvedAt:      unixtime.At(halfPast.Add(11 * time.Minute)),
		AcknowledgedAt: unixtime.At(halfPast.Add(5 * time.Minute)),
		LastVisitedAt:  unixtime.At(halfPast.Add(6 * time.Minute)),
		RevivedAt:      unixtime.At(halfPast.Add(7 * time.Minute)),
		RevivedPRs:     []string{"https://github.com/o/r/pull/7"},
		PRHealth:       triage.HealthFailing,
		PRWokeAt:       unixtime.At(halfPast.Add(10 * time.Minute)),
		PRNudge:        "Checks are failing on https://github.com/o/r/pull/7. Find out why and fix them.",
		Review: triage.Review{
			Reviewer:   "a3",
			StartedAt:  unixtime.At(halfPast.Add(12 * time.Minute)),
			Changes:    "5f2c1d0e9a8b7c6d",
			Rounds:     1,
			Hold:       true,
			Verdict:    triage.VerdictFindings,
			Findings:   2,
			Summary:    "The retry never backs off.",
			ReportedAt: unixtime.At(halfPast.Add(13 * time.Minute)),
			Unseen:     true,
			Outdated:   true,
			Nudge:      "A pre-review of your changes found 2 problems.",
		},
	}
	pr := state.PullRequest{
		URL:               "https://github.com/o/r/pull/7",
		Number:            7,
		Title:             "Retry the <upload>",
		State:             state.PRStateMerged,
		Health:            triage.HealthClean,
		Ready:             true,
		UnresolvedThreads: 1,
		ReviewActivityAt:  unixtime.At(halfPast.Add(9 * time.Minute)),
		ResolvedAt:        unixtime.At(halfPast.Add(8 * time.Minute)),
		Source:            state.SourceCapture,
	}
	requireEveryField(t, record)
	requireEveryField(t, entry)
	requireEveryField(t, entry.Snooze)
	requireEveryField(t, entry.Review)
	requireEveryField(t, entry.Snooze.PRs["https://github.com/o/r/pull/7"])
	requireEveryField(t, pr)

	dir := t.TempDir()
	st := &state.State{
		Records: map[string]state.Record{
			"a1": record,
			"a2": {Harness: "codex", Name: "n", Dir: "/d", RexSession: "work"},
		},
		Entries:      map[string]triage.Entry{"a1": entry, "a2": {}},
		PullRequests: map[string][]state.PullRequest{"a1": {pr, {URL: "https://github.com/o/r/pull/8", Source: state.SourceBranch}}},
		Adopted:      map[string]string{"block:review": "a1"},
		LastDir:      "/src",
		LastChoices:  state.Choices{Harness: "codex", Model: "gpt-6-luna", Effort: "high", Permissions: "read-only"},
		Runners: []state.Runner{
			{Harness: "codex", Model: "gpt-6-luna", Effort: "high", Uses: 3, Last: unixtime.At(halfPast)},
			{Harness: "cursor"},
		},
		Dirs: []state.DirUse{{Dir: "/src/app", Uses: 2, Last: unixtime.At(halfPast)}, {Dir: "/src/web"}},
	}
	requireEveryField(t, *st)
	store := state.New(dir)
	require.NoError(t, store.Update(replaceWith(st)))

	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	require.NoError(t, err)
	golden.Require(t, "state_json", string(data))

	back, err := store.Read()
	require.NoError(t, err)
	require.Equal(t, st, back)
}
