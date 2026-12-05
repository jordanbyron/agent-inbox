package triage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func pendingReview() triage.Entry {
	e := triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-time.Hour))}
	e.BeginReview("rv", "abc", false, false, now)
	return e
}

func TestBeginReviewCountsAutomaticRounds(t *testing.T) {
	var e triage.Entry

	e.BeginReview("r1", "a", true, true, now)
	e.BeginReview("r2", "b", true, true, now)

	require.Equal(t, triage.Review{Reviewer: "r2", StartedAt: unixtime.At(now), Changes: "b", Rounds: 2, Hold: true}, e.Review)

	e.BeginReview("r3", "c", false, false, now)

	require.Zero(t, e.Review.Rounds, "one you asked for starts the count again")
}

func TestAutoReviewDue(t *testing.T) {
	reported := func(rounds int, verdict triage.Verdict) triage.Entry {
		return triage.Entry{Review: triage.Review{Reviewer: "rv", Changes: "abc", Rounds: rounds, Verdict: verdict}}
	}
	cases := []struct {
		name    string
		entry   triage.Entry
		changes string
		want    bool
	}{
		{name: "an agent never pre-reviewed", changes: "abc", want: true},
		{name: "not while one is under way", entry: pendingReview(), changes: "def"},
		{name: "not the work already pre-reviewed", entry: reported(1, triage.VerdictFindings), changes: "abc"},
		{name: "new work after findings", entry: reported(1, triage.VerdictFindings), changes: "def", want: true},
		{name: "not past the rounds allowed", entry: reported(2, triage.VerdictFindings), changes: "def"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, c.entry.AutoReviewDue(c.changes, 2))
		})
	}
}

func TestReportReview(t *testing.T) {
	later := now.Add(5 * time.Minute)
	findings := triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 2, Summary: "s", Nudge: "read it"}
	clean := triage.ReviewReport{Verdict: triage.VerdictClean, Summary: "fine"}
	unclear := triage.ReviewReport{Verdict: triage.VerdictUnclear}
	with := func(verdict triage.Verdict) triage.Entry {
		e := pendingReview()
		e.Review.Verdict = verdict
		return e
	}
	cases := []struct {
		name     string
		before   triage.Entry
		reviewer string
		report   triage.ReviewReport
		taken    bool
	}{
		{name: "findings from the reviewer awaited", before: pendingReview(), reviewer: "rv", report: findings, taken: true},
		{name: "a clean pass", before: pendingReview(), reviewer: "rv", report: clean, taken: true},
		{name: "no verdict", before: pendingReview(), reviewer: "rv", report: unclear, taken: true},
		{name: "a reviewer that was replaced is not heard", before: pendingReview(), reviewer: "old", report: findings},
		{name: "a second verdict is not heard", before: with(triage.VerdictClean), reviewer: "rv", report: findings},
		{name: "a verdict follows an unclear report", before: with(triage.VerdictUnclear), reviewer: "rv", report: clean, taken: true},
		{name: "a verdict follows one given up on", before: with(triage.VerdictAbandoned), reviewer: "rv", report: findings, taken: true},
		{name: "no verdict does not follow an unclear report", before: with(triage.VerdictUnclear), reviewer: "rv", report: unclear},
		{name: "an agent never pre-reviewed hears nothing", reviewer: "rv", report: findings},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := c.before

			taken := e.ReportReview(c.reviewer, c.report, later)

			require.Equal(t, c.taken, taken)
			if !taken {
				require.Equal(t, c.before, e)
				return
			}
			require.Equal(t, c.report.Verdict, e.Review.Verdict)
			require.Equal(t, c.report.Findings, e.Review.Findings)
			require.Equal(t, c.report.Summary, e.Review.Summary)
			require.Equal(t, c.report.Nudge, e.Review.Nudge)
			require.True(t, e.Review.Unseen)
			require.Equal(t, unixtime.At(later), e.StateSince, "a report is news")
			require.False(t, e.Acknowledged())
		})
	}
}

func TestACleanReportStartsTheRoundsAgain(t *testing.T) {
	var e triage.Entry
	e.BeginReview("rv", "abc", true, false, now)

	e.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictClean}, now)

	require.Zero(t, e.Review.Rounds)
}

