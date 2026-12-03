package triage_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestObserve(t *testing.T) {
	cases := []struct {
		name   string
		before triage.Entry
		agent  triage.Agent
		at     time.Time
		want   triage.Entry
	}{
		{
			name:  "a first sighting records the status and when it began",
			agent: triage.Agent{Status: triage.StatusWorking},
			at:    now,
			want:  triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
		},
		{
			name:   "the same status leaves state since alone",
			before: triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now.Add(100 * time.Second),
			want:   triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
		},
		{
			name:   "a new status moves state since",
			before: triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
			agent:  triage.Agent{Status: triage.StatusDone},
			at:     now.Add(200 * time.Second),
			want:   triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(200 * time.Second))},
		},
		{
			name:   "an elapsed snooze ends",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(-time.Second)), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-time.Hour))},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now,
			want:   triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-time.Hour))},
		},
		{
			name:   "a snooze that has not run out holds",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(15 * time.Minute)), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-time.Hour))},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now.Add(time.Minute),
			want:   triage.Entry{Snooze: triage.SnoozeFor(now.Add(15 * time.Minute)), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-time.Hour))},
		},
		{
			name:   "a snooze until woken holds for a month",
			before: triage.Entry{Snooze: triage.SnoozeForWoken(), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now.Add(30 * 24 * time.Hour),
			want:   triage.Entry{Snooze: triage.SnoozeForWoken(), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
		},
		{
			name:   "becoming blocked ends a snooze",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(15 * time.Minute)), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-400 * time.Second))},
			agent:  triage.Agent{Status: triage.StatusBlocked},
			at:     now,
			want:   triage.Entry{LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now)},
		},
		{
			name:   "failing ends a snooze until woken",
			before: triage.Entry{Snooze: triage.SnoozeForWoken(), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-400 * time.Second))},
			agent:  triage.Agent{Status: triage.StatusError},
			at:     now,
			want:   triage.Entry{LastStatus: triage.StatusError, StateSince: unixtime.At(now)},
		},
		{
			name:   "an agent already blocked when snoozed stays snoozed",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(15 * time.Minute)), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-10 * time.Minute))},
			agent:  triage.Agent{Status: triage.StatusBlocked},
			at:     now.Add(time.Minute),
			want:   triage.Entry{Snooze: triage.SnoozeFor(now.Add(15 * time.Minute)), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-10 * time.Minute))},
		},
		{
			name:   "trouble on a blocked agent's pull request keeps its snooze",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(24 * time.Hour)), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-10 * time.Minute))},
			agent:  triage.Agent{Status: triage.StatusBlocked, Began: began, PullRequests: []triage.PullRequest{withHealth(triage.HealthConflicting)}},
			at:     now,
			want:   triage.Entry{Snooze: triage.SnoozeFor(now.Add(24 * time.Hour)), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now), PRHealth: triage.HealthConflicting},
		},
		{
			name:   "an agent snoozed before it was first observed stays snoozed",
			before: triage.Entry{Snooze: triage.SnoozeFor(now.Add(time.Hour))},
			agent:  triage.Agent{Status: triage.StatusBlocked},
			at:     now.Add(5 * time.Second),
			want:   triage.Entry{Snooze: triage.SnoozeFor(now.Add(time.Hour)), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(5 * time.Second))},
		},
		{
			name:   "the same state keeps an acknowledge",
			before: triage.Entry{AcknowledgedAt: unixtime.At(now), LastVisitedAt: unixtime.At(now), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-time.Minute))},
			agent:  triage.Agent{Status: triage.StatusBlocked},
			at:     now.Add(30 * time.Second),
			want:   triage.Entry{AcknowledgedAt: unixtime.At(now), LastVisitedAt: unixtime.At(now), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-time.Minute))},
		},
		{
			name:   "a new state lifts an acknowledge and keeps the visit",
			before: triage.Entry{AcknowledgedAt: unixtime.At(now), LastVisitedAt: unixtime.At(now), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-time.Minute))},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now.Add(30 * time.Second),
			want:   triage.Entry{LastVisitedAt: unixtime.At(now), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(30 * time.Second))},
		},
		{
			name:   "a new state keeps a restore",
			before: triage.Entry{RevivedAt: unixtime.At(now), RevivedPRs: []string{merged.URL}, LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-time.Minute))},
			agent:  triage.Agent{Status: triage.StatusWorking},
			at:     now.Add(30 * time.Second),
			want:   triage.Entry{RevivedAt: unixtime.At(now), RevivedPRs: []string{merged.URL}, LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(30 * time.Second))},
		},
		{
			name:   "a new state keeps a settle",
			before: triage.Entry{SettledAt: unixtime.At(now), LastStatus: triage.StatusWorking, StateSince: unixtime.At(now.Add(-time.Minute))},
			agent:  triage.Agent{Status: triage.StatusBlocked},
			at:     now.Add(30 * time.Second),
			want:   triage.Entry{SettledAt: unixtime.At(now), LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(30 * time.Second))},
		},
		{
			name:   "a clean pull request changes nothing",
			before: triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-10 * time.Minute)), AcknowledgedAt: unixtime.At(now.Add(-5 * time.Minute))},
			agent:  triage.Agent{Status: triage.StatusDone, Began: began, PullRequests: []triage.PullRequest{withHealth(triage.HealthClean)}},
			at:     now,
			want:   triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-10 * time.Minute)), AcknowledgedAt: unixtime.At(now.Add(-5 * time.Minute))},
		},
		{
			name:   "a pull request gh has not described leaves the recorded trouble alone",
			before: triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-10 * time.Minute)), PRHealth: triage.HealthFailing, AcknowledgedAt: unixtime.At(now.Add(-5 * time.Minute))},
			agent:  triage.Agent{Status: triage.StatusDone, Began: began, PullRequests: []triage.PullRequest{unknown}},
			at:     now,
			want:   triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-10 * time.Minute)), PRHealth: triage.HealthFailing, AcknowledgedAt: unixtime.At(now.Add(-5 * time.Minute))},
		},
		{
			name:  "a first sighting with no pull request records no trouble",
			agent: triage.Agent{Status: triage.StatusWorking},
			at:    now,
			want:  triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
		},
		{
			name:   "times are kept to the second",
			before: triage.Entry{LastStatus: triage.StatusWorking, StateSince: unixtime.At(now)},
			agent:  triage.Agent{Status: triage.StatusDone},
			at:     now.Add(1500 * time.Millisecond),
			want:   triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(time.Second))},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := tc.before
			entry.Observe(tc.agent, tc.at)
			require.Equal(t, tc.want, entry)
		})
	}
}

