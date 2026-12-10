package watcher

import (
	"context"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
)

// statusJob infers OSC 7501 status records for a live launched agent whose
// harness does not report them to Rex natively. Once Rex reports any record
// of its own for the block, statusJob stops running and native records win.
type statusJob struct {
	key       string
	app       string
	home      string
	dir       string
	sessionID string
	began     time.Time
	sessions  harness.SessionFinder
	status    harness.StatusFinder
}

func (w *watcher) statusJob(a sighting) (statusJob, bool) {
	if !a.live() || !a.launched || len(a.block.records) > 0 {
		return statusJob{}, false
	}
	r, ok := w.cfg.Harnesses.Named(a.harness)
	if !ok || r.Status == nil {
		return statusJob{}, false
	}
	return statusJob{
		key:       a.key,
		app:       r.App,
		home:      w.home,
		dir:       a.dir(),
		sessionID: a.record.SessionID,
		began:     a.record.Began.Time,
		sessions:  r.Sessions,
		status:    r.Status,
	}, true
}

func (j statusJob) id() string { return "status " + j.key }

func (j statusJob) run(ctx context.Context, f *finder) finding {
	sessionID := j.sessionID
	learnedSession := ""
	if sessionID == "" && j.sessions != nil {
		found, ok, err := j.sessions.FindSessionID(ctx, harness.SessionQuery{
			Home:  j.home,
			Dir:   j.dir,
			Began: j.began,
		})
		if err != nil {
			f.warn(ctx, "finding an agent's session", "agent", j.key, "err", err)
		} else if ok {
			sessionID = found
			learnedSession = found
		}
	}
	records, err := j.status.FindStatus(ctx, harness.StatusQuery{
		Home:      j.home,
		Dir:       j.dir,
		SessionID: sessionID,
		Began:     j.began,
	})
	if err != nil {
		f.warn(ctx, "inferring an agent's status", "agent", j.key, "err", err)
		return finding{key: j.key, sessionID: learnedSession}
	}
	out := make([]rex.StatusRecord, len(records))
	for i, rec := range records {
		out[i] = rex.StatusRecord{
			ID:           rec.ID,
			State:        rec.State,
			Kind:         rec.Kind,
			App:          j.app,
			EffectiveApp: j.app,
			Title:        rec.Title,
			Msg:          rec.Msg,
		}
	}
	return finding{key: j.key, sessionID: learnedSession, hasStatus: true, status: out}
}
