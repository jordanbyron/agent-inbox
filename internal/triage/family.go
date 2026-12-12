package triage

import (
	"slices"
	"time"
)

// Family is a root row paired with every row it started, however deep.
type Family struct {
	Root     Row
	Children []Row
}

// Section is where the family is listed. Snoozed, pinned and settled are
// the root's to decide; otherwise the most urgent member's section wins,
// and Active, which has something to look at, is more urgent than Working.
// A child counts only with its tab open, and only with the pull requests
// the family owns.
func (f Family) Section(now time.Time, foldWorking bool) Section {
	root := f.Root.Section(now, foldWorking)
	switch root {
	case SectionSnoozed, SectionPinned, SectionSettled, SectionNeedsYou:
		return root
	}
	best := root
	for _, c := range f.Children {
		if !c.Agent.HasBlock {
			continue
		}
		c.Agent.PullRequests = c.familyPullRequests()
		switch c.Section(now, foldWorking) {
		case SectionNeedsYou:
			return SectionNeedsYou
		case SectionActive:
			best = SectionActive
		}
	}
	return best
}

// ShouldAutoSettle reports whether the family's tabs should be closed
// because its work has landed. shown is whether a Rex app is showing any
// member's tab.
func (f Family) ShouldAutoSettle(now time.Time, shown bool) bool {
	return f.rolledUp().ShouldAutoSettle(now, shown)
}

// rolledUp is the family as auto-settle sees it: at work while any live
// child is at work or still starting, in error while any such child is,
// owning the root's pull requests and its children's family ones, dated
// from the root, revived when any member was, and holding for every pull
// request any revive remembered.
func (f Family) rolledUp() Row {
	agent := f.Root.Agent
	agent.PullRequests = f.pullRequests()
	entry := f.Root.Entry
	entry.RevivedPRs = slices.Clone(f.Root.Entry.RevivedPRs)
	for _, c := range f.Children {
		switch {
		case !c.Agent.HasBlock:
		case c.Agent.Status == StatusWorking, c.Agent.Status == StatusStarting:
			agent.Status = StatusWorking
		case c.Agent.Status == StatusError && agent.Status != StatusWorking:
			agent.Status = StatusError
		}
		if c.Entry.RevivedAt.After(entry.RevivedAt.Time) {
			entry.RevivedAt = c.Entry.RevivedAt
		}
		entry.RevivedPRs = append(entry.RevivedPRs, c.Entry.RevivedPRs...)
	}
	return Row{Agent: agent, Entry: entry}
}

func (f Family) pullRequests() []PullRequest {
	prs := slices.Clone(f.Root.Agent.PullRequests)
	for _, c := range f.Children {
		for _, pr := range c.familyPullRequests() {
			if !slices.ContainsFunc(prs, func(own PullRequest) bool { return own.URL == pr.URL }) {
				prs = append(prs, pr)
			}
		}
	}
	return prs
}

// familyPullRequests are the child's pull requests its family owns: not
// those resolved before it began, which it only mentioned, and none at all
// for a child with no start time, a found agent that can't be known to own
// any.
func (r Row) familyPullRequests() []PullRequest {
	if r.Agent.Began.IsZero() {
		return nil
	}
	var owned []PullRequest
	for _, pr := range r.Agent.PullRequests {
		if !pr.ResolvedBefore(r.Agent.Began) {
			owned = append(owned, pr)
		}
	}
	return owned
}