func TestObservePullRequestTroubleIsAStateChange(t *testing.T) {
	done := func(health triage.Health) triage.Agent {
		return triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{withHealth(health)}}
	}
	entry := triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-10 * time.Minute)), AcknowledgedAt: unixtime.At(now.Add(-5 * time.Minute))}

	entry.Observe(done(triage.HealthFailing), now.Add(10*time.Second))
	require.Equal(t, triage.HealthFailing, entry.PRHealth)
	require.Equal(t, now.Add(10*time.Second), entry.StateSince.Time)
	require.True(t, entry.AcknowledgedAt.IsZero())

	entry.Observe(done(triage.HealthFailing), now.Add(20*time.Second))
	require.Equal(t, now.Add(10*time.Second), entry.StateSince.Time)

	entry.Observe(done(triage.HealthClean), now.Add(30*time.Second))
	require.Equal(t, triage.HealthUnknown, entry.PRHealth)
	require.Equal(t, now.Add(30*time.Second), entry.StateSince.Time)
}

func TestSeenPullRequestTroubleHoldsUntilItChanges(t *testing.T) {
	done := func(health triage.Health) triage.Row {
		return triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{withHealth(health)}}}
	}
	var entry triage.Entry
	observe := func(row triage.Row, at time.Time) triage.Section {
		entry.Observe(row.Agent, at)
		row.Entry = entry
		return row.Section(at, false)
	}

	observe(done(triage.HealthUnknown), now)
	require.Equal(t, triage.SectionNeedsYou, observe(done(triage.HealthFailing), now.Add(10*time.Second)))
	entry.Acknowledge(now.Add(20 * time.Second))
	require.Equal(t, triage.SectionActive, observe(done(triage.HealthFailing), now.Add(30*time.Second)))
	observe(done(triage.HealthClean), now.Add(40*time.Second))
	require.Equal(t, triage.SectionNeedsYou, observe(done(triage.HealthChangesRequested), now.Add(50*time.Second)))
}

