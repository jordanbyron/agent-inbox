package verbs

import (
	"cmp"
	"context"
	"fmt"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// The scopes rexdiff takes with -scope.
const (
	ScopeLastTurn    = "last-turn"
	ScopeUncommitted = "uncommitted"
	ScopeBranch      = "branch"
)

// rexdiff's own toggle opens at this width.
const diffWidth = 0.45

// Diff is the rexdiff a Diff call showed.
type Diff struct {
	Scope string
	// Base is "" when rexdiff picks the base itself.
	Base string
	// Existing is a rexdiff that was already beside the agent.
	Existing bool
}

// Diff shows a rexdiff on the right of the target's block, opening one
// against its open pull request's base unless one is there already.
func (in *Inbox) Diff(ctx context.Context, t Target) (Agent, Diff, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, Diff{}, err
	}
	a := describe(st, target)
	all, err := in.places(ctx)
	if err != nil {
		return a, Diff{}, err
	}
	agent, ok := all.placeOf(target)
	if !ok {
		return a, Diff{}, fmt.Errorf("%s has no block to diff beside", a.Name)
	}
	if open, ok := all.diffIn(agent.Tab); ok {
		return a, Diff{Existing: true}, in.Rex.Show(ctx, open.SessionID, open.BlockID)
	}
	snap, err := in.snapshot()
	if err != nil {
		return a, Diff{}, err
	}
	row, _ := snap.Find(target.key)
	dir := cmp.Or(target.record.Dir, row.Dir)
	if dir == "" {
		return a, Diff{}, fmt.Errorf("%s has no directory to diff", a.Name)
	}
	prs := row.PullRequests
	if prs == nil {
		prs = st.EffectivePullRequests(target.key)
	}
	d := Diff{Base: in.knownBase(ctx, dir, prs)}
	if d.Scope, err = in.diffScope(ctx, dir, row.Status); err != nil {
		return a, Diff{}, err
	}
	command := []string{cmp.Or(in.Rexdiff, "rexdiff"), "-agent", agent.BlockID, "-scope", d.Scope}
	if d.Base != "" {
		command = append(command, "-base", d.Base)
	}
	block, err := in.Rex.OpenBeside(ctx, rex.BesideOptions{
		SessionID:     agent.SessionID,
		BlockID:       agent.BlockID,
		Label:         rex.DiffLabel,
		Command:       append(command, dir),
		Dir:           dir,
		WidthFraction: diffWidth,
	})
	if err != nil {
		return a, Diff{}, fmt.Errorf("opening rexdiff beside %s: %w", a.Name, err)
	}
	return a, d, in.Rex.Show(ctx, agent.SessionID, block)
}

func (p places) diffIn(tab rex.Tab) (rex.TabBlock, bool) {
	for _, b := range p.all {
		if b.Tab == tab && b.Label == rex.DiffLabel {
			return b, true
		}
	}
	return rex.TabBlock{}, false
}

func (in *Inbox) diffScope(ctx context.Context, dir string, status triage.Status) (string, error) {
	if status == triage.StatusIdle || status == triage.StatusDone {
		return ScopeLastTurn, nil
	}
	changes, err := in.Git.Run(ctx, dir, "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("reading the git status of %s: %w", dir, err)
	}
	if changes != "" {
		return ScopeUncommitted, nil
	}
	return ScopeBranch, nil
}

// A stacked pull request's base may exist only as origin's branch, and
// one git can't resolve at all can't be compared with.
func (in *Inbox) knownBase(ctx context.Context, dir string, prs []state.PullRequest) string {
	for _, pr := range prs {
		if pr.BaseRef == "" || (pr.State != state.PRStateOpen && pr.State != state.PRStateDraft) {
			continue
		}
		for _, ref := range []string{pr.BaseRef, "origin/" + pr.BaseRef} {
			if _, err := in.Git.Run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
				return ref
			}
		}
		return ""
	}
	return ""
}
