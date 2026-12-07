package verbs

import (
	"context"
	"fmt"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

// PullRequests returns the pull requests its inbox row shows for the
// target, and an error when it has none.
func (in *Inbox) PullRequests(ctx context.Context, t Target) (Agent, []state.PullRequest, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, nil, err
	}
	a := describe(st, target)
	prs := st.EffectivePullRequests(target.key)
	if len(prs) == 0 {
		return a, nil, fmt.Errorf("%s has no pull request: link one with agent-inbox link", a.Name)
	}
	return a, prs, nil
}

// OpenAgentPullRequest opens the target's pull request at url, or its only
// one when url is empty; with several, an empty url is an error.
func (in *Inbox) OpenAgentPullRequest(ctx context.Context, t Target, url string) (state.PullRequest, error) {
	a, prs, err := in.PullRequests(ctx, t)
	if err != nil {
		return state.PullRequest{}, err
	}
	pr, err := choosePullRequest(a, prs, url)
	if err != nil {
		return state.PullRequest{}, err
	}
	return pr, in.OpenPullRequest(ctx, pr.URL)
}

func choosePullRequest(a Agent, prs []state.PullRequest, url string) (state.PullRequest, error) {
	if url == "" {
		if len(prs) == 1 {
			return prs[0], nil
		}
		urls := make([]string, len(prs))
		for i, pr := range prs {
			urls[i] = pr.URL
		}
		return state.PullRequest{}, fmt.Errorf("%s has %d pull requests, so name one: %s", a.Name, len(prs), strings.Join(urls, ", "))
	}
	for _, pr := range prs {
		if pr.URL == url {
			return pr, nil
		}
	}
	return state.PullRequest{}, fmt.Errorf("%s is not a pull request of %s", url, a.Name)
}