func TestSeenBlockedAgentNeedsYouAgainAfterItsStateChanges(t *testing.T) {
	agent := triage.Agent{Status: triage.StatusBlocked, HasBlock: true}
	entry := triage.Entry{LastStatus: triage.StatusBlocked, StateSince: unixtime.At(now.Add(-time.Minute))}
	entry.Acknowledge(now)
	require.Equal(t, triage.SectionActive, triage.Row{Agent: agent, Entry: entry}.Section(now, false))

	agent.Status = triage.StatusWorking
	entry.Observe(agent, now.Add(30*time.Second))
	agent.Status = triage.StatusBlocked
	entry.Observe(agent, now.Add(time.Minute))

	require.True(t, entry.AcknowledgedAt.IsZero())
	require.Equal(t, triage.SectionNeedsYou, triage.Row{Agent: agent, Entry: entry}.Section(now.Add(time.Minute), false))
}

func TestSnooze(t *testing.T) {
	var entry triage.Entry

	entry.SetSnooze(triage.SnoozeFor(now.Add(time.Hour)))
	require.Equal(t, triage.Entry{Snooze: triage.SnoozeFor(now.Add(time.Hour))}, entry)
	require.True(t, entry.Snoozed(now))
	require.False(t, entry.SnoozeExpired(now))
	require.True(t, entry.SnoozeExpired(now.Add(time.Hour)))

	entry.SetSnooze(triage.SnoozeForWoken())
	require.Equal(t, triage.Entry{Snooze: triage.SnoozeForWoken()}, entry)
	require.True(t, entry.Snoozed(now.Add(365*24*time.Hour)))
	require.False(t, entry.SnoozeExpired(now.Add(365*24*time.Hour)))

	entry.SetSnooze(triage.SnoozeForPRs([]triage.PullRequest{open}))
	require.Equal(t, triage.Entry{Snooze: triage.SnoozeForPRs([]triage.PullRequest{open})}, entry)
	require.True(t, entry.Snoozed(now.Add(365*24*time.Hour)))
	require.False(t, entry.SnoozeExpired(now.Add(365*24*time.Hour)))

	entry.SetSnooze(triage.SnoozeFor(now.Add(time.Hour)))
	require.Equal(t, triage.Entry{Snooze: triage.SnoozeFor(now.Add(time.Hour))}, entry)
}

