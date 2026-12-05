package watcher_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
)

func TestARowNamesTheRepositoryItsWorktreeBelongsTo(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tw.tab(work, "agent-inbox:a1")
	tw.tab(work, "agent-inbox:a2")
	main := filepath.Join(t.TempDir(), "app")
	worktree := filepath.Join(main, ".worktrees", "fix-login")
	require.NoError(t, os.MkdirAll(worktree, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+main+"/.git/worktrees/fix-login\n"), 0o600))
	tw.edit(func(st *state.State) {
		kept := inWorktree(work, "/src/app/.worktrees/fix-login")
		kept.Repo = "/src/app"
		st.Records["a1"] = kept
		st.Records["a2"] = inWorktree(work, worktree)
	})
	tw.start()

	row, _ := tw.waitRow("a1", func(snapshot.Row) bool { return true })
	require.Equal(t, "/src/app", row.Repo, "as the record kept it")
	row, _ = tw.waitRow("a2", func(snapshot.Row) bool { return true })
	require.Equal(t, main, row.Repo, "read from the worktree's .git file for a record from before")
}
