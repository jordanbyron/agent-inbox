package verbs_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
)

func TestOpenAgentPullRequest(t *testing.T) {
	first := state.PullRequest{URL: "https://github.com/o/r/pull/1", Number: 1, Source: state.SourceBranch}
	second := state.PullRequest{URL: "https://github.com/o/r/pull/2", Number: 2, Source: state.SourceCapture}
	cases := []struct {
		name    string
		prs     []state.PullRequest
		url     string
		opened  string
		problem string
	}{
		{name: "none", problem: "has no pull request"},
		{name: "the only one", prs: []state.PullRequest{first}, opened: first.URL},
		{name: "several, unnamed", prs: []state.PullRequest{first, second}, problem: "has 2 pull requests"},
		{name: "several, named", prs: []state.PullRequest{first, second}, url: second.URL, opened: second.URL},
		{name: "not its own", prs: []state.PullRequest{first}, url: second.URL, problem: "is not a pull request of"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.launch(t, "a1", state.Record{}, true)
			require.NoError(t, w.store.Update(func(st *state.State) error {
				st.PullRequests["a1"] = c.prs
				return nil
			}))

			pr, err := w.inbox.OpenAgentPullRequest(t.Context(), verbs.Target{Key: "a1"}, c.url)

			if c.problem != "" {
				require.ErrorContains(t, err, c.problem)
				require.Empty(t, w.system.ran)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.opened, pr.URL)
			require.Len(t, w.system.ran, 1)
			require.Equal(t, c.opened, w.system.ran[0][len(w.system.ran[0])-1])
		})
	}
}

func TestPullRequestsAreTheLinkedOnesWhenThereAreAny(t *testing.T) {
	w := newWorld(t)
	w.launch(t, "a1", state.Record{}, true)
	linked := state.PullRequest{URL: "https://github.com/o/r/pull/9", Number: 9, Source: state.SourceLinked}
	require.NoError(t, w.store.Update(func(st *state.State) error {
		st.PullRequests["a1"] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/1", Number: 1, Source: state.SourceBranch},
			linked,
		}
		return nil
	}))

	_, prs, err := w.inbox.PullRequests(t.Context(), verbs.Target{Key: "a1"})

	require.NoError(t, err)
	require.Equal(t, []state.PullRequest{linked}, prs)
}
