// Package prereview holds what a pre-review is made of: the changes it
// covers, the prompt the reviewer starts with, the report read back from
// its reply, and the findings file the author is pointed at.
package prereview

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Prompt is what the reviewer is started with. It has to carry the whole
// brief, since the reviewer shares none of the author's conversation, and
// the read-only rule too, for a harness with no mode that enforces it.
func Prompt(c Changes) string {
	against := "Work out what the branch was cut from (`git merge-base HEAD origin/HEAD`, or the base of its pull request) and review everything since, committed or not."
	if c.Base != "" {
		against = fmt.Sprintf("Review everything since %s (merge base %s), committed or not: `git diff %s` shows it all, and `git status` lists new files. If the branch has a pull request with another base (`gh pr view --json baseRefName`), review against that instead.",
			c.Base, short(c.MergeBase), short(c.MergeBase))
	}
	branch := "this worktree"
	if c.Branch != "" {
		branch = "branch " + c.Branch
	}
	return strings.Join([]string{
		"You are pre-reviewing another agent's changes on " + branch + " before a person reviews them. You have none of that agent's conversation, on purpose: judge only what is in the worktree.",
		against,
		"Look for bugs, unhandled edge cases, stale assumptions, missing or weak tests, and anything that does not do what its commit messages or pull request say. Read the code around each change, not only the diff. Leave out style a formatter or linter would catch.",
		"This is read-only. Do not edit, create or delete files, do not commit, push or comment on the pull request, and do not present a plan or ask to leave plan mode. Your reply is the review.",
		"Reply with one numbered finding per problem: the file and line, what is wrong, and why it matters. Then end with exactly these two lines, filled in:",
		"SUMMARY: <one sentence on the state of the changes>\nPRE-REVIEW: <CLEAN, or the number of findings and the word FINDINGS, as in 3 FINDINGS>",
	}, "\n\n")
}

var (
	verdictLine = regexp.MustCompile(`(?im)^[\s>*_#-]*PRE-REVIEW:[\s*_]*(CLEAN|(\d+)\s+FINDINGS?)\b`)
	summaryLine = regexp.MustCompile(`(?im)^[\s>*_#-]*SUMMARY:[\s*_]*(.+?)[\s*_]*$`)
)

// Parse reads the reviewer's verdict from its reply, taking the last one
// it gave. The prompt's own two lines are no verdict, so a screen that
// still shows the prompt reads as unclear. A reply with none is unclear. Zero findings is clean, whatever
// the reviewer called it.
func Parse(reply string) triage.ReviewReport {
	report := triage.ReviewReport{Verdict: triage.VerdictUnclear, Summary: "the reviewer finished without a verdict"}
	verdicts := verdictLine.FindAllStringSubmatch(reply, -1)
	if len(verdicts) == 0 {
		return report
	}
	last := verdicts[len(verdicts)-1]
	report.Verdict, report.Summary = triage.VerdictClean, ""
	if n, err := strconv.Atoi(last[2]); err == nil && n > 0 {
		report.Verdict, report.Findings = triage.VerdictFindings, n
	}
	if summaries := summaryLine.FindAllStringSubmatch(reply, -1); len(summaries) > 0 {
		report.Summary = strings.Join(strings.Fields(summaries[len(summaries)-1][1]), " ")
	}
	return report
}

// Nudge is what is typed into the author's prompt for report, once
// WriteFindings has kept the findings where it points. It is one line,
// since a newline would send it. A report with no findings types nothing.
func Nudge(report triage.ReviewReport) string {
	if report.Verdict != triage.VerdictFindings {
		return ""
	}
	found := "1 problem"
	if report.Findings != 1 {
		found = strconv.Itoa(report.Findings) + " problems"
	}
	nudge := "A pre-review of your changes found " + found + "."
	if report.Summary != "" {
		nudge += " " + strings.TrimRight(report.Summary, ".") + "."
	}
	return nudge + " Read " + findingsDir + "/" + findingsFile + " and fix the ones you agree with; say why for any you don't."
}

func short(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}
