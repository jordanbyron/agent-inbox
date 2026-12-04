package watcher_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

const reviewerSession = "4b7c533a-1f64-4467-9f3c-316f4f695756"

var done = rex.StatusRecord{State: "done", App: "claude-code"}

// underReview is a running watcher with a launched agent, a1, idle in a
// repository, and a reviewer, r1, at work on a1's changes in a tab of its
// own.
type underReview struct {
	*testWatcher
	session  string
	dir      string
	author   string
	reviewer string
}

func reviewing(t *testing.T, harness string, hold bool) underReview {
	t.Helper()
	tw := newTestWatcher(t)
	u := underReview{testWatcher: tw, session: tw.rex.AddSession("work"), dir: newRepo(t, "fix-login")}
	_, u.author = tw.tab(u.session, "agent-inbox:a1")
	_, u.reviewer = tw.tab(u.session, "agent-inbox:r1")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(u.session, u.dir)
		st.Records["r1"] = state.Record{
			Harness: harness, SessionID: reviewerSession, Name: "pre-review: fix-login", Dir: u.dir,
			Parent: "a1", Reviewer: true, RexSession: u.session, Began: unixtime.At(t0),
		}
		st.EditEntry("a1", func(e *triage.Entry) { e.BeginReview("r1", "abc", false, hold, t0) })
	})
	tw.start()
	tw.status(u.session, u.author, idle)
	tw.status(u.session, u.reviewer, working)
	tw.waitRow("r1", hasStatus(triage.StatusWorking))
	return u
}

// replies writes the reviewer's Claude transcript, ending in text.
func (u underReview) replies(text string) {
	u.t.Helper()
	dir := filepath.Join(u.home, ".claude", "projects", "-r-app")
	require.NoError(u.t, os.MkdirAll(dir, 0o755))
	quoted, err := json.Marshal(text)
	require.NoError(u.t, err)
	line := `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":` + string(quoted) + `}]}}` + "\n"
	require.NoError(u.t, os.WriteFile(filepath.Join(dir, reviewerSession+".jsonl"), []byte(line), 0o600))
}

func reviewState(state string) func(snapshot.Row) bool {
	return func(r snapshot.Row) bool { return r.Review.State == state }
}

func TestAReviewersFindingsGoBackToItsAuthor(t *testing.T) {
	u := reviewing(t, "claude", false)
	row, section := u.waitRow("a1", reviewState(snapshot.ReviewPending))
	require.Equal(t, active, section)
	require.Equal(t, "r1", row.Review.Reviewer)

	reply := "1. login.go:12 never checks the token.\n\nSUMMARY: The token check is missing.\nPRE-REVIEW: 1 FINDING"
	u.replies(reply)
	u.status(u.session, u.reviewer, done)

	row, section = u.waitRow("a1", reviewState("findings"))
	require.Equal(t, needsYou, section, "the findings wait in its prompt")
	require.Equal(t, snapshot.Review{State: "findings", Findings: 1, Summary: "The token check is missing.", Reviewer: "r1"}, row.Review)
	reviewer, _ := u.waitRow("r1", func(r snapshot.Row) bool { return r.Detail != "" })
	require.Equal(t, "pre-review", reviewer.Label)
	require.Equal(t, "The token check is missing.", reviewer.Detail)
	require.True(t, reviewer.Reviewer)
	require.Equal(t, "a1", reviewer.Parent)

	findings, found, err := prereview.ReadFindings(u.dir)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, reply+"\n", findings)
	nudge := "A pre-review of your changes found 1 problem. The token check is missing. Read .agent-inbox/pre-review.md and fix the ones you agree with; say why for any you don't."
	require.Eventually(t, func() bool { return len(u.rex.Sent(u.author)) > 0 }, waitFor, time.Millisecond)
	require.Equal(t, []string{nudge}, u.rex.Sent(u.author), "typed, not sent")
	require.Empty(t, u.rex.Sent(u.reviewer))

	u.status(u.session, u.author, working)
	u.waitRow("a1", reviewState(""))
	u.status(u.session, u.author, idle)
	_, section = u.waitRow("a1", hasStatus(triage.StatusIdle))
	require.Equal(t, active, section, "the findings it worked on no longer call for you")
}

func TestACleanPreReviewTypesNothing(t *testing.T) {
	u := reviewing(t, "claude", false)

	u.replies("Nothing wrong.\n\nSUMMARY: Does what it says.\nPRE-REVIEW: CLEAN")
	u.status(u.session, u.reviewer, done)

	row, section := u.waitRow("a1", reviewState("clean"))
	require.Equal(t, active, section)
	require.True(t, row.Unread, "a report is news")
	u.heartbeat()
	require.Empty(t, u.rex.Sent(u.author))
}

func TestAReviewerThatStopsBeforeItsReplyIsWrittenIsReadAgain(t *testing.T) {
	u := reviewing(t, "claude", false)
	u.status(u.session, u.reviewer, done)
	u.waitRow("r1", hasStatus(triage.StatusDone))
	u.heartbeat()
	require.True(t, u.state().Entries["a1"].Review.Pending())

	u.replies("SUMMARY: Fine.\nPRE-REVIEW: CLEAN")
	u.clock.Advance(10 * time.Second)

	u.waitRow("a1", reviewState("clean"))
}

