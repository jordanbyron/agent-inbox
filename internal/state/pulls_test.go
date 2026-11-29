package state_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestMergePullRequests(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	pr := func(n int, source state.Source) state.PullRequest {
		return state.PullRequest{URL: "https://github.com/o/r/pull/" + strconv.Itoa(n), Number: n, Source: source}
	}
	known := func(p state.PullRequest, st state.PRState, h triage.Health) state.PullRequest {
		p.State, p.Health, p.Title = st, h, "t"
		return p
	}
	resolved := func(p state.PullRequest, at time.Time) state.PullRequest {
		p.State, p.ResolvedAt = state.PRStateMerged, unixtime.At(at)
		return p
	}
	tests := []struct {
		name       string
		remembered []state.PullRequest
		found      []state.PullRequest
		want       []state.PullRequest
	}{
		{
			name:  "into nothing remembered, de-duplicated in order",
			found: []state.PullRequest{pr(2, state.SourceBranch), pr(1, state.SourceCapture), pr(2, state.SourceBranch)},
			want:  []state.PullRequest{pr(2, state.SourceBranch), pr(1, state.SourceCapture)},
		},
		{
			name:       "new ones go after the remembered ones",
			remembered: []state.PullRequest{pr(3, state.SourceCapture)},
			found:      []state.PullRequest{pr(1, state.SourceBranch), pr(3, state.SourceCapture)},
			want:       []state.PullRequest{pr(3, state.SourceCapture), pr(1, state.SourceBranch)},
		},
		{
			name:       "linked wins over how it was found before",
			remembered: []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthFailing)},
			found:      []state.PullRequest{pr(1, state.SourceLinked)},
			want:       []state.PullRequest{known(pr(1, state.SourceLinked), state.PRStateOpen, triage.HealthFailing)},
		},
		{
			name:       "a capture does not demote a linked one",
			remembered: []state.PullRequest{pr(1, state.SourceLinked)},
			found:      []state.PullRequest{pr(1, state.SourceCapture)},
			want:       []state.PullRequest{pr(1, state.SourceLinked)},
		},
		{
			name:       "a branch outranks a capture",
			remembered: []state.PullRequest{pr(1, state.SourceCapture)},
			found:      []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthClean)},
			want:       []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthClean)},
		},
		{
			name:       "what gh newly said replaces what was remembered",
			remembered: []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthClean)},
			found:      []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthConflicting)},
			want:       []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateOpen, triage.HealthConflicting)},
		},
		{
			name:       "a bare link found again keeps what gh said",
			remembered: []state.PullRequest{known(pr(1, state.SourceCapture), state.PRStateOpen, triage.HealthFailing)},
			found:      []state.PullRequest{pr(1, state.SourceCapture)},
			want:       []state.PullRequest{known(pr(1, state.SourceCapture), state.PRStateOpen, triage.HealthFailing)},
		},
		{
			name:       "an existing entry keeps its resolved-at",
			remembered: []state.PullRequest{resolved(pr(1, state.SourceBranch), now.Add(-time.Hour))},
			found:      []state.PullRequest{resolved(pr(1, state.SourceBranch), now)},
			want:       []state.PullRequest{resolved(pr(1, state.SourceBranch), now.Add(-time.Hour))},
		},
		{
			name:       "an entry without one takes the found one's",
			remembered: []state.PullRequest{known(pr(1, state.SourceBranch), state.PRStateMerged, triage.HealthUnknown)},
			found:      []state.PullRequest{resolved(pr(1, state.SourceBranch), now)},
			want:       []state.PullRequest{resolved(pr(1, state.SourceBranch), now)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &state.State{PullRequests: map[string][]state.PullRequest{"a1": tt.remembered}}
			st.MergePullRequests("a1", tt.found)
			require.Equal(t, tt.want, st.PullRequests["a1"])
		})
	}
}

func TestEffectivePullRequests(t *testing.T) {
	branch := state.PullRequest{URL: "https://github.com/o/r/pull/856", Source: state.SourceBranch}
	capture := state.PullRequest{URL: "https://github.com/o/r/pull/866", Source: state.SourceCapture}
	linked := state.PullRequest{URL: "https://github.com/o/r/pull/1", Source: state.SourceLinked}
	tests := []struct {
		name string
		prs  []state.PullRequest
		want []state.PullRequest
	}{
		{name: "none", prs: nil, want: nil},
		{name: "all of them without a link", prs: []state.PullRequest{branch, capture}, want: []state.PullRequest{branch, capture}},
		{name: "a link overrides the rest", prs: []state.PullRequest{branch, linked, capture}, want: []state.PullRequest{linked}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &state.State{PullRequests: map[string][]state.PullRequest{"a1": tt.prs}}
			require.Equal(t, tt.want, st.EffectivePullRequests("a1"))
		})
	}
}