func TestObservePRs(t *testing.T) {
	urlA := "https://github.com/acme/app/pull/7"
	urlB := "https://github.com/acme/app/pull/8"
	t1 := now.Add(-10 * time.Minute)
	t2 := now.Add(-time.Minute)

	mkPR := func(url string, health triage.Health, ready bool, activity time.Time) triage.PullRequest {
		return triage.PullRequest{URL: url, Known: true, Health: health, Ready: ready, ReviewActivityAt: activity}
	}
	snoozedOn := func(prs ...triage.PullRequest) triage.Entry {
		e := triage.Entry{LastStatus: triage.StatusDone, StateSince: unixtime.At(now.Add(-time.Hour))}
		e.SetSnooze(triage.SnoozeForPRs(prs))
		return e
	}

	cases := []struct {
		name        string
		before      triage.Entry
		prs         []triage.PullRequest
		wantSnoozed bool
		// wantNudge is what a wake has the agent told, and empty when
		// nothing wakes it.
		wantNudge string
	}{
		{
			name:        "an unchanged open pull request keeps the snooze",
			before:      snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:         []triage.PullRequest{mkPR(urlA, triage.HealthClean, false, t1)},
			wantSnoozed: true,
		},
		{
			name:      "failing checks wake the snooze into Needs you",
			before:    snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:       []triage.PullRequest{mkPR(urlA, triage.HealthFailing, false, t1)},
			wantNudge: "Checks are failing on " + urlA + ". Find out why and fix them.",
		},
		{
			name:      "changes requested wake the snooze into Needs you",
			before:    snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:       []triage.PullRequest{mkPR(urlA, triage.HealthChangesRequested, false, t2)},
			wantNudge: "Changes were requested on " + urlA + ". Read the review and address it.",
		},
		{
			name:      "becoming ready to merge wakes the snooze into Needs you",
			before:    snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:       []triage.PullRequest{mkPR(urlA, triage.HealthClean, true, t1)},
			wantNudge: urlA + " is ready to merge.",
		},
		{
			name:      "new review activity wakes the snooze even with old threads",
			before:    snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:       []triage.PullRequest{mkPR(urlA, triage.HealthClean, false, t2)},
			wantNudge: "There are new review comments on " + urlA + ". Read them and address them.",
		},
		{
			name:        "failing checks recovering to clean with old threads does not falsely wake",
			before:      snoozedOn(triage.PullRequest{URL: urlA, Known: true, Health: triage.HealthFailing, UnresolvedThreads: 2, ReviewActivityAt: t1}),
			prs:         []triage.PullRequest{{URL: urlA, Known: true, Health: triage.HealthClean, UnresolvedThreads: 2, ReviewActivityAt: t1}},
			wantSnoozed: true,
		},
		{
			name:        "a push clearing ready while checks run does not falsely wake",
			before:      snoozedOn(mkPR(urlA, triage.HealthClean, true, t1)),
			prs:         []triage.PullRequest{mkPR(urlA, triage.HealthClean, false, t1)},
			wantSnoozed: true,
		},
		{
			name:        "a conflict keeps the snooze",
			before:      snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:         []triage.PullRequest{mkPR(urlA, triage.HealthConflicting, false, t1)},
			wantSnoozed: true,
		},
		{
			name:        "trouble already present when snoozed keeps the snooze",
			before:      snoozedOn(mkPR(urlA, triage.HealthFailing, false, t1)),
			prs:         []triage.PullRequest{mkPR(urlA, triage.HealthFailing, false, t1)},
			wantSnoozed: true,
		},
		{
			name:        "headline switch from failing PR A to PR B with old threads does not falsely wake",
			before:      snoozedOn(mkPR(urlA, triage.HealthFailing, false, t1), triage.PullRequest{URL: urlB, Known: true, Health: triage.HealthClean, UnresolvedThreads: 2, ReviewActivityAt: t1}),
			prs:         []triage.PullRequest{mkPR(urlA, triage.HealthClean, false, t1), {URL: urlB, Known: true, Health: triage.HealthClean, UnresolvedThreads: 2, ReviewActivityAt: t1}},
			wantSnoozed: true,
		},
		{
			name:      "new activity on a non-headline PR B still wakes",
			before:    snoozedOn(mkPR(urlA, triage.HealthFailing, false, t1), mkPR(urlB, triage.HealthClean, false, t1)),
			prs:       []triage.PullRequest{mkPR(urlA, triage.HealthFailing, false, t1), mkPR(urlB, triage.HealthClean, false, t2)},
			wantNudge: "There are new review comments on " + urlB + ". Read them and address them.",
		},
		{
			name:   "an unknown-state pull request does not hold the snooze forever",
			before: snoozedOn(triage.PullRequest{URL: urlA}),
			prs:    []triage.PullRequest{{URL: urlA}},
		},
		{
			name:   "all watched pull requests resolving clears the snooze without demanding attention",
			before: snoozedOn(mkPR(urlA, triage.HealthClean, true, t1)),
			prs:    []triage.PullRequest{{URL: urlA, Known: true, ResolvedAt: now}},
		},
		{
			name:        "one of two watched pull requests resolving keeps waiting on the other",
			before:      snoozedOn(mkPR(urlA, triage.HealthClean, false, t1), mkPR(urlB, triage.HealthClean, false, t1)),
			prs:         []triage.PullRequest{{URL: urlA, Known: true, ResolvedAt: now}, mkPR(urlB, triage.HealthClean, false, t1)},
			wantSnoozed: true,
		},
		{
			name:   "unlinking the watched pull request clears the snooze",
			before: snoozedOn(mkPR(urlA, triage.HealthClean, false, t1)),
			prs:    nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := tc.before
			entry.ObservePRs(tc.prs, now)
			require.Equal(t, tc.wantSnoozed, entry.Snoozed(now))
			require.Equal(t, tc.wantNudge != "", entry.WokeFromPR())
			require.Equal(t, tc.wantNudge, entry.PRNudge)
		})
	}
}

func TestObservePRsUpdatesBaselineAfterNonWakingRecovery(t *testing.T) {
	url := "https://github.com/acme/app/pull/7"
	var entry triage.Entry
	entry.SetSnooze(triage.SnoozeForPRs([]triage.PullRequest{{URL: url, Known: true, Health: triage.HealthFailing}}))

	// CI recovers to clean: stays snoozed and records clean in the baseline.
	entry.ObservePRs([]triage.PullRequest{{URL: url, Known: true, Health: triage.HealthClean}}, now)
	require.True(t, entry.Snoozed(now))

	// CI breaks again: now wakes because the baseline moved to clean.
	entry.ObservePRs([]triage.PullRequest{{URL: url, Known: true, Health: triage.HealthFailing}}, now.Add(time.Minute))
	require.False(t, entry.Snoozed(now.Add(time.Minute)))
	require.True(t, entry.WokeFromPR())

	// Acknowledging clears WokeFromPR.
	entry.Acknowledge(now.Add(2 * time.Minute))
	require.False(t, entry.WokeFromPR())
}