func TestObserveReviewGivesUpOnAReviewerThatCannotReport(t *testing.T) {
	seen := triage.Entry{LastStatus: triage.StatusWorking}
	cases := []struct {
		name     string
		reviewer triage.Row
		at       time.Time
		want     triage.Verdict
		summary  string
	}{
		{name: "at work", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}, Entry: seen}, at: now.Add(time.Minute)},
		{name: "waiting on you", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusBlocked, HasBlock: true}, Entry: seen}, at: now.Add(time.Minute)},
		{name: "still being started", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusStarting}}, at: now.Add(time.Minute)},
		{
			name: "its tab closed", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusWorking}, Entry: seen}, at: now.Add(time.Minute),
			want: triage.VerdictAbandoned, summary: "the reviewer's tab closed before it reported",
		},
		{
			name: "it failed", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusError, HasBlock: true}, Entry: seen}, at: now.Add(time.Minute),
			want: triage.VerdictAbandoned, summary: "the reviewer failed",
		},
		{
			name: "it ran out of patience", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}, Entry: seen},
			at:   now.Add(triage.ReviewPatience + time.Second),
			want: triage.VerdictAbandoned, summary: "the reviewer took too long",
		},
		{
			name: "it never started", reviewer: triage.Row{Agent: triage.Agent{Status: triage.StatusStarting}},
			at:   now.Add(triage.ReviewPatience + time.Second),
			want: triage.VerdictAbandoned, summary: "the reviewer took too long",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := pendingReview()
			e.Review.Hold = true

			e.ObserveReview(c.reviewer, c.at)

			require.Equal(t, c.want, e.Review.Verdict)
			require.Equal(t, c.summary, e.Review.Summary)
			require.Equal(t, c.want == triage.VerdictPending, e.Review.Pending())
		})
	}
}

func TestObserveReviewLeavesAReportAlone(t *testing.T) {
	e := pendingReview()
	e.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictClean}, now)
	want := e

	e.ObserveReview(triage.Row{Entry: triage.Entry{LastStatus: triage.StatusDone}}, now.Add(time.Hour))

	require.Equal(t, want, e)
}

func TestAHeldRowStaysQuietUntilItsPreReviewReports(t *testing.T) {
	failing := []triage.PullRequest{{URL: "u", Known: true, Health: triage.HealthFailing}}
	held := func(status triage.Status) triage.Row {
		e := triage.Entry{LastStatus: status, StateSince: unixtime.At(now)}
		e.BeginReview("rv", "abc", false, true, now)
		return triage.Row{Agent: triage.Agent{Status: status, HasBlock: true, PullRequests: failing}, Entry: e}
	}

	row := held(triage.StatusDone)
	require.True(t, row.Held())
	require.Equal(t, triage.SectionActive, row.Section(now, false), "failing checks wait for the reviewer")
	require.False(t, row.Unread())

	blocked := held(triage.StatusBlocked)
	require.False(t, blocked.Held())
	require.Equal(t, triage.SectionNeedsYou, blocked.Section(now, false), "an agent that asks is not held")

	unheld := held(triage.StatusDone)
	unheld.Entry.Review.Hold = false
	require.Equal(t, triage.SectionNeedsYou, unheld.Section(now, false))
	require.True(t, unheld.Unread())

	row.Entry.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictClean}, now.Add(time.Minute))
	require.False(t, row.Held())
	require.Equal(t, triage.SectionNeedsYou, row.Section(now.Add(time.Minute), false))
	require.True(t, row.Unread())

	gaveUp := held(triage.StatusDone)
	gaveUp.Entry.ObserveReview(triage.Row{Entry: triage.Entry{LastStatus: triage.StatusWorking}}, now.Add(time.Minute))
	require.False(t, gaveUp.Held(), "a reviewer that died holds nothing")
}

func TestFindingsNeedYouUntilTheTabIsSeen(t *testing.T) {
	e := pendingReview()
	e.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1, Nudge: "read it"}, now)
	agent := triage.Agent{Status: triage.StatusDone, HasBlock: true}
	row := triage.Row{Agent: agent, Entry: e}

	require.Equal(t, triage.SectionNeedsYou, row.Section(now, false))
	nudge, due := row.Entry.NudgeDue(agent)
	require.True(t, due)
	require.Equal(t, "read it", nudge)

	row.Entry.Nudged()
	_, due = row.Entry.NudgeDue(agent)
	require.False(t, due)

	row.Entry.Acknowledge(now.Add(time.Minute))
	require.Equal(t, triage.SectionActive, row.Section(now.Add(time.Minute), false))

	clean := pendingReview()
	clean.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictClean}, now)
	require.Equal(t, triage.SectionActive, triage.Row{Agent: agent, Entry: clean}.Section(now, false))
}

func TestAPullRequestNudgeGoesBeforeAPreReviews(t *testing.T) {
	e := triage.Entry{PRNudge: "checks", Review: triage.Review{Nudge: "findings"}}
	agent := triage.Agent{Status: triage.StatusIdle, HasBlock: true}

	first, _ := e.NudgeDue(agent)
	e.Nudged()
	second, _ := e.NudgeDue(agent)

	require.Equal(t, []string{"checks", "findings"}, []string{first, second})
}

func TestWorkingAgainOutdatesAReport(t *testing.T) {
	e := pendingReview()
	e.ReportReview("rv", triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1, Nudge: "read it"}, now)

	e.Observe(triage.Agent{Status: triage.StatusWorking, HasBlock: true}, now.Add(time.Minute))

	require.True(t, e.Review.Outdated)
	require.Empty(t, e.Review.Nudge, "it was given its next step another way")
	done := triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true}, Entry: e}
	require.False(t, done.ReviewNeedsYou())

	pending := pendingReview()
	pending.Observe(triage.Agent{Status: triage.StatusWorking, HasBlock: true}, now.Add(time.Minute))
	require.False(t, pending.Review.Outdated, "the reviewer reports on what it finds")
}
