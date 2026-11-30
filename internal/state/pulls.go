package state

import (
	"slices"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

var sourceRank = map[Source]int{
	SourceCapture: 1,
	SourceBranch:  2,
	SourceLinked:  3,
}

// mergePullRequests adds what was just found for one agent to what it
// remembers, new ones last. One found again keeps its resolved-at, and
// linked outranks branch, which outranks capture, as its source.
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

// Reviewable returns the open pull requests whose head branch is known,
// which a rexdiff can show the layer of.
func Reviewable(prs []PullRequest) []PullRequest {
	var out []PullRequest
	for _, pr := range prs {
		if pr.HeadRef != "" && (pr.State == PRStateOpen || pr.State == PRStateDraft) {
			out = append(out, pr)
		}
	}
	return out
}

// EffectivePullRequests returns the pull requests that speak for key: the
// linked ones if it has any, or else all of them.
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
		for _, pr := range s.EffectivePullRequests(member) {
			prs = append(prs, pr.Triage())
		}
	}
	return prs
}

// WatchablePullRequests returns the pull requests an until-pr snooze on key's
// family watches: every launched member's effective pull requests for a
// launched family, or the root's own effective pull requests for a found
// agent, deduplicated by URL.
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

// MergePullRequests merges found into key's remembered pull requests and
// deletes the map entry if none remain.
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
