package worktree_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

func TestMainCheckout(t *testing.T) {
	cases := []struct {
		name   string
		dotGit func(dir string) error
		want   func(dir string) string
	}{
		{
			name:   "a worktree names its main checkout",
			dotGit: writeFile("gitdir: /src/app/.git/worktrees/fix-login\n"),
			want:   func(string) string { return "/src/app" },
		},
		{
			name:   "a relative gitdir is from the worktree",
			dotGit: writeFile("gitdir: ../../.git/worktrees/fix-login\n"),
			want:   func(dir string) string { return filepath.Dir(filepath.Dir(dir)) },
		},
		{
			name:   "a main checkout is not a worktree of anything",
			dotGit: func(dir string) error { return os.Mkdir(filepath.Join(dir, ".git"), 0o755) },
			want:   func(string) string { return "" },
		},
		{
			name:   "a submodule's gitdir is not a worktree's",
			dotGit: writeFile("gitdir: ../.git/modules/vendor\n"),
			want:   func(string) string { return "" },
		},
		{
			name:   "outside a repository there is nothing",
			dotGit: func(string) error { return nil },
			want:   func(string) string { return "" },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "repo", ".worktrees", "fix-login")
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, tc.dotGit(dir))
			require.Equal(t, tc.want(dir), worktree.MainCheckout(dir))
		})
	}
}

func writeFile(body string) func(dir string) error {
	return func(dir string) error { return os.WriteFile(filepath.Join(dir, ".git"), []byte(body), 0o600) }
}
