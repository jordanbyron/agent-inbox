package triage

// Pile is the part of the Active section a row is listed in, named for what
// you owe it next.
type Pile string

// The piles, in the order the list draws them: what takes least to clear
// comes first, and what waits on someone else comes last.
const (
	PileResolved Pile = "resolved"
	PileReady    Pile = "ready"
	PileAsking   Pile = "asking"
	PileFix      Pile = "fix"
	PileDraft    Pile = "draft"
	PileNoPR     Pile = "no_pr"
	PileInReview Pile = "in_review"
	PileWorking  Pile = "working"
)

// Piles lists every pile in the order the list draws them.
var Piles = []Pile{
	PileResolved, PileReady, PileAsking, PileFix, PileDraft, PileNoPR, PileInReview, PileWorking,
}

// Pile says which pile of the Active section the row goes in.
func (r Row) Pile() Pile {
	switch {
	case r.Agent.Status == StatusWorking, r.Agent.Status == StatusStarting:
		return PileWorking
	case r.Agent.NeedsYou():
		return PileAsking
	}
	pr, ok := r.Agent.Headline()
	switch {
	case !ok, pr.ResolvedBefore(r.Agent.Began):
		return PileNoPR
	// A link gh hasn't described yet is most likely a pull request just
	// opened, and gh missing leaves every link like this.
	case !pr.Known:
		return PileInReview
	case !pr.Open:
		return PileResolved
	case pr.NeedsYou(), pr.Health == HealthConflicting:
		return PileFix
	case pr.Draft:
		return PileDraft
	case pr.Ready:
		return PileReady
	default:
		return PileInReview
	}
}

// Pile is where the family is piled: by the root's status, and by the
// headline of every pull request the family owns, so a pull request a
// child opened counts.
func (f Family) Pile() Pile {
	root := f.Root
	root.Agent.PullRequests = f.pullRequests()
	return root.Pile()
}
