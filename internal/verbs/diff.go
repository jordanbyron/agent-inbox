package verbs

import (
	"cmp"
	"context"
	"fmt"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
)

// The scopes rexdiff takes with -scope.
const (
	ScopeUncommitted = "uncommitted"
	ScopeBranch      = "branch"
)

// rexdiff's own toggle leaves the agent this much of the width.
const diffWidth = 0.55

// Diff is the rexdiff a Diff call showed.
type Diff struct {
	Scope string
	// Base is "" when rexdiff picks the base itself.
	Base string
	// Existing is a rexdiff that was already beside the agent.
	Existing bool
}

// Diff shows a rexdiff on the right of the target's block, opening one
// against its pull request's base unless the last one opened is still there.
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
	if open, ok := all.byBlock[st.Diffs[target.key]]; ok {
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
	var d Diff
	if d.Scope, err = in.diffScope(ctx, dir); err != nil {
		return a, Diff{}, err
	}
	d.Base = in.stackedBase(ctx, dir, prs)
	command := []string{cmp.Or(in.Rexdiff, "rexdiff"), "-agent", agent.BlockID, "-scope", d.Scope}
	if d.Base != "" {
		command = append(command, "-base", d.Base)
	}
	block, err := in.Rex.OpenBeside(ctx, rex.BesideOptions{
		SessionID:     agent.SessionID,
		BlockID:       agent.BlockID,
		Command:       append(command, dir),
		Dir:           dir,
		WidthFraction: diffWidth,
	})
	if err != nil {
		return a, Diff{}, fmt.Errorf("opening rexdiff beside %s: %w", a.Name, err)
	}
	if err := in.Store.Update(func(st *state.State) error {
		st.Diffs[target.key] = block
		return nil
	}); err != nil {
		return a, d, err
	}
	return a, d, in.Rex.Show(ctx, agent.SessionID, block)
}

// rexdiff's last-turn scope only knows a turn it watched start, so a
// rexdiff opened after the turn has nothing to show there.
func (in *Inbox) diffScope(ctx context.Context, dir string) (string, error) {
	changes, err := in.Git.Run(ctx, dir, "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("reading the git status of %s: %w", dir, err)
	}
	if changes != "" {
		return ScopeUncommitted, nil
	}
	return ScopeBranch, nil
}

// Passing -base locks rexdiff's base picker, so the default base is left
// out. Worktrees branch from origin, whose copy of a base is the fresher.
func (in *Inbox) stackedBase(ctx context.Context, dir string, prs []state.PullRequest) string {
	branch, err := in.Git.Run(ctx, dir, "branch", "--show-current")
	if err != nil || branch == "" {
		return ""
	}
	defaultBase, _ := in.Git.Run(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	for _, pr := range prs {
		if pr.HeadRef != branch || pr.BaseRef == "" || (pr.State != state.PRStateOpen && pr.State != state.PRStateDraft) {
			continue
		}
		for _, ref := range []string{"origin/" + pr.BaseRef, pr.BaseRef} {
			if _, err := in.Git.Run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
				continue
			}
			if ref == defaultBase {
				return ""
			}
			return ref
		}
	}
	return ""
}
