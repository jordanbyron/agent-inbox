package snapshot_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

func groupRows() []snapshot.Row {
	return []snapshot.Row{
		{Key: "web-1", Harness: "web"},
		{Key: "none"},
		{Key: "api-1", Harness: "API"},
		{Key: "web-child", Harness: "api", Parent: "web-1"},
		{Key: "api-2", Harness: "api"},
		{Key: "web-2", Harness: "web"},
	}
}

func rootHarness(family []snapshot.Row) string { return family[0].Harness }

func TestGroups(t *testing.T) {
	sec := snapshot.Section{Name: triage.SectionActive, Rows: groupRows()}

	var got []string
	for _, g := range sec.Groups(rootHarness) {
		keys := []string{"[" + g.Name + "]"}
		for _, r := range g.Rows {
			keys = append(keys, r.Key)
		}
		got = append(got, keys...)
	}
	require.Equal(t, []string{
		"[API]", "api-1",
		"[api]", "api-2",
		"[web]", "web-1", "web-child", "web-2",
		"[]", "none",
	}, got, "names sort ignoring case, the unnamed group is last, and a family stays whole in its section's order")
}

func TestKeep(t *testing.T) {
	snap := snapshot.Snapshot{Sections: []snapshot.Section{
		{Name: triage.SectionActive, Rows: groupRows()},
		{Name: triage.SectionSettled, Rows: []snapshot.Row{{Key: "old", Harness: "web"}, {Key: "older", Harness: "api"}}},
	}}

	kept := snap.Keep(func(family []snapshot.Row) bool { return family[0].Harness == "web" })

	var got []string
	for _, r := range kept.Rows() {
		got = append(got, r.Key)
	}
	require.Equal(t, []string{"web-1", "web-child", "web-2", "old"}, got, "a kept family brings its children, in every section")
	require.Len(t, kept.Sections, 2, "a section stays, even emptied")
}
