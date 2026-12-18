package state

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

var sourceRank = map[Source]int{
	SourceCapture: 1,
	SourceBranch:  2,
	SourceLinked:  3,
}

// mergePullRequests adds what was just found for one agent to what it
// remembers, new ones last. One found again keeps its resolved-at and the
// higher-ranked source.
func mergePullRequests(remembered, found []PullRequest) []PullRequest {
	merged := make([]PullRequest, 0, len(remembered)+len(found))
	index := map[string]int{}
	for _, pr := range slices.Concat(remembered, found) {
		i, ok := index[pr.URL]
		if !ok {
			index[pr.URL] = len(merged)
			merged = append(merged, pr)
			continue
		}
		merged[i] = combinePullRequest(merged[i], pr)
	}
	return merged
}

func combinePullRequest(old, found PullRequest) PullRequest {
	pr := old
	if found.State != PRStateUnknown {
		pr = found
		pr.extra = old.extra
		pr.ResolvedAt = old.ResolvedAt
		if pr.ResolvedAt.IsZero() {
			pr.ResolvedAt = found.ResolvedAt
		}
	}
	pr.Source = old.Source
	if sourceRank[found.Source] > sourceRank[old.Source] {
		pr.Source = found.Source
	}
	return pr
}

// EffectivePullRequests returns key's linked pull requests if it has any,
// or else all of them.
func (s *State) EffectivePullRequests(key string) []PullRequest {
	prs := s.PullRequests[key]
	var linked []PullRequest
	for _, pr := range prs {
		if pr.Source == SourceLinked {
			linked = append(linked, pr)
		}
	}
	if linked != nil {
		return linked
	}
	return prs
}

// FamilyPullRequests returns the effective pull requests of every launched
// member of key's family as triage pull requests. An adopted agent only
// mentions the pull requests it names.
func (s *State) FamilyPullRequests(key string) []triage.PullRequest {
	var prs []triage.PullRequest
	for _, member := range s.Family(key) {
		if _, launched := s.Records[member]; !launched {
			continue
		}
		prs = append(prs, TriagePullRequests(s.EffectivePullRequests(member))...)
	}
	return prs
}

// WatchablePullRequests returns the pull requests an until-pr snooze on key's
// family watches, deduplicated by URL. A launched family watches its launched
// members' effective pull requests, and a found agent only its own.
func (s *State) WatchablePullRequests(key string) []PullRequest {
	root := s.Root(key)
	_, rootLaunched := s.Records[root]
	var prs []PullRequest
	seen := map[string]bool{}
	add := func(member string) {
		for _, pr := range s.EffectivePullRequests(member) {
			if !seen[pr.URL] {
				seen[pr.URL] = true
				prs = append(prs, pr)
			}
		}
	}
	if !rootLaunched {
		add(root)
		return prs
	}
	for _, member := range s.Family(root) {
		if _, launched := s.Records[member]; launched {
			add(member)
		}
	}
	return prs
}

// WatchableOpenPRs returns the known-open pull requests an until-pr snooze
// on key's family can watch.
func (s *State) WatchableOpenPRs(key string) []PullRequest {
	var open []PullRequest
	for _, pr := range s.WatchablePullRequests(key) {
		if pr.Open() {
			open = append(open, pr)
		}
	}
	return open
}

// MergePullRequests merges found into key's remembered pull requests.
func (s *State) MergePullRequests(key string, found []PullRequest) {
	s.setPullRequests(key, mergePullRequests(s.PullRequests[key], found))
}

// LinkPullRequest replaces any hand-linked pull request for key with pr, or
// removes it when pr.URL is empty.
func (s *State) LinkPullRequest(key string, pr PullRequest) {
	unlinked := slices.DeleteFunc(slices.Clone(s.PullRequests[key]), func(p PullRequest) bool {
		return p.Source == SourceLinked
	})
	var linked []PullRequest
	if pr.URL != "" {
		pr.Source = SourceLinked
		linked = []PullRequest{pr}
	}
	s.setPullRequests(key, mergePullRequests(unlinked, linked))
}

func (s *State) setPullRequests(key string, prs []PullRequest) {
	if len(prs) == 0 {
		delete(s.PullRequests, key)
		return
	}
	if s.PullRequests == nil {
		s.PullRequests = map[string][]PullRequest{}
	}
	s.PullRequests[key] = prs
}

// LinkedPullRequest returns the hand-linked pull request for key, if any.
func (s *State) LinkedPullRequest(key string) (PullRequest, bool) {
	for _, pr := range s.PullRequests[key] {
		if pr.Source == SourceLinked {
			return pr, true
		}
	}
	return PullRequest{}, false
}

// pullRequestLink matches a whole link to a GitHub pull request, allowing
// anything after the number, such as /files or #discussion.
var pullRequestLink = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9_.-]+)/pull/(\d+)(?:[/?#]\S*)?$`)

// ParsePullRequestLink splits a link to a GitHub pull request into its owner,
// repository and number.
func ParsePullRequestLink(link string) (owner, repo, number string, ok bool) {
	m := pullRequestLink.FindStringSubmatch(link)
	if m == nil {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// GitHubPullRequest is pull request number in owner/repo, at its canonical
// URL. It reports false unless number is a positive integer.
func GitHubPullRequest(owner, repo, number string, source Source) (PullRequest, bool) {
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 {
		return PullRequest{}, false
	}
	return PullRequest{
		URL:    fmt.Sprintf("https://github.com/%s/%s/pull/%d", owner, repo, n),
		Number: n,
		Source: source,
	}, true
}
