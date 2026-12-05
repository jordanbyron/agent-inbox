package snapshot_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

func TestPiles(t *testing.T) {
	ready := state.PullRequest{URL: "https://github.com/acme/app/pull/1", State: state.PRStateOpen, Health: triage.HealthClean, Ready: true}
	merged := state.PullRequest{URL: "https://github.com/acme/app/pull/2", State: state.PRStateMerged}
	sec := snapshot.Section{Name: triage.SectionActive, Rows: []snapshot.Row{
		{Key: "w", Status: triage.StatusWorking, RexBlock: "b1"},
		{Key: "n", Status: triage.StatusDone, RexBlock: "b2"},
		{Key: "r", Status: triage.StatusDone, RexBlock: "b3", PullRequests: []state.PullRequest{ready}},
		{Key: "r-child", Status: triage.StatusWorking, RexBlock: "b4", Parent: "r"},
		{Key: "m", Status: triage.StatusIdle, RexBlock: "b5", PullRequests: []state.PullRequest{merged, ready}},
		{Key: "n2", Status: triage.StatusIdle, RexBlock: "b6"},
	}}

	var got []string
	for _, p := range sec.Piles() {
		keys := []string{string(p.Name)}
		for _, r := range p.Rows {
			keys = append(keys, r.Key)
		}
		got = append(got, keys...)
	}
	require.Equal(t, []string{
		"resolved", "m",
		"ready", "r", "r-child",
		"no_pr", "n", "n2",
		"working", "w",
	}, got, "the row's own headline piles it, a family stays whole, and empty piles are left out")
}

func TestPiledReordersOnlyTheNamedSection(t *testing.T) {
	rows := []snapshot.Row{
		{Key: "w", Status: triage.StatusWorking, RexBlock: "b1"},
		{Key: "n", Status: triage.StatusDone, RexBlock: "b2"},
	}
	snap := snapshot.Snapshot{Sections: []snapshot.Section{
		{Name: triage.SectionNeedsYou, Rows: rows},
		{Name: triage.SectionActive, Rows: rows},
	}}
	piled := snap.Piled(triage.SectionActive)
	require.Equal(t, rows, piled.Sections[0].Rows)
	require.Equal(t, []snapshot.Row{rows[1], rows[0]}, piled.Sections[1].Rows)
	require.Equal(t, rows, snap.Sections[1].Rows, "the snapshot it came from is left as it was")
}
