package release

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// GitWorkspace is a detached worktree of origin/main, so the maintainer's checkout keeps its branch.
type GitWorkspace struct {
	sh  Shell
	dir string
}

// fetchOrigin updates branches and version tags for both channels. The nightly
// tag moves on every release, so fetching all tags would reject the next build.
func fetchOrigin(sh Shell) error {
	_, err := sh.Run("git", "fetch", "--no-tags", "origin",
		"+refs/heads/*:refs/remotes/origin/*", "refs/tags/v*:refs/tags/v*")
	return err
}

// OpenWorkspace fetches origin and adds a worktree at origin/main; Close removes it.
func OpenWorkspace(sh Shell) (*GitWorkspace, error) {
	if err := fetchOrigin(sh); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "agent-inbox-nightly")
	if err != nil {
		return nil, fmt.Errorf("making a directory for the nightly branch: %w", err)
	}
	if _, err := sh.Run("git", "worktree", "add", "--detach", "--quiet", dir, "origin/main"); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &GitWorkspace{sh: sh, dir: dir}, nil
}

// Dir is the worktree's directory.
func (w *GitWorkspace) Dir() string { return w.dir }

// Close removes the worktree.
func (w *GitWorkspace) Close() {
	_, _ = w.sh.Run("git", "worktree", "remove", "--force", w.dir)
	_ = os.RemoveAll(w.dir)
}

func (w *GitWorkspace) git(args ...string) (string, error) {
	return w.sh.Run("git", append([]string{"-C", w.dir}, args...)...)
}

// LatestTag is the newest stable vX.Y.Z tag, or "" before the first release.
func (w *GitWorkspace) LatestTag() (string, error) {
	return latestTag(w.git)
}

// latestTag is LatestTag, running git however the caller does.
func latestTag(git func(args ...string) (string, error)) (string, error) {
	tags, err := git("tag", "--list", "v*", "--sort=-v:refname")
	if err != nil {
		return "", err
	}
	last, _, _ := strings.Cut(tags, "\n")
	return last, nil
}

// Head is the commit checked out.
func (w *GitWorkspace) Head() (string, error) {
	return w.git("rev-parse", "HEAD")
}

// Merge fails if the pull request moved off the candidate's Head, since only Head was seen signed off.
func (w *GitWorkspace) Merge(c Candidate) ([]string, error) {
	if _, err := w.git("fetch", "--quiet", "origin", "refs/pull/"+strconv.Itoa(c.Number)+"/head"); err != nil {
		return nil, err
	}
	head, err := w.git("rev-parse", "FETCH_HEAD")
	if err != nil {
		return nil, err
	}
	if head != c.Head {
		return nil, fmt.Errorf("#%d moved from %s to %s while the nightly was being built: run it again", c.Number, c.Head, head)
	}
	message := fmt.Sprintf("Merge #%d %s (%s)", c.Number, c.Branch, c.Title)
	// A conflict rerere could resolve still skips the pull request, so no unreviewed resolution lands on next.
	_, mergeErr := w.git("-c", "rerere.enabled=false", "merge", "--no-ff", "--no-edit", "--quiet", "--message", message, head)
	if mergeErr == nil {
		return nil, nil
	}
	unmerged, err := w.git("diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, err
	}
	if unmerged == "" {
		return nil, mergeErr
	}
	if _, err := w.git("merge", "--abort"); err != nil {
		return nil, err
	}
	return strings.Split(unmerged, "\n"), nil
}

// Reset moves the worktree to commit, dropping any merges after it.
func (w *GitWorkspace) Reset(commit string) error {
	_, err := w.git("reset", "--hard", "--quiet", commit)
	return err
}

// Tree is the commit's tree, or "" when the commit isn't known here.
func (w *GitWorkspace) Tree(commit string) string {
	tree, _ := w.git("rev-parse", "--verify", "--quiet", commit+"^{tree}")
	return tree
}

// Push force-pushes commit as origin's nightly branch.
func (w *GitWorkspace) Push(commit string) error {
	_, err := w.git("push", "--force", "--quiet", "origin", commit+":refs/heads/"+NightlyBranch)
	return err
}

// GitHubCandidates asks gh for the pull requests labeled for nightly.
type GitHubCandidates struct {
	Shell Shell
}

// Labeled lists the open pull requests labeled for nightly, lowest number first.
func (g GitHubCandidates) Labeled() ([]Candidate, error) {
	data, err := g.Shell.Run("gh", "pr", "list", "--label", NightlyLabel, "--state", "open", "--limit", "100", "--json", "number,title,headRefName,headRefOid,author,statusCheckRollup")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number      int
		Title       string
		HeadRefName string
		HeadRefOid  string
		Author      struct{ Login string }
		// A check run can carry any name its workflow gives it, so only a
		// commit status counts.
		StatusCheckRollup []struct {
			Typename string `json:"__typename"`
			Context  string
			State    string
		}
	}
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, fmt.Errorf("reading the nightly pull requests: %w", err)
	}
	candidates := make([]Candidate, 0, len(raw))
	for _, r := range raw {
		c := Candidate{Number: r.Number, Title: r.Title, Branch: r.HeadRefName, Author: r.Author.Login, Head: r.HeadRefOid}
		for _, status := range r.StatusCheckRollup {
			if status.Typename == "StatusContext" && status.Context == SignoffContext {
				c.SignedOff = status.State == "SUCCESS"
			}
		}
		candidates = append(candidates, c)
	}
	slices.SortFunc(candidates, func(a, b Candidate) int { return a.Number - b.Number })
	return candidates, nil
}

var failedSteps = regexp.MustCompile(`CI failed \(([^)]*)\)`)

// FailedSteps reads the steps bin/ci names as failing from its output.
func FailedSteps(output string) string {
	if m := failedSteps.FindStringSubmatch(output); m != nil {
		return m[1]
	}
	return "bin/ci"
}
