package snapshot

import (
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Pile is the rows of one pile of a section.
type Pile struct {
	Name triage.Pile
	Rows []Row
}

// Piles splits the section's rows into piles in triage.Piles order, a
// family whole, each pile keeping the section's order. A pile with no rows
// is left out.
func (s Section) Piles() []Pile {
	byPile := map[triage.Pile][]Row{}
	for _, f := range familiesOf(s.Rows) {
		pile := f.triage().Pile()
		byPile[pile] = append(byPile[pile], f.members...)
	}
	var piles []Pile
	for _, name := range triage.Piles {
		if rows := byPile[name]; len(rows) > 0 {
			piles = append(piles, Pile{Name: name, Rows: rows})
		}
	}
	return piles
}

func (f family) triage() triage.Family {
	t := triage.Family{Root: f.root().triage()}
	for _, m := range f.members[1:] {
		t.Children = append(t.Children, m.triage())
	}
	return t
}

// triage gives the rules only the headline, the pull request the row
// shows, so its pile can't disagree with its badge.
func (r Row) triage() triage.Row {
	var prs []triage.PullRequest
	if pr, ok := r.Headline(); ok {
		prs = []triage.PullRequest{pr.Triage()}
	}
	return triage.Row{Agent: triage.Agent{
		Status:        r.Status,
		HasBlock:      r.RexBlock != "",
		WaitingOnWork: r.WaitingOnWork,
		Began:         r.Began.Time,
		PullRequests:  prs,
	}}
}
