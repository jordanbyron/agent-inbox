package verbs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/snoozetime"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// ErrNoOpenPR is returned when snoozing until-pr on an agent whose family
// owns no open pull request.
var ErrNoOpenPR = errors.New("no open pull request to wait on")

// ParseSnooze reads a snooze as typed: until-pr, until-woken, or anything
// snoozetime reads, such as 15m, 1h or tomorrow.
func ParseSnooze(text string, now time.Time) (triage.Snooze, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "until-woken":
		return triage.SnoozeForWoken(), nil
	case "until-pr":
		return triage.Snooze{Kind: triage.SnoozeUntilPR}, nil
	}
	until, ok := snoozetime.Parse(text, now)
	if !ok {
		return triage.Snooze{}, fmt.Errorf("can't read %q as a snooze: try 15m, 1h, tomorrow, fri 5pm, until-pr or until-woken", text)
	}
	return triage.SnoozeFor(until), nil
}

// Snooze hides the target's family until s. For an until-pr snooze it
// snapshots the family's open pull requests and returns them, or fails with
// ErrNoOpenPR when none are open.
func (in *Inbox) Snooze(ctx context.Context, t Target, s triage.Snooze) (Agent, []state.PullRequest, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, nil, err
	}
	top := rootAgent(st, target)
	var watched []state.PullRequest
	out, err := in.update(top, func(st *state.State) error {
		applied := s
		if s.Kind == triage.SnoozeUntilPR {
			open := st.WatchableOpenPRs(top.key)
			if len(open) == 0 {
				return ErrNoOpenPR
			}
			openTriage := make([]triage.PullRequest, len(open))
			for i, pr := range open {
				openTriage[i] = pr.Triage()
			}
			watched = open
			applied = triage.SnoozeForPRs(openTriage)
		}
		st.EditEntry(top.key, func(e *triage.Entry) {
			e.SetSnooze(applied)
		})
		return nil
	})
	return out, watched, err
}

// Wake ends the family's snooze, reopening its tab if the snooze closed
// it. On a launched agent with no block that the snooze didn't close, a
// settled row or a closed child, it restores that agent instead, as u does
// in the list; restored says which happened.
func (in *Inbox) Wake(ctx context.Context, t Target) (a Agent, restored bool, err error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, false, err
	}
	var parkErr error
	if target.launched {
		all, err := in.places(ctx)
		if err != nil {
			return Agent{}, false, err
		}
		_, running := all.placeOf(target)
		switch {
		case running:
		case st.Entries[target.key].Shelved():
			_, err := in.restore(ctx, target)
			if !agentRunning(err) {
				return Agent{}, false, err
			}
			parkErr = err
		default:
			a, err := in.restore(ctx, target)
			return a, agentRunning(err), err
		}
	}
	top := rootAgent(st, target)
	a, err = in.update(top, func(st *state.State) error {
		prs := st.FamilyPullRequests(top.key)
		st.EditEntry(top.key, func(e *triage.Entry) {
			e.Revive(triage.Agent{PullRequests: prs}, in.Now())
		})
		return nil
	})
	return a, false, errors.Join(parkErr, err)
}

// TogglePin pins the target's family, or unpins it, and reports which.
func (in *Inbox) TogglePin(ctx context.Context, t Target) (a Agent, pinned bool, err error) {
	a, err = in.editRoot(ctx, t, func(e *triage.Entry) {
		e.TogglePin(in.Now())
		pinned = e.Pinned()
	})
	return a, pinned, err
}

// Alias names the target's family, and an empty name clears the alias.
func (in *Inbox) Alias(ctx context.Context, t Target, name string) (Agent, error) {
	return in.editRoot(ctx, t, func(e *triage.Entry) {
		e.Alias = strings.TrimSpace(name)
	})
}

// Link sets the pull request that speaks for the target's family, typed as
// pulls.Link reads it, and empty input clears the link. It returns the
// link's URL.
func (in *Inbox) Link(ctx context.Context, t Target, input string) (a Agent, url string, err error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, "", err
	}
	top := rootAgent(st, target)
	var pr state.PullRequest
	if strings.TrimSpace(input) != "" {
		dir := top.record.Dir
		if !top.launched {
			dir = top.row.Dir
		}
		pr, err = pulls.Link(ctx, in.GH, dir, input)
		if err != nil {
			return Agent{}, "", fmt.Errorf("linking %s: %w", input, err)
		}
		url = pr.URL
	}
	a, err = in.update(top, func(st *state.State) error {
		st.LinkPullRequest(top.key, pr)
		return nil
	})
	return a, url, err
}

// Settle closes the tab of every member of the target's family and settles
// them. A found agent has nothing to restore it from, so once its tab is
// closed it is forgotten.
func (in *Inbox) Settle(ctx context.Context, t Target) (Agent, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, err
	}
	top := rootAgent(st, target)
	members := familyAgents(st, top)
	if err := in.closeBlocks(ctx, members); err != nil {
		return Agent{}, fmt.Errorf("settling %s: %w", top.key, err)
	}
	var a Agent
	err = in.Store.Update(func(st *state.State) error {
		a = describe(st, top)
		for _, m := range members {
			if _, ok := st.Records[m.key]; !ok {
				st.Forget(m.key)
				continue
			}
			st.EditEntry(m.key, func(e *triage.Entry) {
				e.Settle(in.Now())
			})
		}
		return nil
	})
	return a, err
}

func (in *Inbox) editRoot(ctx context.Context, t Target, fn func(*triage.Entry)) (Agent, error) {
	st, target, err := in.target(ctx, t)
	if err != nil {
		return Agent{}, err
	}
	top := rootAgent(st, target)
	return in.update(top, func(st *state.State) error {
		st.EditEntry(top.key, fn)
		return nil
	})
}

func (in *Inbox) update(a resolved, fn func(*state.State) error) (Agent, error) {
	var out Agent
	err := in.Store.Update(func(st *state.State) error {
		if err := stillThere(st, a); err != nil {
			return err
		}
		if err := fn(st); err != nil {
			return err
		}
		out = describe(st, a)
		return nil
	})
	return out, err
}

// stillThere catches a delete that landed between reading the state and
// writing it back, which would otherwise leave an entry with no record.
func stillThere(st *state.State, a resolved) error {
	if _, ok := st.Records[a.key]; a.launched && !ok {
		return fmt.Errorf("agent %s was deleted meanwhile", a.key)
	}
	return nil
}