func TestFamilyPullRequests(t *testing.T) {
	rootBranch := state.PullRequest{URL: "https://github.com/o/r/pull/1", Number: 1, State: state.PRStateOpen, Health: triage.HealthClean, Source: state.SourceBranch}
	rootLinked := state.PullRequest{URL: "https://github.com/o/r/pull/2", Number: 2, State: state.PRStateMerged, ResolvedAt: unixtime.At(began), Source: state.SourceLinked}
	childCapture := state.PullRequest{URL: "https://github.com/o/r/pull/3", Number: 3, Source: state.SourceCapture}
	adoptedCapture := state.PullRequest{URL: "https://github.com/o/r/pull/4", Number: 4, Source: state.SourceCapture}

	st := &state.State{
		Records: map[string]state.Record{
			"root":  {Name: "root", Began: unixtime.At(began)},
			"child": {Name: "child", Parent: "root", Began: unixtime.At(began.Add(time.Minute))},
		},
		PullRequests: map[string][]state.PullRequest{
			"root":      {rootBranch, rootLinked},
			"child":     {childCapture},
			"block:sub": {adoptedCapture},
		},
		Adopted: map[string]string{"block:sub": "root"},
	}

	require.Equal(t, []triage.PullRequest{
		rootLinked.Triage(),
		childCapture.Triage(),
	}, st.FamilyPullRequests("child"), "an adopted agent's pull requests are only its mentions")
}

func TestStateMergePullRequests(t *testing.T) {
	st := &state.State{}
	pr1 := state.PullRequest{URL: "https://github.com/o/r/pull/1", Number: 1, Source: state.SourceCapture}
	pr2 := state.PullRequest{URL: "https://github.com/o/r/pull/1", Number: 1, State: state.PRStateOpen, Source: state.SourceBranch}

	st.MergePullRequests("a1", nil)
	require.NotContains(t, st.PullRequests, "a1")

	st.MergePullRequests("a1", []state.PullRequest{pr1})
	require.Equal(t, []state.PullRequest{pr1}, st.PullRequests["a1"])

	st.MergePullRequests("a1", []state.PullRequest{pr2})
	require.Equal(t, []state.PullRequest{pr2}, st.PullRequests["a1"])
}

func TestLinkAndLinkedPullRequest(t *testing.T) {
	branch := state.PullRequest{
		URL: "https://github.com/o/r/pull/1", Number: 1,
		State: state.PRStateOpen, Health: triage.HealthFailing, Source: state.SourceBranch,
	}
	link7 := state.PullRequest{URL: "https://github.com/o/r/pull/7", Number: 7}
	link8 := state.PullRequest{URL: "https://github.com/o/r/pull/8", Number: 8}

	st := &state.State{
		PullRequests: map[string][]state.PullRequest{"a1": {branch}},
	}

	_, ok := st.LinkedPullRequest("a1")
	require.False(t, ok)

	// Linking sets SourceLinked and keeps other PRs.
	st.LinkPullRequest("a1", link7)
	got, ok := st.LinkedPullRequest("a1")
	require.True(t, ok)
	wantLink7 := link7
	wantLink7.Source = state.SourceLinked
	require.Equal(t, wantLink7, got)
	require.Equal(t, []state.PullRequest{branch, wantLink7}, st.PullRequests["a1"])

	// Linking another replaces the previous linked PR.
	st.LinkPullRequest("a1", link8)
	got, ok = st.LinkedPullRequest("a1")
	require.True(t, ok)
	wantLink8 := link8
	wantLink8.Source = state.SourceLinked
	require.Equal(t, wantLink8, got)
	require.Equal(t, []state.PullRequest{branch, wantLink8}, st.PullRequests["a1"])

	// Linking an already-remembered branch PR preserves its gh fields.
	st.LinkPullRequest("a1", state.PullRequest{URL: branch.URL, Number: 1})
	got, ok = st.LinkedPullRequest("a1")
	require.True(t, ok)
	upgraded := branch
	upgraded.Source = state.SourceLinked
	require.Equal(t, upgraded, got)
	require.Equal(t, []state.PullRequest{upgraded}, st.PullRequests["a1"])

	// Clearing removes the linked PR and deletes the map key when empty.
	st.LinkPullRequest("a1", state.PullRequest{})
	_, ok = st.LinkedPullRequest("a1")
	require.False(t, ok)
	require.NotContains(t, st.PullRequests, "a1")
}
