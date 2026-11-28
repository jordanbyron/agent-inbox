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

// MergePullRequests adds what was just found for one agent to what it
// remembers, new ones last. One found again keeps its resolved-at, and
// linked outranks branch, which outranks capture, as its source.
func MergePullRequests(remembered, found []PullRequest) []PullRequest {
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

// EffectivePullRequests returns the pull requests that speak for an agent:
// the linked ones if it has any, or else all of them.
func EffectivePullRequests(prs []PullRequest) []PullRequest {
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

// EffectivePullRequests returns the pull requests that speak for key.
func (s *State) EffectivePullRequests(key string) []PullRequest {
	return EffectivePullRequests(s.PullRequests[key])
}

// FamilyPullRequests returns the effective pull requests of every member of
// key's family as triage pull requests.
func (s *State) FamilyPullRequests(key string) []triage.PullRequest {
	var prs []triage.PullRequest
	for _, member := range s.Family(key) {
		for _, pr := range s.EffectivePullRequests(member) {
			prs = append(prs, pr.Triage())
		}
	}
	return prs
}

// MergePullRequests merges found into key's remembered pull requests and
// deletes the map entry if none remain.
func (s *State) MergePullRequests(key string, found []PullRequest) {
	merged := MergePullRequests(s.PullRequests[key], found)
	if len(merged) == 0 {
		delete(s.PullRequests, key)
		return
	}
	if s.PullRequests == nil {
		s.PullRequests = map[string][]PullRequest{}
	}
	s.PullRequests[key] = merged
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
	merged := MergePullRequests(unlinked, linked)
	if len(merged) == 0 {
		delete(s.PullRequests, key)
		return
	}
	if s.PullRequests == nil {
		s.PullRequests = map[string][]PullRequest{}
	}
	s.PullRequests[key] = merged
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
