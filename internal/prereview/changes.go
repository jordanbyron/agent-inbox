package prereview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// ErrNoChanges is returned when there is nothing to pre-review.
var ErrNoChanges = errors.New("no changes to pre-review")

// Changes are the work in a directory that a pre-review covers.
type Changes struct {
	Branch string
	// Base is the ref the branch is compared with, such as origin/main,
	// and MergeBase the commit they share. Both are empty when the
	// repository has no default branch to compare with, and then only the
	// uncommitted work is known.
	Base      string
	MergeBase string
	// Fingerprint changes whenever the commits or the uncommitted work do.
	Fingerprint string
}

// Survey reads the changes in dir: its commits since the repository's
// default branch and its uncommitted work. It returns ErrNoChanges when
// there are neither, or dir is not in a git repository.
func Survey(ctx context.Context, git worktree.Git, dir string) (Changes, error) {
	head, err := git.Run(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Changes{}, fmt.Errorf("%w: %s is not in a git repository with a commit", ErrNoChanges, dir)
	}
	status, err := git.Run(ctx, dir, "status", "--porcelain")
	if err != nil {
		return Changes{}, fmt.Errorf("reading the changes in %s: %w", dir, err)
	}
	uncommitted, err := git.Run(ctx, dir, "diff", "HEAD")
	if err != nil {
		return Changes{}, fmt.Errorf("reading the changes in %s: %w", dir, err)
	}
	c := Changes{}
	c.Branch, _ = git.Run(ctx, dir, "branch", "--show-current")
	c.Base, c.MergeBase = base(ctx, git, dir)
	if status == "" && (c.MergeBase == head || c.MergeBase == "") {
		return Changes{}, fmt.Errorf("%w in %s", ErrNoChanges, dir)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{c.MergeBase, head, status, uncommitted}, "\x00")))
	c.Fingerprint = hex.EncodeToString(sum[:8])
	return c, nil
}

// base finds what the branch was cut from: origin's default branch, or a
// local main or master where there is no origin.
func base(ctx context.Context, git worktree.Git, dir string) (ref, mergeBase string) {
	candidates := []string{"origin/main", "origin/master", "main", "master"}
	if origin, err := git.Run(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		candidates = append([]string{origin}, candidates...)
	}
	for _, ref := range candidates {
		if commit, err := git.Run(ctx, dir, "merge-base", "HEAD", ref); err == nil && commit != "" {
			return ref, commit
		}
	}
	return "", ""
}