func TestNudgeDueOnlyAtThePrompt(t *testing.T) {
	entry := triage.Entry{PRNudge: "Checks are failing."}
	cases := []struct {
		name  string
		agent triage.Agent
		due   bool
	}{
		{name: "done", agent: triage.Agent{Status: triage.StatusDone, HasBlock: true}, due: true},
		{name: "idle", agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true}, due: true},
		{name: "still starting after a reopen", agent: triage.Agent{Status: triage.StatusStarting, HasBlock: true}},
		{name: "working", agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}},
		{name: "asking a question, which typing would answer", agent: triage.Agent{Status: triage.StatusBlocked, HasBlock: true}},
		{name: "shelved, with no tab", agent: triage.Agent{Status: triage.StatusDone}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, due := entry.NudgeDue(tc.agent)
			require.Equal(t, tc.due, due)
			require.Equal(t, "Checks are failing.", text)
		})
	}

	entry.Nudged()
	_, due := entry.NudgeDue(triage.Agent{Status: triage.StatusDone, HasBlock: true})
	require.False(t, due, "a nudge is typed once")
}

func TestANudgeLapses(t *testing.T) {
	cases := []struct {
		name  string
		lapse func(e *triage.Entry)
	}{
		{name: "when the agent goes back to work", lapse: func(e *triage.Entry) {
			e.Observe(triage.Agent{Status: triage.StatusWorking, HasBlock: true}, now)
		}},
		{name: "when it is snoozed again", lapse: func(e *triage.Entry) { e.SetSnooze(triage.SnoozeForWoken()) }},
		{name: "when it is revived", lapse: func(e *triage.Entry) { e.Revive(triage.Agent{}, now) }},
		{name: "when it is settled", lapse: func(e *triage.Entry) { e.Settle(now) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := triage.Entry{LastStatus: triage.StatusDone, PRNudge: "Checks are failing."}
			tc.lapse(&entry)
			require.Empty(t, entry.PRNudge)
		})
	}
}

func TestANudgeOutlastsSeeingTheTab(t *testing.T) {
	entry := triage.Entry{LastStatus: triage.StatusDone, PRNudge: "Checks are failing.", PRWokeAt: unixtime.At(now)}

	entry.Acknowledge(now)
	entry.Observe(triage.Agent{Status: triage.StatusIdle, HasBlock: true}, now)

	require.Equal(t, "Checks are failing.", entry.PRNudge)
}

func TestReviveEndsASnoozeASettleAndAShelvingAndRemembersWhatHadResolved(t *testing.T) {
	agent := triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{merged, open, old}}
	var entry triage.Entry
	entry.SetSnooze(triage.SnoozeFor(now.Add(time.Hour)))
	entry.Settle(now)
	entry.Shelve(now)

	entry.Revive(agent, now.Add(time.Second))

	require.Equal(t, triage.Entry{RevivedAt: unixtime.At(now.Add(time.Second)), RevivedPRs: []string{merged.URL, old.URL}}, entry)
}

func TestSettleEndsASnoozeAShelvingAndARevival(t *testing.T) {
	agent := triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{merged}}
	var entry triage.Entry
	entry.SetSnooze(triage.SnoozeFor(now.Add(time.Hour)))
	entry.Revive(agent, now)
	entry.Shelve(now)

	entry.Settle(now.Add(time.Second))

	require.Equal(t, triage.Entry{SettledAt: unixtime.At(now.Add(time.Second))}, entry)
	require.True(t, triage.Row{Agent: agent, Entry: entry}.ShouldAutoSettle(now.Add(time.Second), false))
}

func TestUnshelveKeepsTheSnoozeAndAPullRequestWake(t *testing.T) {
	var entry triage.Entry
	entry.SetSnooze(triage.SnoozeForWoken())
	entry.PRWokeAt = unixtime.At(now)
	entry.Shelve(now)
	require.True(t, entry.Shelved())

	entry.Unshelve()

	require.Equal(t, triage.Entry{Snooze: triage.SnoozeForWoken(), PRWokeAt: unixtime.At(now)}, entry)
}

