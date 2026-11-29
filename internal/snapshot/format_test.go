package snapshot_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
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
		Dir:           "/srv/app",
		RexSession:    "s1",
		RexWindow:     "w1",
		RexBlock:      "b1",
		Unread:        true,
		Read:          true,
		PinnedAt:      unixtime.At(halfPast),
		WakeAt:        unixtime.At(halfPast.Add(time.Hour)),
		UntilWoken:    true,
		StateSince:    unixtime.At(halfPast.Add(time.Minute)),
		Began:         unixtime.At(halfPast.Add(-time.Hour)),
		WaitingOnWork: true,
		PullRequests: []state.PullRequest{{
			URL: "https://github.com/acme/app/pull/7", Number: 7, Title: "t", State: state.PRStateMerged,
			Health: triage.HealthClean, ResolvedAt: unixtime.At(halfPast), Source: state.SourceBranch,
		}},
		Launched: true,
		Parent:   "root",
		Closed:   true,
	}
	row := reflect.ValueOf(full)
	for i := range row.NumField() {
		require.False(t, row.Field(i).IsZero(), "Row.%s is unset, so the golden files miss it", row.Type().Field(i).Name)
	}
	snap := snapshot.New("v1.2.3", map[triage.Section][]snapshot.Row{
		triage.SectionNeedsYou: {full},
		triage.SectionActive:   {{Key: "b2", Label: "b2", Harness: "claude", Status: triage.StatusStarting}},
	}, snapshot.SortDefault)
	snap.Latest = "v1.3.0"
	return snap
}

func TestSnapshotFileGolden(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, state.New(dir).WriteSnapshot(goldenSnapshot(t), time.Unix(1_790_000_000, 0)))

	data, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	require.NoError(t, err)
	golden.Require(t, "snapshot_json", string(data))
}

func TestRowsJSONGolden(t *testing.T) {
	data, err := goldenSnapshot(t).MarshalRowsJSON()
	require.NoError(t, err)
	golden.Require(t, "ls_json", string(data))
}
