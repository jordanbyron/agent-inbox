package verbs

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/prereview"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

// PreReviewRequest is how a pre-review is started. Each empty field falls
// back to the config's [pre_review], and the harness then to the author's.
type PreReviewRequest struct {
	Harness string
	Model   string
	Effort  string
	Show    bool
}

// PreReview starts a second agent in the target's directory, with a new
// conversation and its harness's read-only mode, to review the target's
// changes, and returns that reviewer. It joins the target's family as its
// child and takes the place of any earlier reviewer, whose tab it closes.
// Aimed at a reviewer, it reviews that reviewer's author again. When only
// parking the inbox or showing the tab fails, the reviewer is running and
// returned along with the error.
func (in *Inbox) PreReview(ctx context.Context, t Target, req PreReviewRequest) (Agent, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, err
	}
	if target.record.Reviewer {
		target = memberAgent(st, target.record.Parent)
	}
	a, _, err := in.preReview(ctx, st, target, req, false)
	return a, err
}

// AutoPreReview starts a pre-review of the agent's changes as PreReview
// does, if the agent has just stopped with work that has not been
// pre-reviewed, and reports whether it did. It is the watcher's to call
// with [pre_review] auto on, and starts nothing for a reviewer or an agent
// one started, for a snoozed family, or past max_rounds.
func (in *Inbox) AutoPreReview(ctx context.Context, key string) (bool, error) {
	st, err := in.Store.Read()
	if err != nil {
		return false, err
	}
	target := memberAgent(st, key)
	if !target.launched || reviewerInLine(st, key) || st.Entries[st.Root(key)].Snoozed(in.Now()) {
		return false, nil
	}
	_, started, err := in.preReview(ctx, st, target, PreReviewRequest{}, true)
	return started, err
}

func reviewerInLine(st *state.State, key string) bool {
	seen := map[string]bool{}
	for ; key != "" && !seen[key]; key = st.Parent(key) {
		seen[key] = true
		if st.Records[key].Reviewer {
			return true
		}
	}
	return false
}

func (in *Inbox) preReview(ctx context.Context, st *state.State, author resolved, req PreReviewRequest, auto bool) (Agent, bool, error) {
	name := cmp.Or(st.Name(author.key), author.key)
	if !author.launched {
		return Agent{}, false, fmt.Errorf("%s was found running in Rex, not started by agent-inbox, so it has no family for a reviewer to join", name)
	}
	all, err := in.places(ctx)
	if err != nil {
		return Agent{}, false, err
	}
	place, running := all.placeOf(author)
	stopped, err := in.stopped(author.key)
	if err != nil {
		return Agent{}, false, err
	}
	entry := st.Entries[author.key]
	switch {
	case auto && (!running || !stopped || entry.Review.Pending()):
		return Agent{}, false, nil
	case !running:
		return Agent{}, false, fmt.Errorf("%s has no tab: restore it before pre-reviewing it", name)
	case !stopped:
		return Agent{}, false, fmt.Errorf("%s is still working: pre-review it once it stops", name)
	case entry.Review.Pending():
		return Agent{}, false, fmt.Errorf("%s is already being pre-reviewed by %s", name, st.Name(entry.Review.Reviewer))
	}
	changes, err := prereview.Survey(ctx, in.Git, author.record.Dir)
	if auto && (errors.Is(err, prereview.ErrNoChanges) || (err == nil && !entry.AutoReviewDue(changes.Fingerprint, in.Config.PreReview.MaxRounds))) {
		return Agent{}, false, nil
	}
	if err != nil {
		return Agent{}, false, fmt.Errorf("pre-reviewing %s: %w", name, err)
	}
	r, err := in.harness(cmp.Or(req.Harness, in.Config.PreReview.Harness, author.record.Harness))
	if err != nil {
		return Agent{}, false, err
	}

	rec := state.Record{
		Harness:    r.Name,
		Name:       "pre-review: " + name,
		Dir:        author.record.Dir,
		Parent:     author.key,
		Reviewer:   true,
		RexSession: place.SessionID,
		Began:      unixtime.At(in.Now()),
	}
	if r.TakesSessionID() {
		rec.SessionID = harness.NewSessionID()
	}
	id, err := in.addRecord(rec)
	if err != nil {
		return Agent{}, false, err
	}
	forget := func(err error) error {
		return undone(err, in.Store.Update(func(st *state.State) error {
			st.Forget(id)
			return nil
		}))
	}
	started, err := in.Rex.Start(ctx, rex.StartOptions{
		SessionID: place.SessionID,
		Command: r.StartArgs(harness.Values{
			SessionID:   rec.SessionID,
			Name:        rec.Name,
			Model:       cmp.Or(req.Model, in.Config.PreReview.Model),
			Effort:      cmp.Or(req.Effort, in.Config.PreReview.Effort),
			Permissions: r.ReviewPermissions,
			Prompt:      prereview.Prompt(changes),
			Dir:         rec.Dir,
		}),
		Dir:         rec.Dir,
		BlockLabel:  rex.AgentLabel(id),
		WindowLabel: rec.Name,
	})
	if err != nil {
		return Agent{}, false, forget(fmt.Errorf("starting %s in Rex: %w", rec.Name, err))
	}

	// The last round's reviewer goes only now, with the new one running,
	// and before its record does, so the watcher never meets its tab
	// without one.
	var closeErr error
	replaced := entry.Review.Reviewer
	if !st.Records[replaced].Reviewer {
		replaced = ""
	}
	if p, ok := all.byLabel[rex.AgentLabel(replaced)]; ok && replaced != "" {
		_, closeErr = rex.CloseAll(ctx, in.Rex, all.all, []string{p.BlockID})
	}
	err = in.Store.Update(func(st *state.State) error {
		if err := stillThere(st, author); err != nil {
			return err
		}
		if replaced != "" {
			st.Forget(replaced)
		}
		st.EditEntry(author.key, func(e *triage.Entry) {
			e.BeginReview(id, changes.Fingerprint, auto, in.Config.PreReview.Hold, in.Now())
		})
		return nil
	})
	if err != nil {
		closeErr := in.Rex.CloseWindow(ctx, started.SessionID, started.WindowID)
		return Agent{}, false, forget(undone(err, closeErr))
	}
	errs := []error{closeErr, prereview.RemoveFindings(author.record.Dir)}
	errs = append(errs, in.park(ctx, started, rec.Name))
	if req.Show {
		errs = append(errs, in.Rex.Show(ctx, started.SessionID, started.BlockID))
	}
	return Agent{Key: id, Name: rec.Name, Launched: true}, true, errors.Join(errs...)
}

// stopped reports whether the watcher last saw the agent between turns.
// One it has not listed yet is taken to be.
func (in *Inbox) stopped(key string) (bool, error) {
	snap, err := in.snapshot()
	if err != nil {
		return false, err
	}
	row, ok := snap.Find(key)
	return !ok || (row.Status != triage.StatusWorking && row.Status != triage.StatusStarting), nil
}

// Findings returns what the latest pre-review of the target said, in full.
// Aimed at a reviewer, it returns what that reviewer's author was told.
func (in *Inbox) Findings(ctx context.Context, t Target) (Agent, string, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, "", err
	}
	if target.record.Reviewer {
		target = memberAgent(st, target.record.Parent)
	}
	a := describe(st, target)
	findings, ok, err := prereview.ReadFindings(target.record.Dir)
	if err != nil {
		return Agent{}, "", err
	}
	if !ok {
		return Agent{}, "", fmt.Errorf("%s has no pre-review findings", a.Name)
	}
	return a, findings, nil
}