func TestAcknowledgeStampsBothClocks(t *testing.T) {
	var entry triage.Entry

	entry.Acknowledge(now)

	require.Equal(t, triage.Entry{AcknowledgedAt: unixtime.At(now), LastVisitedAt: unixtime.At(now)}, entry)
}

func TestTogglePin(t *testing.T) {
	var entry triage.Entry

	entry.TogglePin(now)
	require.Equal(t, triage.Entry{PinnedAt: unixtime.At(now)}, entry)
	require.True(t, entry.Pinned())

	entry.TogglePin(now.Add(5 * time.Second))
	require.Equal(t, triage.Entry{}, entry)
	require.False(t, entry.Pinned())
}

func TestAPinHoldsThroughASnoozeAndARevival(t *testing.T) {
	row := triage.Row{Agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true}}
	row.Entry.TogglePin(now)

	row.Entry.SetSnooze(triage.SnoozeFor(now.Add(time.Hour)))
	require.Equal(t, triage.SectionSnoozed, row.Section(now, false))

	row.Entry.Revive(row.Agent, now)
	require.Equal(t, triage.SectionPinned, row.Section(now, false))
}

func TestEntryJSON(t *testing.T) {
	entry := triage.Entry{
		Alias:          "flaky",
		Snooze:         triage.SnoozeFor(now.Add(time.Hour)),
		LastStatus:     triage.StatusBlocked,
		StateSince:     unixtime.At(now),
		PinnedAt:       unixtime.At(now.Add(1 * time.Second)),
		SettledAt:      unixtime.At(now.Add(2 * time.Second)),
		AcknowledgedAt: unixtime.At(now.Add(3 * time.Second)),
		LastVisitedAt:  unixtime.At(now.Add(4 * time.Second)),
		RevivedAt:      unixtime.At(now.Add(5 * time.Second)),
		RevivedPRs:     []string{merged.URL},
		PRHealth:       triage.HealthFailing,
		PRWokeAt:       unixtime.At(now.Add(6 * time.Second)),
	}

	data, err := json.Marshal(entry)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"alias": "flaky",
		"snooze": {"kind": "until_time", "until": 1789603600},
		"last_state": "blocked",
		"state_since": 1789600000,
		"pinned_at": 1789600001,
		"settled_at": 1789600002,
		"acknowledged_at": 1789600003,
		"last_visited_at": 1789600004,
		"revived_at": 1789600005,
		"revived_prs": ["https://github.com/acme/app/pull/1"],
		"pr_health": "FAILING",
		"pr_woke_at": 1789600006
	}`, string(data))

	var back triage.Entry
	require.NoError(t, json.Unmarshal(data, &back))
	require.Equal(t, entry, back)
}

func TestEntryJSONReadsLegacyV2SnoozeFields(t *testing.T) {
	var timed triage.Entry
	require.NoError(t, json.Unmarshal([]byte(`{"wake_at": 1789603600}`), &timed))
	require.Equal(t, triage.SnoozeFor(now.Add(time.Hour)), timed.Snooze)

	var woken triage.Entry
	require.NoError(t, json.Unmarshal([]byte(`{"until_woken": true}`), &woken))
	require.Equal(t, triage.SnoozeForWoken(), woken.Snooze)
}

func TestEntryJSONLeavesOutWhatIsUnset(t *testing.T) {
	data, err := json.Marshal(triage.Entry{Snooze: triage.SnoozeForWoken()})
	require.NoError(t, err)
	require.JSONEq(t, `{"snooze": {"kind": "until_woken"}}`, string(data))

	data, err = json.Marshal(triage.Entry{Snooze: triage.Snooze{Kind: triage.SnoozeUntilPR, PRs: map[string]triage.PRBaseline{open.URL: {Ready: true}}}})
	require.NoError(t, err)
	require.JSONEq(t, `{"snooze": {"kind": "until_pr", "prs": {"https://github.com/acme/app/pull/2": {"ready": true}}}}`, string(data))

	data, err = json.Marshal(triage.Entry{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(data))
}

func TestEntryJSONRejectsAMalformedEntry(t *testing.T) {
	var entry triage.Entry

	err := json.Unmarshal([]byte(`{"wake_at": "soon"}`), &entry)

	require.ErrorContains(t, err, `reading "soon" as Unix seconds`)
}
