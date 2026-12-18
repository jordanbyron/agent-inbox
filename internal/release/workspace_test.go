package release_test

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/release"
)

type dirShell string

func (d dirShell) Run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = string(d)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := dirShell(dir).Run("git", args...)
	require.NoError(t, err)
	return out
}

func commitFile(t *testing.T, dir, name, text string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	git(t, dir, "add", name)
	git(t, dir, "commit", "--quiet", "--message", "change "+name)
}

func originWithPullRequests(t *testing.T) (origin, maintainer string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, v := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(v, "Test")
	}
	for _, v := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(v, "test@example.com")
	}
	root := t.TempDir()
	origin, seed, maintainer := filepath.Join(root, "origin"), filepath.Join(root, "seed"), filepath.Join(root, "maintainer")
	git(t, root, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	git(t, root, "init", "--quiet", "--initial-branch=main", seed)
	commitFile(t, seed, "a.txt", "one\n")
	git(t, seed, "tag", "v0.1.0")
	git(t, seed, "push", "--quiet", "--tags", origin, "main")

	pr := func(number int, from, file, text string) {
		git(t, seed, "checkout", "--quiet", "-B", fmt.Sprintf("pr%d", number), from)
		commitFile(t, seed, file, text)
		git(t, seed, "push", "--quiet", origin, fmt.Sprintf("HEAD:refs/pull/%d/head", number))
	}
	pr(11, "main", "b.txt", "eleven\n")
	pr(12, "pr11", "c.txt", "twelve\n")
	pr(13, "main", "a.txt", "thirteen\n")
	pr(14, "main", "a.txt", "fourteen\n")

	git(t, root, "clone", "--quiet", origin, maintainer)
	git(t, maintainer, "checkout", "--quiet", "-b", "topic")
	return origin, maintainer
}

func headOf(t *testing.T, origin string, number int) string {
	t.Helper()
	return git(t, origin, "rev-parse", fmt.Sprintf("refs/pull/%d/head", number))
}

func TestGitHubCandidates(t *testing.T) {
	listed := `[
		{"number": 12, "title": "feat: b", "headRefName": "b", "headRefOid": "bbb", "author": {"login": "grace"},
		 "statusCheckRollup": [{"__typename": "StatusContext", "context": "signoff", "state": "SUCCESS"}]},
		{"number": 11, "title": "feat: a", "headRefName": "a", "headRefOid": "aaa", "author": {"login": "ada"},
		 "statusCheckRollup": [{"__typename": "CheckRun", "name": "signoff", "context": "signoff", "state": "SUCCESS", "conclusion": "SUCCESS"}]},
		{"number": 13, "title": "feat: c", "headRefName": "c", "headRefOid": "ccc", "author": {"login": "ada"},
		 "statusCheckRollup": [{"__typename": "StatusContext", "context": "signoff", "state": "FAILURE"}]},
		{"number": 14, "title": "feat: d", "headRefName": "d", "headRefOid": "ddd", "author": {"login": "ada"}, "statusCheckRollup": []}
	]`
	got, err := release.GitHubCandidates{Shell: listShell(listed)}.Labeled()
	require.NoError(t, err)
	require.Equal(t, []release.Candidate{
		{Number: 11, Title: "feat: a", Branch: "a", Author: "ada", Head: "aaa"},
		{Number: 12, Title: "feat: b", Branch: "b", Author: "grace", Head: "bbb", SignedOff: true},
		{Number: 13, Title: "feat: c", Branch: "c", Author: "ada", Head: "ccc"},
		{Number: 14, Title: "feat: d", Branch: "d", Author: "ada", Head: "ddd"},
	}, got, "only a green signoff status counts, not a check run by that name")
}

type listShell string

func (l listShell) Run(string, ...string) (string, error) { return string(l), nil }

