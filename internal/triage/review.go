package triage

import (
	"time"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

// ReviewPatience is how long a pre-review may run before it is given up
// on, so a reviewer that hangs can't hold its author's row forever.
const ReviewPatience = 30 * time.Minute

// Verdict is how a pre-review came out.
type Verdict string

// The verdicts. VerdictPending means the reviewer has not reported yet.
const (
	VerdictPending  Verdict = ""
	VerdictClean    Verdict = "clean"
	VerdictFindings Verdict = "findings"
	// VerdictUnclear is a reviewer that finished without saying which.
	VerdictUnclear Verdict = "unclear"
	// VerdictAbandoned is a reviewer that closed, failed or ran out of
	// patience before it reported.
	VerdictAbandoned Verdict = "abandoned"
)

// Review is the latest pre-review of an agent's changes by a second agent.
// The zero Review is an agent never pre-reviewed.
type Review struct {
	Reviewer  string        `json:"reviewer,omitempty"`
	StartedAt unixtime.Time `json:"started_at,omitzero"`
	// Changes fingerprints the work it was started on, so the same work is
	// not pre-reviewed twice without being asked.
	Changes string `json:"changes,omitempty"`
	// Rounds counts the automatic pre-reviews since one last came back
	// clean or you last asked for one.
	Rounds int `json:"rounds,omitempty"`
	// Hold keeps the agent's row quiet until the reviewer reports.
	Hold       bool          `json:"hold,omitempty"`
	Verdict    Verdict       `json:"verdict,omitempty"`
	Findings   int           `json:"findings,omitempty"`
	Summary    string        `json:"summary,omitempty"`
	ReportedAt unixtime.Time `json:"reported_at,omitzero"`
	// Unseen and Outdated are since the report: the agent's tab not seen,
	// and the agent at work again.
	Unseen   bool `json:"unseen,omitempty"`
	Outdated bool `json:"outdated,omitempty"`
	// Nudge points the agent at the findings. The watcher types it into
	// the agent's prompt, without sending it, once the agent waits there.
	Nudge string `json:"nudge,omitempty"`

	extra unknown.Fields
}

// UnmarshalJSON reads a Review, keeping the fields it does not know.
func (r *Review) UnmarshalJSON(data []byte) error {
	type plain Review
	extra, err := unknown.Unmarshal(data, (*plain)(r))
	r.extra = extra
	return err
}

// MarshalJSON writes a Review with the fields it was read with but does not
// know.
func (r Review) MarshalJSON() ([]byte, error) {
	type plain Review
	return unknown.Marshal(plain(r), r.extra)
}

// Pending reports whether a reviewer is still to report.
func (r Review) Pending() bool {
	return r.Reviewer != "" && r.Verdict == VerdictPending
}

// Awaits reports whether a report from reviewer would still be taken: it
// is the latest reviewer and has given no verdict yet.
func (r Review) Awaits(reviewer string) bool {
	return r.Reviewer != "" && r.Reviewer == reviewer && r.Verdict != VerdictClean && r.Verdict != VerdictFindings
}

// ReviewReport is what a reviewer said when it finished.
type ReviewReport struct {
	Verdict  Verdict
	Findings int
	Summary  string
	// Nudge is typed into the author's prompt; empty types nothing.
	Nudge string
}

// BeginReview records that reviewer started pre-reviewing changes. One you
// asked for starts the count of automatic rounds again.
func (e *Entry) BeginReview(reviewer, changes string, auto, hold bool, now time.Time) {
	rounds := 0
	if auto {
		rounds = e.Review.Rounds + 1
	}
	e.Review = Review{Reviewer: reviewer, StartedAt: unixtime.At(now), Changes: changes, Rounds: rounds, Hold: hold}
}

// AutoReviewDue reports whether changes should be pre-reviewed without
// being asked: none is under way, this work has not been pre-reviewed, and
// fewer than maxRounds automatic ones have run since the last clean one.
func (e Entry) AutoReviewDue(changes string, maxRounds int) bool {
	return !e.Review.Pending() && e.Review.Changes != changes && e.Review.Rounds < maxRounds
}

// ReportReview records what reviewer said, and reports whether it was
// taken. A report is news: the row is unread again, and findings keep it
// in Needs you until its tab is seen. A reviewer that already gave a
// verdict, or was replaced, is not heard again, and only a verdict can
// follow an unclear report.
func (e *Entry) ReportReview(reviewer string, report ReviewReport, now time.Time) bool {
	decided := report.Verdict == VerdictClean || report.Verdict == VerdictFindings
	if !e.Review.Awaits(reviewer) || (!decided && !e.Review.Pending()) {
		return false
	}
	e.Review.Verdict = report.Verdict
	e.Review.Findings = report.Findings
	e.Review.Summary = report.Summary
	e.Review.Nudge = report.Nudge
	e.Review.Outdated = false
	if report.Verdict == VerdictClean {
		e.Review.Rounds = 0
	}
	e.reviewed(now)
	return true
}

// ObserveReview gives up on a pending pre-review whose reviewer can no
// longer report: its tab closed, it failed, or it ran past ReviewPatience.
// A reviewer not observed yet is still being started.
func (e *Entry) ObserveReview(reviewer Row, now time.Time) {
	if !e.Review.Pending() {
		return
	}
	switch {
	case !reviewer.Agent.HasBlock && reviewer.Entry.LastStatus != "":
		e.Review.Summary = "the reviewer's tab closed before it reported"
	case reviewer.Agent.HasBlock && reviewer.Agent.Status == StatusError:
		e.Review.Summary = "the reviewer failed"
	case now.Sub(e.Review.StartedAt.Time) > ReviewPatience:
		e.Review.Summary = "the reviewer took too long"
	default:
		return
	}
	e.Review.Verdict = VerdictAbandoned
	e.reviewed(now)
}

func (e *Entry) reviewed(now time.Time) {
	at := unixtime.At(now)
	e.Review.ReportedAt = at
	e.Review.Unseen = true
	e.StateSince = at
	e.AcknowledgedAt = unixtime.Time{}
}

// Held reports whether the row is kept quiet while its pre-review is under
// way. Only a stopped agent is held: one that becomes blocked or fails
// meanwhile needs you whatever the reviewer is doing.
func (r Row) Held() bool {
	return r.Entry.Review.Pending() && r.Entry.Review.Hold && r.Agent.Finished()
}

// ReviewNeedsYou reports whether a pre-review found something and the
// agent's tab has not been seen since, so the findings wait in its prompt.
func (r Row) ReviewNeedsYou() bool {
	review := r.Entry.Review
	return review.Verdict == VerdictFindings && review.Unseen && !review.Outdated && r.Agent.Status != StatusWorking
}
