package prereview_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, repo, "init", "--quiet", "--initial-branch=main")
	git(t, repo, "commit", "--quiet", "--allow-empty", "-m", "first")
	return repo
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := worktree.ExecGit{}.Run(t.Context(), dir, args...)
	require.NoError(t, err)
	return out
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
}

func survey(t *testing.T, dir string) (prereview.Changes, error) {
	t.Helper()
	return prereview.Survey(t.Context(), worktree.ExecGit{}, dir)
}

func TestSurveyFindsWhatTheBranchAdds(t *testing.T) {
	isolateGit(t)
	repo := newRepo(t)
	first := git(t, repo, "rev-parse", "HEAD")
	git(t, repo, "switch", "--quiet", "-c", "fix-login")

	_, err := survey(t, repo)
	require.ErrorIs(t, err, prereview.ErrNoChanges, "a branch with nothing on it")

	write(t, repo, "login.go", "package login\n")
	untracked, err := survey(t, repo)
	require.NoError(t, err)
	require.Equal(t, "fix-login", untracked.Branch)
	require.Equal(t, "main", untracked.Base)
	require.Equal(t, first, untracked.MergeBase)

	git(t, repo, "add", "-A")
	git(t, repo, "commit", "--quiet", "-m", "add login")
	committed, err := survey(t, repo)
	require.NoError(t, err)
	require.Equal(t, first, committed.MergeBase)
	require.NotEqual(t, untracked.Fingerprint, committed.Fingerprint)

	again, err := survey(t, repo)
	require.NoError(t, err)
	require.Equal(t, committed.Fingerprint, again.Fingerprint, "the same work reads the same")

	write(t, repo, "login.go", "package login\n\nfunc In() {}\n")
	edited, err := survey(t, repo)
	require.NoError(t, err)
	require.NotEqual(t, committed.Fingerprint, edited.Fingerprint)
}

func TestSurveyComparesWithOriginsDefaultBranch(t *testing.T) {
	isolateGit(t)
	origin := newRepo(t)
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, origin, "clone", "--quiet", origin, clone)
	base := git(t, clone, "rev-parse", "HEAD")
	git(t, clone, "switch", "--quiet", "-c", "fix-login")
	git(t, clone, "commit", "--quiet", "--allow-empty", "-m", "fix")

	c, err := survey(t, clone)

	require.NoError(t, err)
	require.Equal(t, "origin/main", c.Base)
	require.Equal(t, base, c.MergeBase)
}

func TestSurveyOnTheDefaultBranchCoversOnlyUncommittedWork(t *testing.T) {
	isolateGit(t)
	repo := newRepo(t)

	_, err := survey(t, repo)
	require.ErrorIs(t, err, prereview.ErrNoChanges)

	write(t, repo, "notes.md", "todo\n")
	c, err := survey(t, repo)
	require.NoError(t, err)
	require.Equal(t, git(t, repo, "rev-parse", "HEAD"), c.MergeBase)
}

func TestSurveyOutsideARepositoryHasNoChanges(t *testing.T) {
	isolateGit(t)

	_, err := survey(t, t.TempDir())

	require.ErrorIs(t, err, prereview.ErrNoChanges)
}
