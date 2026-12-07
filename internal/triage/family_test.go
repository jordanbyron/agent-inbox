package triage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestFamilySection(t *testing.T) {
	workingRow := triage.Row{Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}}
	activeRow := triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true}}
	needsYouRow := triage.Row{Agent: triage.Agent{Status: triage.StatusBlocked, HasBlock: true}}
	settledRow := triage.Row{Agent: triage.Agent{Status: triage.StatusDone}, Entry: triage.Entry{SettledAt: unixtime.At(now)}}
	snoozedRow := triage.Row{
		Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true},
		Entry: triage.Entry{Snooze: triage.SnoozeFor(now.Add(time.Hour))},
	}
	pinnedRow := triage.Row{
		Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true},
		Entry: triage.Entry{PinnedAt: unixtime.At(now)},
	}
	failing := []triage.PullRequest{{URL: "https://github.com/o/r/pull/7", Known: true, Health: triage.HealthFailing}}
	failingChildRow := triage.Row{Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, Began: began, PullRequests: failing}}
	failingFoundRow := triage.Row{Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, PullRequests: failing}}
	closedRow := triage.Row{Agent: triage.Agent{Status: triage.StatusBlocked, Began: began, PullRequests: failing}}

	cases := []struct {
		name        string
		family      triage.Family
		foldWorking bool
		want        triage.Section
	}{
		{
			name:        "a lone root keeps its section",
			family:      triage.Family{Root: workingRow},
			foldWorking: true,
			want:        triage.SectionWorking,
		},
		{
			name:        "a child needing you brings the family to Needs you",
			family:      triage.Family{Root: activeRow, Children: []triage.Row{workingRow, needsYouRow}},
			foldWorking: true,
			want:        triage.SectionNeedsYou,
		},
		{
			name:        "the root needing you does too",
			family:      triage.Family{Root: needsYouRow, Children: []triage.Row{workingRow}},
			foldWorking: true,
			want:        triage.SectionNeedsYou,
		},
		{
			name:        "a finished child outranks a working root",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{activeRow}},
			foldWorking: true,
			want:        triage.SectionActive,
		},
		{
			name:        "a child needing you outranks a finished child and working root",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{activeRow, needsYouRow}},
			foldWorking: true,
			want:        triage.SectionNeedsYou,
		},
		{
			name:        "all at work is Working when folded",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{workingRow}},
			foldWorking: true,
			want:        triage.SectionWorking,
		},
		{
			name:        "all at work is Active when not folded",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{workingRow}},
			foldWorking: false,
			want:        triage.SectionActive,
		},
		{
			name:        "a child's failing pull request brings the family to Needs you",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{failingChildRow}},
			foldWorking: true,
			want:        triage.SectionNeedsYou,
		},
		{
			name:        "a found child's, with no start time, only shows on its row",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{failingFoundRow}},
			foldWorking: true,
			want:        triage.SectionActive,
		},
		{
			name:        "a settled child counts for nothing",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{settledRow}},
			foldWorking: true,
			want:        triage.SectionWorking,
		},
		{
			name:        "a closed child counts for nothing, whatever it last said",
			family:      triage.Family{Root: workingRow, Children: []triage.Row{closedRow}},
			foldWorking: true,
			want:        triage.SectionWorking,
		},
		{
			name:        "a snoozed root holds the family, blocked child and all",
			family:      triage.Family{Root: snoozedRow, Children: []triage.Row{needsYouRow}},
			foldWorking: true,
			want:        triage.SectionSnoozed,
		},
		{
			name:        "a pinned root holds it too",
			family:      triage.Family{Root: pinnedRow, Children: []triage.Row{needsYouRow}},
			foldWorking: true,
			want:        triage.SectionPinned,
		},
		{
			name:        "a settled root settles the family",
			family:      triage.Family{Root: settledRow, Children: []triage.Row{needsYouRow}},
			foldWorking: true,
			want:        triage.SectionSettled,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.family.Section(now, tc.foldWorking))
		})
	}
}

