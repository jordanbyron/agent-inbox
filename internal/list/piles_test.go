package list_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func pileRows() map[triage.Section][]snapshot.Row {
	ready := state.PullRequest{URL: "https://github.com/acme/app/pull/1", Number: 1, State: state.PRStateOpen, Health: triage.HealthClean, Ready: true}
	return map[triage.Section][]snapshot.Row{triage.SectionActive: {
		{Key: "r", Label: "ship the thing", Status: triage.StatusDone, RexBlock: "b1", Began: unixtime.At(now), PullRequests: []state.PullRequest{ready}},
		{Key: "n", Label: "look into it", Status: triage.StatusIdle, RexBlock: "b2", Began: unixtime.At(now)},
		{Key: "w", Label: "shells running", Status: triage.StatusWorking, WaitingOnWork: true, RexBlock: "b3", Began: unixtime.At(now)},
	}}
}

func TestPilesAreSections(t *testing.T) {
	s := newScreen(t, snapshot.New("v1", pileRows(), snapshot.SortDefault), 40, 30)
	frame := s.frame()
	require.NotContains(t, frame, "ACTIVE")
	require.Contains(t, frame, "▎ READY TO MERGE")
	require.Contains(t, frame, "▎ NO PR")

	require.Contains(t, s.press("tab").selectedLine(), "look into it", "Tab steps from one pile to the next")
	require.Contains(t, s.press("k", "z", "c").selectedLine(), "… 1 ready to merge", "a pile folds like any section")
}

func TestWorkingStartsFoldedOnlyWhenTheWatcherFoldedSomeone(t *testing.T) {
	t.Run("with fold_working off the watcher leaves everyone in Active, and Working opens", func(t *testing.T) {
		frame := newScreen(t, snapshot.New("v1", pileRows(), snapshot.SortDefault), 40, 30).frame()
		require.Contains(t, frame, "▎ WORKING")
		require.Contains(t, frame, "shells running")
	})

	t.Run("with fold_working on Working folds, the agent waiting on its shells too", func(t *testing.T) {
		rows := pileRows()
		rows[triage.SectionWorking] = []snapshot.Row{{Key: "x", Label: "busy", Status: triage.StatusWorking, RexBlock: "b4", Began: unixtime.At(now)}}
		frame := newScreen(t, snapshot.New("v1", rows, snapshot.SortDefault), 40, 30).frame()
		require.Contains(t, frame, "… 2 working")
		require.NotContains(t, frame, "shells running")
	})
}
