package worktree

import (
	"os"
	"path/filepath"
	"strings"
)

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
