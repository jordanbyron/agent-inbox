package verbs

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Restore resumes a launched agent with no block in a new tab, with the
// same label and in the same directory, and clears its settle; one a
// snooze closed comes back still snoozed. It acts on the target itself, so
// a closed child comes back on its own.
func (in *Inbox) Restore(ctx context.Context, t Target) (Agent, error) {
	_, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, err
	}
	if !target.launched {
		return Agent{}, fmt.Errorf("%s was found running in Rex, not started by agent-inbox, so there is nothing to restore it from", target.key)
	}
	all, err := in.places(ctx)
	if err != nil {
		return Agent{}, err
	}
	if _, running := all.placeOf(target); running {
		return Agent{}, fmt.Errorf("%s is already running", target.record.Label())
	}
	return in.restore(ctx, target)
}

// Open shows the target's own tab, restoring it first when it is a launched
// agent with no tab. A Rex app's refusal comes back as Rex worded it.
func (in *Inbox) Open(ctx context.Context, t Target) (Agent, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, err
	}
	all, err := in.places(ctx)
	if err != nil {
		return Agent{}, err
	}
	if p, running := all.placeOf(target); running {
		return describe(st, target), in.Rex.Show(ctx, p.SessionID, p.BlockID)
	}
	if !target.launched {
		return Agent{}, fmt.Errorf("%s has no block to show", target.key)
	}
	a, started, err := in.resume(ctx, target)
	if !agentRunning(err) {
		return Agent{}, err
	}
	return a, errors.Join(err, in.Rex.Show(ctx, started.SessionID, started.BlockID))
}

// Reopen resumes an agent whose tab closed while its family was snoozed,
// once the snooze has ended. It is the watcher's to call, from a state it
// read earlier, so it checks again first: an agent no longer shelved, back
// in a tab, or whose family was snoozed again since, is left alone.
func (in *Inbox) Reopen(ctx context.Context, key string) error {
	st, err := in.Store.Read()
	if err != nil {
		return err
	}
	a := memberAgent(st, key)
	if !a.launched || !st.Entries[key].Shelved() || st.Entries[st.Root(key)].Snoozed(in.Now()) {
		return nil
	}
	all, err := in.places(ctx)
	if err != nil {
		return err
	}
	if _, running := all.placeOf(a); running {
		return nil
	}
	_, err = in.restore(ctx, a)
	return err
}

func (in *Inbox) restore(ctx context.Context, a resolved) (Agent, error) {
	out, _, err := in.resume(ctx, a)
	return out, err
}

// resume never starts the agent anywhere but its own directory: a harness
// resumed elsewhere would find no conversation, or the wrong one. A shelved
// agent comes back as it was; any other comes back revived. Its new tab
// gets the parked inbox as Start's does; when only that fails, the agent
// and its tab come back along with the error.
func (in *Inbox) resume(ctx context.Context, a resolved) (Agent, rex.Started, error) {
	rec := a.record
	r, ok := in.Config.Harnesses.Named(rec.Harness)
	if !ok {
		return Agent{}, rex.Started{}, fmt.Errorf("restoring %s: no harness named %q", rec.Label(), rec.Harness)
	}
	if _, err := os.Stat(rec.Dir); err != nil {
		what := "directory"
		if rec.Worktree != "" {
			what = "worktree"
		}
		return Agent{}, rex.Started{}, fmt.Errorf("restoring %s: its %s %s is gone", rec.Label(), what, rec.Dir)
	}
	sessionID := rec.SessionID
	if sessionID == "" {
		found, ok, err := r.FindSessionID(ctx, harness.SessionQuery{Home: in.Home, Dir: rec.Dir, Began: rec.Began.Time})
		if err != nil {
			return Agent{}, rex.Started{}, fmt.Errorf("restoring %s: %w", rec.Label(), err)
		}
		if ok {
			sessionID = found
		}
	}
	opts := rex.StartOptions{
		SessionID:   rec.RexSession,
		Command:     r.ResumeArgs(harness.Values{SessionID: sessionID, Name: rec.Name, Dir: rec.Dir}),
		Dir:         rec.Dir,
		BlockLabel:  rex.AgentLabel(a.key),
		WindowLabel: rec.Label(),
	}
	started, err := in.Rex.Start(ctx, opts)
	// The session it ran in may have been closed since; a new one beats
	// refusing.
	if errors.Is(err, rex.ErrNotFound) && opts.SessionID != "" {
		opts.SessionID = ""
		started, err = in.Rex.Start(ctx, opts)
	}
	if err != nil {
		return Agent{}, rex.Started{}, fmt.Errorf("restoring %s in Rex: %w", rec.Label(), err)
	}

	var out Agent
	err = in.Store.Update(func(st *state.State) error {
		if err := stillThere(st, a); err != nil {
			return err
		}
		rec := st.Records[a.key]
		rec.SessionID = sessionID
		rec.RexSession = started.SessionID
		st.Records[a.key] = rec
		st.EditEntry(a.key, func(e *triage.Entry) {
			if e.Shelved() {
				e.Unshelve()
				return
			}
			e.Revive(triage.Agent{PullRequests: st.FamilyPullRequests(a.key)}, in.Now())
		})
		out = describe(st, a)
		return nil
	})
	if err != nil {
		return Agent{}, rex.Started{}, err
	}
	return out, started, in.park(ctx, started, rec.Label())
}
