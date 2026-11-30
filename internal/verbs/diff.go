package verbs

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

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
	Base        string
	Dir         string
	PullRequest state.PullRequest
	// Existing is a rexdiff that was already beside the agent.
	Existing bool
}

// Diff shows a rexdiff beside the target's block. pick, a pull request's
// link or number, replaces the last rexdiff with that layer's worktree.
func (in *Inbox) Diff(ctx context.Context, t Target, pick string) (Agent, Diff, error) {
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
	open, hasOpen := all.byBlock[st.Diffs[target.key]]
	d := Diff{Dir: dir}
	if pick == "" {
		if hasOpen {
			return a, Diff{Existing: true}, in.Rex.Show(ctx, open.SessionID, open.BlockID)
		}
		d.PullRequest, d.Dir = in.checkedOutLayer(ctx, dir, state.Reviewable(prs))
	} else {
		pr, ok := pickPullRequest(state.Reviewable(prs), pick)
		if !ok {
			return a, Diff{}, fmt.Errorf("%s has no open pull request %s", a.Name, pick)
		}
		wt, ok := in.worktreeOf(ctx, dir, pr.HeadRef)
		if !ok {
			return a, Diff{}, fmt.Errorf("no worktree has %s checked out", pr.HeadRef)
		}
		d.PullRequest, d.Dir = pr, wt
	}
	if d.Scope, err = in.diffScope(ctx, d.Dir); err != nil {
		return a, Diff{}, err
	}
	d.Base = in.layerBase(ctx, d.Dir, d.PullRequest)
	if hasOpen {
		if err := in.Rex.CloseBlock(ctx, open.SessionID, open.BlockID); err != nil {
			return a, Diff{}, fmt.Errorf("closing the rexdiff beside %s: %w", a.Name, err)
		}
	}
	command := []string{cmp.Or(in.Rexdiff, "rexdiff"), "-agent", agent.BlockID, "-scope", d.Scope}
	if d.Base != "" {
		command = append(command, "-base", d.Base)
	}
	block, err := in.Rex.OpenBeside(ctx, rex.BesideOptions{
		SessionID:     agent.SessionID,
		BlockID:       agent.BlockID,
		Command:       append(command, d.Dir),
		Dir:           d.Dir,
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

func pickPullRequest(prs []state.PullRequest, pick string) (state.PullRequest, bool) {
	number, _ := strconv.Atoi(strings.TrimPrefix(pick, "#"))
	i := slices.IndexFunc(prs, func(pr state.PullRequest) bool {
		return pr.URL == pick || (number != 0 && pr.Number == number)
	})
	if i < 0 {
		return state.PullRequest{}, false
	}
	return prs[i], true
}

// A main agent whose sub-agents each opened a layer of a stack from their
// own worktrees has none of them checked out itself, so an agent with one
// pull request shows it from wherever its branch is.
func (in *Inbox) checkedOutLayer(ctx context.Context, dir string, prs []state.PullRequest) (state.PullRequest, string) {
	branch, _ := in.Git.Run(ctx, dir, "branch", "--show-current")
	for _, pr := range prs {
		if branch != "" && pr.HeadRef == branch {
			return pr, dir
		}
	}
	if len(prs) == 1 {
		if wt, ok := in.worktreeOf(ctx, dir, prs[0].HeadRef); ok {
			return prs[0], wt
		}
	}
	return state.PullRequest{}, dir
}

func (in *Inbox) worktreeOf(ctx context.Context, dir, branch string) (string, bool) {
	out, err := in.Git.Run(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false
	}
	var path string
	lines := bufio.NewScanner(strings.NewReader(out))
	for lines.Scan() {
		line := lines.Text()
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		}
		if line == "branch refs/heads/"+branch {
			return path, true
		}
	}
	return "", false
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
func (in *Inbox) layerBase(ctx context.Context, dir string, pr state.PullRequest) string {
	if pr.BaseRef == "" {
		return ""
	}
	defaultBase, _ := in.Git.Run(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	for _, ref := range []string{"origin/" + pr.BaseRef, pr.BaseRef} {
		if _, err := in.Git.Run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			continue
		}
		if ref == defaultBase {
			return ""
		}
		return ref
	}
	return ""
}