func TestReleaseFetchIgnoresMovedNightly(t *testing.T) {
	origin, maintainer := originWithPullRequests(t)
	git(t, maintainer, "tag", "nightly")
	published := headOf(t, origin, 11)
	git(t, origin, "tag", "nightly", published)
	git(t, origin, "update-ref", "refs/heads/next", published)
	git(t, origin, "tag", "v0.2.0", "main")

	ws, err := release.OpenWorkspace(dirShell(maintainer))
	require.NoError(t, err)
	defer ws.Close()

	require.Equal(t, published, git(t, maintainer, "rev-parse", "origin/next"))
	require.Equal(t, git(t, maintainer, "rev-parse", "HEAD"), git(t, maintainer, "rev-parse", "nightly"))
	tag, err := ws.LatestTag()
	require.NoError(t, err)
	require.Equal(t, "v0.2.0", tag)
}

func TestReleaseFetchRejectsMovedVersionTag(t *testing.T) {
	origin, maintainer := originWithPullRequests(t)
	git(t, origin, "tag", "--force", "v0.1.0", headOf(t, origin, 11))

	err := release.Cut(dirShell(maintainer), nil, io.Discard, release.Options{DryRun: true})
	require.ErrorContains(t, err, "git fetch")
	require.Equal(t, git(t, maintainer, "rev-parse", "HEAD"), git(t, maintainer, "rev-parse", "v0.1.0"))
}

func TestGitWorkspace(t *testing.T) {
	origin, maintainer := originWithPullRequests(t)
	ws, err := release.OpenWorkspace(dirShell(maintainer))
	require.NoError(t, err)

	tag, err := ws.LatestTag()
	require.NoError(t, err)
	require.Equal(t, "v0.1.0", tag)

	for _, n := range []int{11, 12, 13} {
		conflicts, err := ws.Merge(release.Candidate{Number: n, Title: "pr", Branch: "b", Head: headOf(t, origin, n)})
		require.NoError(t, err)
		require.Empty(t, conflicts, "#%d", n)
	}
	before, err := ws.Head()
	require.NoError(t, err)
	conflicts, err := ws.Merge(release.Candidate{Number: 14, Head: headOf(t, origin, 14)})
	require.NoError(t, err)
	require.Equal(t, []string{"a.txt"}, conflicts)

	_, err = ws.Merge(release.Candidate{Number: 11, Head: headOf(t, origin, 13)})
	require.ErrorContains(t, err, "#11 moved", "only the commit that was listed is merged")

	head, err := ws.Head()
	require.NoError(t, err)
	require.Equal(t, before, head, "the conflicting merge is aborted")
	require.Empty(t, git(t, ws.Dir(), "status", "--porcelain"))
	for file, want := range map[string]string{"a.txt": "thirteen\n", "b.txt": "eleven\n", "c.txt": "twelve\n"} {
		data, err := os.ReadFile(filepath.Join(ws.Dir(), file))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	require.Equal(t, "3", git(t, ws.Dir(), "rev-list", "--count", "--merges", "origin/main..HEAD"))

	require.Equal(t, git(t, ws.Dir(), "rev-parse", "HEAD^{tree}"), ws.Tree(head))
	require.Empty(t, ws.Tree(strings.Repeat("0", 40)))

	require.NoError(t, ws.Push(head))
	require.Equal(t, head, git(t, origin, "rev-parse", "refs/heads/next"))

	ws.Close()
	require.NoDirExists(t, ws.Dir())
	require.Equal(t, "topic", git(t, maintainer, "branch", "--show-current"))
	require.Len(t, strings.Split(git(t, maintainer, "worktree", "list"), "\n"), 1)
}

func TestFailedSteps(t *testing.T) {
	cases := map[string]string{
		"\x1b[1;31mSignoff: CI failed (Style: lint, Tests). Do not merge.\x1b[0m\n": "Style: lint, Tests",
		"panic before any summary\n": "bin/ci",
	}
	for output, want := range cases {
		require.Equal(t, want, release.FailedSteps(output))
	}
}
