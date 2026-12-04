package prereview_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

func TestParse(t *testing.T) {
	noVerdict := triage.ReviewReport{Verdict: triage.VerdictUnclear, Summary: "the reviewer finished without a verdict"}
	cases := []struct {
		name  string
		reply string
		want  triage.ReviewReport
	}{
		{
			name:  "findings and a summary",
			reply: "1. util.py:6 is wrong.\n2. No tests.\n\nSUMMARY: Not ready to merge.\n\nPRE-REVIEW: 2 FINDINGS\n",
			want:  triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 2, Summary: "Not ready to merge."},
		},
		{
			name:  "one finding",
			reply: "SUMMARY: Nearly there.\nPRE-REVIEW: 1 FINDING",
			want:  triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1, Summary: "Nearly there."},
		},
		{
			name:  "clean",
			reply: "Nothing to report.\nSUMMARY: Does what it says.\nPRE-REVIEW: CLEAN",
			want:  triage.ReviewReport{Verdict: triage.VerdictClean, Summary: "Does what it says."},
		},
		{
			name:  "markdown around the lines, and any case",
			reply: "**SUMMARY:** The retry never backs off.\n**Pre-Review: 3 findings**",
			want:  triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 3, Summary: "The retry never backs off."},
		},
		{
			name:  "indented, as a captured screen is",
			reply: "  SUMMARY: Fine.\n  PRE-REVIEW: CLEAN\n",
			want:  triage.ReviewReport{Verdict: triage.VerdictClean, Summary: "Fine."},
		},
		{
			name:  "no findings is clean",
			reply: "PRE-REVIEW: 0 FINDINGS",
			want:  triage.ReviewReport{Verdict: triage.VerdictClean},
		},
		{
			name:  "the last verdict wins",
			reply: "PRE-REVIEW: CLEAN\nOn second thought.\nSUMMARY: One bug.\nPRE-REVIEW: 1 FINDINGS",
			want:  triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1, Summary: "One bug."},
		},
		{name: "no verdict", reply: "I looked around and it seems fine.", want: noVerdict},
		{name: "a verdict only mentioned", reply: "I will end with PRE-REVIEW: CLEAN when done.", want: noVerdict},
		{name: "the prompt itself", reply: prereview.Prompt(prereview.Changes{Base: "origin/main", MergeBase: "abc"}), want: noVerdict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, prereview.Parse(c.reply))
		})
	}
}

func TestNudge(t *testing.T) {
	cases := []struct {
		name   string
		report triage.ReviewReport
		want   string
	}{
		{
			name:   "findings point at the file",
			report: triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 2, Summary: "The retry never backs off."},
			want:   "A pre-review of your changes found 2 problems. The retry never backs off. Read .agent-inbox/pre-review.md and fix the ones you agree with; say why for any you don't.",
		},
		{
			name:   "one finding, no summary",
			report: triage.ReviewReport{Verdict: triage.VerdictFindings, Findings: 1},
			want:   "A pre-review of your changes found 1 problem. Read .agent-inbox/pre-review.md and fix the ones you agree with; say why for any you don't.",
		},
		{name: "a clean pass types nothing", report: triage.ReviewReport{Verdict: triage.VerdictClean, Summary: "Fine."}},
		{name: "no verdict types nothing", report: triage.ReviewReport{Verdict: triage.VerdictUnclear}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := prereview.Nudge(c.report)

			require.Equal(t, c.want, got)
			require.NotContains(t, got, "\n", "a newline would send it")
		})
	}
}

func TestPrompt(t *testing.T) {
	known := prereview.Prompt(prereview.Changes{Branch: "fix-login", Base: "origin/main", MergeBase: "0123456789abcdef0123"})

	require.Contains(t, known, "on branch fix-login")
	require.Contains(t, known, "since origin/main (merge base 0123456789ab)")
	require.Contains(t, known, "`git diff 0123456789ab`")
	require.Contains(t, known, "This is read-only.")
	require.Contains(t, known, "PRE-REVIEW: <CLEAN")

	unknown := prereview.Prompt(prereview.Changes{})

	require.Contains(t, unknown, "on this worktree")
	require.Contains(t, unknown, "Work out what the branch was cut from")
}

func TestFindingsStayOutOfGitStatus(t *testing.T) {
	isolateGit(t)
	repo := newRepo(t)
	wt := filepath.Join(repo, ".worktrees", "fix")
	git(t, repo, "worktree", "add", "--quiet", "-b", "fix", wt)

	_, found, err := prereview.ReadFindings(wt)
	require.NoError(t, err)
	require.False(t, found)

	require.NoError(t, prereview.WriteFindings(t.Context(), worktree.ExecGit{}, wt, "1. A bug."))
	require.NoError(t, prereview.WriteFindings(t.Context(), worktree.ExecGit{}, wt, "1. Another bug."))

	findings, found, err := prereview.ReadFindings(wt)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "1. Another bug.\n", findings)
	require.Equal(t, filepath.Join(wt, ".agent-inbox", "pre-review.md"), prereview.FindingsPath(wt))
	require.Empty(t, git(t, wt, "status", "--porcelain"))
	exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	require.NoError(t, err)
	require.Contains(t, string(exclude), ".agent-inbox/\n")
	require.NotContains(t, string(exclude), ".agent-inbox/\n.agent-inbox/", "the pattern is written once")

	require.NoError(t, prereview.RemoveFindings(wt))
	require.NoError(t, prereview.RemoveFindings(wt), "none left to remove")
	_, found, err = prereview.ReadFindings(wt)
	require.NoError(t, err)
	require.False(t, found)
}
