package watcher

import (
	"context"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// PreReviewer starts a pre-review of an agent that has just stopped, if
// its work calls for one, and reports whether it did. *verbs.Inbox is the
// real one.
type PreReviewer interface {
	AutoPreReview(ctx context.Context, key string) (bool, error)
}

// reviewFinding is what a reviewer reported about its author's changes.
type reviewFinding struct {
	author string
	report triage.ReviewReport
}

// reportJob reads what a reviewer that has stopped said, and keeps it as
// its author's findings.
type reportJob struct {
	reviewer  string
	author    string
	harness   harness.Harness
	record    state.Record
	home      string
	authorDir string
	sessionID string
	blockID   string
}

// reportJob is the job for a, and false unless a is a reviewer stopped at
// its prompt.
func (w *watcher) reportJob(a sighting) (reportJob, bool) {
	if !a.live() || !a.record.Reviewer || !a.status.status.Finished() {
		return reportJob{}, false
	}
	r, ok := w.cfg.Harnesses.Named(a.harness)
	if !ok {
		return reportJob{}, false
	}
	return reportJob{
		reviewer:  a.key,
		author:    a.record.Parent,
		harness:   r,
		record:    a.record,
		home:      w.home,
		authorDir: w.st.Records[a.record.Parent].Dir,
		sessionID: a.sessionID,
		blockID:   a.block.id,
	}, true
}

func (j reportJob) id() string { return "report " + j.reviewer }

func (j reportJob) run(ctx context.Context, f *finder) finding {
	reply, whole := j.reply(ctx, f)
	if reply == "" {
		return finding{key: j.reviewer}
	}
	report := prereview.Parse(reply)
	// One screen of a reply may only not have reached the verdict yet.
	if !whole && report.Verdict == triage.VerdictUnclear {
		return finding{key: j.reviewer}
	}
	if err := prereview.WriteFindings(ctx, f.git, j.authorDir, reply); err != nil {
		f.warn(ctx, "keeping a pre-review's findings", "agent", j.author, "reviewer", j.reviewer, "err", err)
	} else {
		report.Nudge = prereview.Nudge(report)
	}
	return finding{key: j.reviewer, review: &reviewFinding{author: j.author, report: report}}
}

// reply is what the reviewer last said: all of it from its harness's own
// files, or else the one screen of it Rex can capture.
func (j reportJob) reply(ctx context.Context, f *finder) (reply string, whole bool) {
	conversation := j.record.SessionID
	if conversation == "" {
		q := harness.SessionQuery{Home: j.home, Dir: j.record.Dir, Began: j.record.Began.Time}
		found, _, err := j.harness.FindSessionID(ctx, q)
		if err != nil {
			f.warn(ctx, "finding a reviewer's conversation", "agent", j.reviewer, "err", err)
		}
		conversation = found
	}
	if j.harness.Replies != nil && conversation != "" {
		reply, ok, err := j.harness.FindReply(ctx, harness.ReplyQuery{Home: j.home, SessionID: conversation})
		if err != nil {
			f.warn(ctx, "reading a reviewer's reply", "agent", j.reviewer, "err", err)
		}
		if !ok {
			return "", true
		}
		return reply, true
	}
	screen, err := f.rex.Capture(ctx, j.sessionID, j.blockID)
	if err != nil {
		f.warn(ctx, "capturing a reviewer's screen", "agent", j.reviewer, "err", err)
	}
	return screen, false
}

// autoReviewJob asks for a pre-review of an agent that has just stopped.
type autoReviewJob struct {
	key     string
	starter PreReviewer
}

func (j autoReviewJob) id() string { return "pre-review " + j.key }

func (j autoReviewJob) run(ctx context.Context, f *finder) finding {
	started, err := j.starter.AutoPreReview(ctx, j.key)
	switch {
	case err != nil && started:
		f.warn(ctx, "started a pre-review, but not cleanly", "agent", j.key, "err", err)
	case err != nil:
		f.warn(ctx, "starting a pre-review", "agent", j.key, "err", err)
	case started:
		f.log.Info("started a pre-review", "agent", j.key)
	}
	return finding{key: j.key}
}

// queueReports reads the reply of each stopped reviewer whose author still
// waits on it. A reviewer's status can say it stopped before its harness
// has written the reply down, so one read that finds nothing is not the end.
func (w *watcher) queueReports() {
	for _, a := range w.agents {
		j, ok := w.reportJob(a)
		if ok && w.st.Entries[j.author].Review.Pending() && w.st.Entries[j.author].Review.Reviewer == j.reviewer {
			w.enqueue(j)
		}
	}
}

// queueTurnEnd queues what the end of a's turn calls for beyond finding
// pull requests: a reviewer's report, or with [pre_review] auto a
// pre-review of an agent that worked. worked is whether a was seen at
// work before it stopped: an agent first seen stopped, as after a watcher
// restart, is not pre-reviewed for it.
func (w *watcher) queueTurnEnd(a sighting, worked bool) {
	if j, ok := w.reportJob(a); ok {
		if w.st.Entries[j.author].Review.Awaits(j.reviewer) {
			w.enqueue(j)
		}
		return
	}
	if w.cfg.PreReview.Auto && w.prereviewer != nil && worked && a.launched && a.status.status.Finished() {
		w.enqueue(autoReviewJob{key: a.key, starter: w.prereviewer})
	}
}

// observeReviews gives up on each pending pre-review whose reviewer can no
// longer report.
func observeReviews(st *state.State, agents []sighting, now time.Time) {
	byKey := map[string]sighting{}
	for _, a := range agents {
		byKey[a.key] = a
	}
	for _, a := range agents {
		review := st.Entries[a.key].Review
		reviewer, ok := byKey[review.Reviewer]
		if !review.Pending() || !ok {
			continue
		}
		entry := st.Entries[reviewer.key]
		row := triage.Row{Agent: reviewer.triage(entry, nil), Entry: entry}
		st.EditEntry(a.key, func(e *triage.Entry) {
			e.ObserveReview(row, now)
		})
	}
}