func TestAReviewerWithNoVerdictIsUnclearUntilItGivesOne(t *testing.T) {
	u := reviewing(t, "claude", false)

	u.replies("Which base should I compare with?")
	u.status(u.session, u.reviewer, done)

	row, _ := u.waitRow("a1", reviewState("unclear"))
	require.Equal(t, "the reviewer finished without a verdict", row.Review.Summary)

	u.status(u.session, u.reviewer, working)
	u.waitRow("r1", hasStatus(triage.StatusWorking))
	u.replies("SUMMARY: Fine.\nPRE-REVIEW: CLEAN")
	u.status(u.session, u.reviewer, done)

	u.waitRow("a1", reviewState("clean"))
}

func TestAReviewerWhoseHarnessKeepsNoReplyIsReadFromItsScreen(t *testing.T) {
	u := reviewing(t, "cursor", false)
	u.rex.SetCapture(u.reviewer, "  > "+prereview.Prompt(prereview.Changes{}))
	u.status(u.session, u.reviewer, rex.StatusRecord{State: "idle", App: "cursor"})
	u.waitRow("r1", hasStatus(triage.StatusIdle))
	u.heartbeat()
	require.True(t, u.state().Entries["a1"].Review.Pending(), "a screen showing only the prompt is no verdict")

	u.rex.SetCapture(u.reviewer, "  1. A bug.\n\n  SUMMARY: One bug.\n  PRE-REVIEW: 1 FINDINGS\n")
	u.clock.Advance(10 * time.Second)

	row, _ := u.waitRow("a1", reviewState("findings"))
	require.Equal(t, "One bug.", row.Review.Summary)
}

func TestAReviewerThatCannotReportIsGivenUpOn(t *testing.T) {
	cases := []struct {
		name string
		end  func(u underReview)
		want string
	}{
		{
			name: "its tab closed",
			end: func(u underReview) {
				require.NoError(u.t, u.rex.CloseBlock(u.t.Context(), u.session, u.reviewer))
			},
			want: "the reviewer's tab closed before it reported",
		},
		{
			name: "it failed",
			end: func(u underReview) {
				u.status(u.session, u.reviewer, rex.StatusRecord{State: "error", App: "claude-code"})
			},
			want: "the reviewer failed",
		},
		{
			name: "it ran out of patience",
			end:  func(u underReview) { u.clock.Advance(triage.ReviewPatience + time.Minute) },
			want: "the reviewer took too long",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u := reviewing(t, "claude", true)
			held, _ := u.waitRow("a1", reviewState(snapshot.ReviewPending))
			require.False(t, held.Unread, "held while the reviewer works")

			c.end(u)

			row, _ := u.waitRow("a1", reviewState("abandoned"))
			require.Equal(t, c.want, row.Review.Summary)
			require.True(t, row.Unread, "nothing holds it now")
		})
	}
}

func TestAutoPreReviewAsksWhenAnAgentStopsWork(t *testing.T) {
	tw := newTestWatcher(t)
	tw.cfg.PreReview.Auto = true
	work := tw.rex.AddSession("work")
	_, worked := tw.tab(work, "agent-inbox:a1")
	_, resting := tw.tab(work, "agent-inbox:a2")
	_, reviewer := tw.tab(work, "agent-inbox:r1")
	_, found := tw.tab(work, "")
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.Records["a2"] = launched(work, "/r/site")
		st.Records["r1"] = state.Record{Harness: "claude", Name: "pre-review", Dir: "/r/site", Parent: "a2", Reviewer: true, RexSession: work}
	})
	require.NoError(t, tw.rex.SetStatus(work, resting, idle))
	tw.start()
	for _, block := range []string{worked, reviewer, found} {
		tw.status(work, block, working)
	}
	tw.waitRow("a1", hasStatus(triage.StatusWorking))
	tw.waitRow("r1", hasStatus(triage.StatusWorking))
	tw.waitRow(found, hasStatus(triage.StatusWorking))

	for _, block := range []string{worked, reviewer, found} {
		tw.status(work, block, done)
	}

	require.Eventually(t, func() bool { return len(tw.prereviewer.askedFor()) > 0 }, waitFor, time.Millisecond)
	tw.waitRow("r1", hasStatus(triage.StatusDone))
	tw.waitRow(found, hasStatus(triage.StatusDone))
	tw.heartbeat()
	require.Equal(t, []string{"a1"}, tw.prereviewer.askedFor(),
		"not the agent first seen stopped, the reviewer, or the agent it did not start")
}

func TestAutoPreReviewIsOffUnlessAskedFor(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))

	tw.status(work, block, done)

	tw.waitRow("a1", hasStatus(triage.StatusDone))
	tw.heartbeat()
	require.Empty(t, tw.prereviewer.askedFor())
}
