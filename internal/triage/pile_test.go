package triage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

func openPR(edit func(*triage.PullRequest)) triage.PullRequest {
	pr := triage.PullRequest{URL: "https://github.com/acme/app/pull/8", Known: true, Open: true, Health: triage.HealthClean}
	if edit != nil {
		edit(&pr)
	}
	return pr
}

func TestPile(t *testing.T) {
	done := func(prs ...triage.PullRequest) triage.Agent {
		return triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: prs}
	}
	cases := []struct {
		name  string
		agent triage.Agent
		want  triage.Pile
	}{
		{
			name:  "an agent at work is working, whatever its pull request says",
			agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true, PullRequests: []triage.PullRequest{merged}},
			want:  triage.PileWorking,
		},
		{
			name:  "an agent waiting on its own work is working",
			agent: triage.Agent{Status: triage.StatusWorking, HasBlock: true, WaitingOnWork: true},
			want:  triage.PileWorking,
		},
		{
			name:  "an agent yet to report is working",
			agent: triage.Agent{Status: triage.StatusStarting, HasBlock: true},
			want:  triage.PileWorking,
		},
		{
			name:  "a blocked agent whose tab was seen is asking",
			agent: triage.Agent{Status: triage.StatusBlocked, HasBlock: true, PullRequests: []triage.PullRequest{openPR(nil)}},
			want:  triage.PileAsking,
		},
		{
			name:  "an agent in error whose tab was seen is asking",
			agent: triage.Agent{Status: triage.StatusError, HasBlock: true},
			want:  triage.PileAsking,
		},
		{
			name:  "a finished agent with no pull request has none",
			agent: done(),
			want:  triage.PileNoPR,
		},
		{
			name:  "an idle agent with no pull request has none",
			agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true},
			want:  triage.PileNoPR,
		},
		{
			name:  "a pull request resolved before the agent began is only a mention",
			agent: done(old),
			want:  triage.PileNoPR,
		},
		{
			name:  "a link gh has not described yet waits in review",
			agent: done(unknown),
			want:  triage.PileInReview,
		},
		{
			name:  "a merged pull request is resolved",
			agent: done(merged),
			want:  triage.PileResolved,
		},
		{
			name:  "a pull request gh called merged with no date is resolved",
			agent: done(mergedUndated),
			want:  triage.PileResolved,
		},
		{
			name:  "a ready pull request is ready",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Ready = true })),
			want:  triage.PileReady,
		},
		{
			name:  "an open pull request not yet ready is in review",
			agent: done(openPR(nil)),
			want:  triage.PileInReview,
		},
		{
			name:  "an open pull request gh gave no health is in review",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Health = triage.HealthUnknown })),
			want:  triage.PileInReview,
		},
		{
			name:  "a draft is a draft",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Draft = true })),
			want:  triage.PileDraft,
		},
		{
			name:  "failing checks are to fix",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Health = triage.HealthFailing })),
			want:  triage.PileFix,
		},
		{
			name:  "changes requested are to fix",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Health = triage.HealthChangesRequested })),
			want:  triage.PileFix,
		},
		{
			name:  "a conflict is to fix",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Health = triage.HealthConflicting })),
			want:  triage.PileFix,
		},
		{
			name:  "a failing draft is to fix before it is a draft",
			agent: done(openPR(func(pr *triage.PullRequest) { pr.Draft, pr.Health = true, triage.HealthFailing })),
			want:  triage.PileFix,
		},
		{
			name:  "the headline decides between several pull requests",
			agent: done(merged, openPR(func(pr *triage.PullRequest) { pr.Ready = true })),
			want:  triage.PileReady,
		},
		{
			name:  "an open pull request heads one merged earlier in the same run",
			agent: done(merged, openPR(nil)),
			want:  triage.PileInReview,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, triage.Row{Agent: tc.agent}.Pile())
		})
	}
}

func TestFamilyPile(t *testing.T) {
	ready := openPR(func(pr *triage.PullRequest) { pr.Ready = true })
	child := func(status triage.Status, prs ...triage.PullRequest) triage.Row {
		return triage.Row{Agent: triage.Agent{Status: status, HasBlock: true, Began: began.Add(time.Hour), PullRequests: prs}}
	}
	cases := []struct {
		name   string
		family triage.Family
		want   triage.Pile
	}{
		{
			name:   "a lone root is piled as itself",
			family: triage.Family{Root: triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{ready}}}},
			want:   triage.PileReady,
		},
		{
			name: "a pull request a child opened piles the family",
			family: triage.Family{
				Root:     triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began}},
				Children: []triage.Row{child(triage.StatusDone, ready)},
			},
			want: triage.PileReady,
		},
		{
			name: "the root's status decides, not a child's",
			family: triage.Family{
				Root:     triage.Row{Agent: triage.Agent{Status: triage.StatusIdle, HasBlock: true, Began: began, PullRequests: []triage.PullRequest{merged}}},
				Children: []triage.Row{child(triage.StatusWorking)},
			},
			want: triage.PileResolved,
		},
		{
			name: "a child with no start time adds no pull request",
			family: triage.Family{
				Root:     triage.Row{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true, Began: began}},
				Children: []triage.Row{{Agent: triage.Agent{Status: triage.StatusDone, HasBlock: true, PullRequests: []triage.PullRequest{ready}}}},
			},
			want: triage.PileNoPR,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.family.Pile())
		})
	}
}
