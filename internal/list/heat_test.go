package list_test

import (
	"image/color"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestAWaitOnYouHeatsUpWithAge(t *testing.T) {
	cases := []struct {
		name    string
		status  triage.Status
		section triage.Section
		waited  time.Duration
		want    string
	}{
		{"a fresh question is dim", triage.StatusBlocked, triage.SectionNeedsYou, 2 * time.Minute, `\x1b\[2m2m`},
		{"one left five minutes warms", triage.StatusBlocked, triage.SectionNeedsYou, 12 * time.Minute, `38;5;179m12m`},
		{"one left half an hour runs hot", triage.StatusDone, triage.SectionNeedsYou, 45 * time.Minute, `38;5;209m45m`},
		{"one left two hours burns, bold too", triage.StatusError, triage.SectionNeedsYou, 3 * time.Hour, `1;38;5;203m3h`},
		{"a working agent's time never heats", triage.StatusWorking, triage.SectionActive, 3 * time.Hour, `\x1b\[2m[^\x1b]*3h`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := snapshot.Row{Key: "a1", Label: "an agent", Status: tc.status, StateSince: unixtime.At(now.Add(-tc.waited))}
			snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{tc.section: {row}}, snapshot.SortDefault)
			for _, width := range []int{100, 40} {
				raw := newScreen(t, snap, width, 20).model.View().Content
				if tc.status == triage.StatusWorking && width == 40 {
					require.NotRegexp(t, `3h`, raw, "a narrow row shows no age that isn't a wait")
					continue
				}
				require.Regexp(t, tc.want, raw, "at %d columns", width)
			}
		})
	}
}

func TestOnALightBackgroundTheHeatTakesDeeperShades(t *testing.T) {
	row := snapshot.Row{Key: "a1", Label: "an agent", Status: triage.StatusDone, StateSince: unixtime.At(now.Add(-45 * time.Minute))}
	snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{triage.SectionNeedsYou: {row}}, snapshot.SortDefault)
	s := newScreen(t, snap, 100, 20).send(tea.BackgroundColorMsg{Color: color.White})
	require.Regexp(t, `38;5;166m45m`, s.model.View().Content)
}

func TestANarrowRowKeepsItsNameOverThePullRequest(t *testing.T) {
	lines := newScreen(t, fixture(t), 40, 30).lines()
	require.Contains(t, lines, " ▶ ✓ release notes for v2        #912 ± ", "the badge is its number and one health glyph")
}
