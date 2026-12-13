package snapshot_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func goldenSnapshot(t *testing.T) snapshot.Snapshot {
	t.Helper()
	halfPast := time.Unix(1_790_000_000, 500_000_000)
	full := snapshot.Row{
		Key:           "a1",
		Label:         "fix <the> & spec",
		Alias:         "flaky",
		Harness:       "codex",
		Status:        triage.StatusBlocked,
		Kind:          snapshot.KindPermission,
		Detail:        "Bash: make test",
		Dir:           "/srv/app/.worktrees/fix-login",
		Repo:          "/srv/app",
		RexSession:    "s1",
		RexWindow:     "w1",
		RexBlock:      "b1",
		Unread:        true,
		Read:          true,
		PinnedAt:      unixtime.At(halfPast),
		Snooze:        triage.SnoozeFor(halfPast.Add(time.Hour)),
		CanSnoozePR:   true,
		StateSince:    unixtime.At(halfPast.Add(time.Minute)),
		Began:         unixtime.At(halfPast.Add(-time.Hour)),
		WaitingOnWork: true,
		OpenWork:      []snapshot.Work{{What: snapshot.WorkAgent, Title: "Find the flaky spec", Status: triage.StatusWorking}},
		PRWoke:        true,
		PullRequests: []state.PullRequest{{
			URL: "https://github.com/acme/app/pull/7", Number: 7, Title: "t", State: state.PRStateMerged,
			Health: triage.HealthClean, Ready: true, UnresolvedThreads: 1,
			ReviewActivityAt: unixtime.At(halfPast), ResolvedAt: unixtime.At(halfPast), Source: state.SourceBranch,
		}},
		Launched: true,
		Parent:   "root",
		Closed:   true,
	}
	snap := snapshot.New("v1.2.3", map[triage.Section][]snapshot.Row{
		triage.SectionNeedsYou: {full},
		triage.SectionActive:   {{Key: "b2", Label: "b2", Harness: "claude", Status: triage.StatusStarting}},
	}, snapshot.SortDefault)
	snap.Latest = "v1.3.0"
	snap.GHMissing = true
	window := harness.Window{
		Span: 7 * 24 * time.Hour, UsedPercent: 6, Resets: halfPast.UTC(), Scope: "Fable", Models: []string{"Fable"},
	}
	snap.Usage = map[string][]harness.Window{"claude": {{Span: 5 * time.Hour, UsedPercent: 2}, window}}
	requireEveryField(t, window)
	requireEveryField(t, full)
	requireEveryField(t, snap)
	requireEveryField(t, snap.Sections[0])
	return snap
}

// requireEveryField makes a field added to the type fail here until the
// golden files cover it.
func requireEveryField(t *testing.T, v any) {
	t.Helper()
	val := reflect.ValueOf(v)
	for i := range val.NumField() {
		require.False(t, val.Field(i).IsZero(), "%s.%s is unset", val.Type().Name(), val.Type().Field(i).Name)
	}
}

func TestSnapshotFileGolden(t *testing.T) {
	dir := t.TempDir()
	store := state.New(dir)
	snap := goldenSnapshot(t)
	require.NoError(t, store.WriteSnapshot(snap, time.Unix(1_790_000_000, 0)))

	data, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	require.NoError(t, err)
	golden.Require(t, "snapshot_json", string(data))

	var back snapshot.Snapshot
	_, err = store.ReadSnapshot(&back)
	require.NoError(t, err)
	require.Equal(t, snap, back)
}

func TestRowsJSONGolden(t *testing.T) {
	data, err := goldenSnapshot(t).MarshalRowsJSON()
	require.NoError(t, err)
	golden.Require(t, "ls_json", string(data))
}