func TestFamilyShouldAutoSettle(t *testing.T) {
	pr := func(n string) triage.PullRequest {
		return triage.PullRequest{URL: "https://github.com/o/r/pull/" + n, Known: true}
	}
	resolved := func(n string, at time.Time) triage.PullRequest {
		p := pr(n)
		p.ResolvedAt = at
		return p
	}
	rootResolved := resolved("1", began.Add(time.Hour))
	rootRow := func(prs ...triage.PullRequest) triage.Row {
		return triage.Row{
			Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, Began: began, PullRequests: prs},
		}
	}

	cases := []struct {
		name   string
		family triage.Family
		shown  bool
		want   bool
	}{
		{
			name:   "a lone root with a resolved pull request settles",
			family: triage.Family{Root: rootRow(rootResolved)},
			want:   true,
		},
		{
			name: "a working child keeps the family from settling",
			family: triage.Family{
				Root:     rootRow(rootResolved),
				Children: []triage.Row{{Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}}},
			},
		},
		{
			name: "a child in error keeps the family from settling",
			family: triage.Family{
				Root:     rootRow(rootResolved),
				Children: []triage.Row{{Agent: triage.Agent{Status: triage.StatusError, HasBlock: true}}},
			},
		},
		{
			name: "a child that has reported nothing yet keeps the family from settling",
			family: triage.Family{
				Root:     rootRow(rootResolved),
				Children: []triage.Row{{Agent: triage.Agent{Status: triage.StatusStarting, HasBlock: true}}},
			},
		},
		{
			name: "an open pull request on a child holds the family",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, Began: began.Add(time.Hour), PullRequests: []triage.PullRequest{pr("2")}},
				}},
			},
		},
		{
			name: "an open pull request on a found child, with no start time, holds nothing",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, PullRequests: []triage.PullRequest{pr("2")}},
				}},
			},
			want: true,
		},
		{
			name: "a pull request resolved before the child began is its mention, not the family's",
			family: triage.Family{
				Root: rootRow(),
				Children: []triage.Row{{
					Agent: triage.Agent{
						Status: triage.StatusIdle, HasBlock: true, Began: began.Add(time.Hour),
						PullRequests: []triage.PullRequest{resolved("3", began.Add(30*time.Minute))},
					},
				}},
			},
			want: false,
		},
		{
			name: "a pull request resolved after the child began settles a root with none of its own",
			family: triage.Family{
				Root: rootRow(),
				Children: []triage.Row{{
					Agent: triage.Agent{
						Status: triage.StatusIdle, HasBlock: true, Began: began.Add(time.Hour),
						PullRequests: []triage.PullRequest{
							resolved("3", began.Add(30*time.Minute)),
							resolved("4", began.Add(2*time.Hour)),
						},
					},
				}},
			},
			want: true,
		},
		{
			name: "a closed child's last status holds nothing, and its resolved pull request counts",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{
						Status:       triage.StatusWorking,
						Began:        began.Add(time.Hour),
						PullRequests: []triage.PullRequest{resolved("2", began.Add(2*time.Hour)), rootResolved},
					},
				}},
			},
			want: true,
		},
		{
			name: "a closed child's open pull request still holds the family",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{
						Status:       triage.StatusIdle,
						Began:        began.Add(time.Hour),
						PullRequests: []triage.PullRequest{pr("2"), rootResolved},
					},
				}},
			},
		},
		{
			name: "a child revived on the resolved pull requests holds the family",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, Began: began.Add(time.Hour)},
					Entry: triage.Entry{RevivedAt: unixtime.At(now), RevivedPRs: []string{rootResolved.URL}},
				}},
			},
		},
		{
			name: "a child's revive clears once another pull request resolves",
			family: triage.Family{
				Root: rootRow(rootResolved),
				Children: []triage.Row{{
					Agent: triage.Agent{
						Status:       triage.StatusIdle,
						HasBlock:     true,
						Began:        began.Add(time.Hour),
						PullRequests: []triage.PullRequest{resolved("2", now)},
					},
					Entry: triage.Entry{RevivedAt: unixtime.At(now.Add(-time.Minute)), RevivedPRs: []string{rootResolved.URL}},
				}},
			},
			want: true,
		},
		{
			name:   "not while any member's tab is shown",
			family: triage.Family{Root: rootRow(rootResolved)},
			shown:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.family.ShouldAutoSettle(now, tc.shown))
		})
	}
}
