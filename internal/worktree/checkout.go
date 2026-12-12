package worktree

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Detect returns the linked git worktree holding dir, and false when dir is
// not inside a linked worktree (including a repository's main checkout).
func Detect(ctx context.Context, git Git, dir string) (Worktree, bool, error) {
	top, err := git.Run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Worktree{}, false, nil
	}
	repo := MainCheckout(top)
	if repo == "" || filepath.Clean(top) == filepath.Clean(repo) {
		return Worktree{}, false, nil
	}
	branch, err := git.Run(ctx, top, "branch", "--show-current")
	if err != nil {
		return Worktree{}, false, fmt.Errorf("reading the branch of %s: %w", top, err)
	}
	return Worktree{Path: top, Branch: branch, Root: repo}, true, nil
}

// MainCheckout returns the main checkout of the repository that dir is a
// linked worktree of, read from the .git file git leaves in a worktree
// ("gitdir: <repo>/.git/worktrees/<name>"), or "" when dir is not one.
func MainCheckout(dir string) string {
	if dir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	repo, _, ok := strings.Cut(filepath.Clean(gitdir), string(filepath.Separator)+filepath.Join(".git", "worktrees")+string(filepath.Separator))
	if !ok {
		return ""
	}
	return repo
}
