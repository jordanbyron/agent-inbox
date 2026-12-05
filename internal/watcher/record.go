package watcher

import (
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// recorder brings the state file up to date with what Rex shows. It keeps
// what it needs from one observation to the next: which agents were live
// and which were seen. Only the watcher's loop uses it.
type recorder struct {
	// live is nil until the first observation, which then also tidies up
	// after whatever closed while no watcher was running.
	live      map[string]bool
	seen      map[string]bool
	rechecked map[string]bool
	// snoozeClosed are the agents whose tabs the watcher closed for a
	// snooze and has not yet seen closed. They are shelved even if a wake
	// ended the snooze while the close was under way, so the wake reopens
	// them rather than losing them to a settle.
	snoozeClosed map[string]bool
}

// observation is one pass of the recorder over the state, made inside
// Store.Update and kept only if the update succeeds.
type observation struct {
	live    map[string]bool
	seen    map[string]bool
	recheck map[string]bool
	// closed are the agents seen closed.
	closed []string
}

// observe records the agents in st: each live agent's state, an
// acknowledgment for each one you are looking at, the pull requests found
// since last time, and what became of the agents whose block closed.
func (r *recorder) observe(st *state.State, agents []sighting, found []finding, now time.Time) observation {
	obs := observation{live: map[string]bool{}, seen: map[string]bool{}, recheck: map[string]bool{}}
	for _, a := range agents {
		if a.live() {
			obs.live[a.key] = true
		}
		if a.seen {
			obs.seen[a.key] = true
		}
	}

	adopt(st, agents)
	obs.closed = r.forgetClosed(st, obs.live, obs.recheck, now)
	// Counted as live, an agent to recheck is looked at again next time.
	for key := range obs.recheck {
		obs.live[key] = true
	}
	for _, f := range found {
		// A found agent whose block closed while its job ran is gone.
		if _, launched := st.Records[f.key]; f.key == "" || launched || obs.live[f.key] {
			f.mergeInto(st, now)
		}
	}
	for _, a := range agents {
		if !a.live() {
			continue
		}
		st.EditEntry(a.key, func(entry *triage.Entry) {
			entry.Observe(a.triage(*entry, st.EffectivePullRequests(a.key)), now)
		})
	}
	observeReviews(st, agents, now)
	for _, fam := range families(agents, st) {
		root := st.Entries[fam.root.key]
		settled := !fam.root.live() && !root.Shelved()
		if settled || root.Snooze.Kind != triage.SnoozeUntilPR {
			continue
		}
		prs := triagePulls(st.WatchablePullRequests(fam.root.key))
		st.EditEntry(fam.root.key, func(entry *triage.Entry) {
			entry.ObservePRs(prs, now)
		})
	}
	for _, a := range agents {
		if !a.live() || !a.seen {
			continue
		}
		st.EditEntry(a.key, func(entry *triage.Entry) {
			if !r.seen[a.key] || !entry.Acknowledged() {
				entry.Acknowledge(now)
			}
		})
	}
	return obs
}

// commit keeps what an observation saw, once its update is written.
func (r *recorder) commit(obs observation) {
	r.live, r.seen, r.rechecked = obs.live, obs.seen, nil
	for _, key := range obs.closed {
		delete(r.snoozeClosed, key)
	}
}

// closedForSnooze notes that the watcher closed these agents' tabs for a
// snooze.
func (r *recorder) closedForSnooze(keys []string) {
	if r.snoozeClosed == nil {
		r.snoozeClosed = map[string]bool{}
	}
	for _, key := range keys {
		r.snoozeClosed[key] = true
	}
}

// forgetClosed settles a launched agent whose block closed, or shelves it
// while its family is snoozed, and drops all that was kept for a found
// agent whose block closed: it is known only by that block, so nothing
// could bring it back. It returns every agent it found closed.
func (r *recorder) forgetClosed(st *state.State, live, recheck map[string]bool, now time.Time) (closedKeys []string) {
	closed := func(key string) bool { return r.live[key] && !live[key] }
	if r.live == nil {
		// At startup nothing is known of what was live, so whatever is
		// remembered and not live now closed while no watcher was running.
		closed = func(key string) bool { return !live[key] }
	}
	keys := slices.Concat(sortedKeys(st.Entries), sortedKeys(st.PullRequests), sortedKeys(st.Adopted))
	for _, key := range keys {
		if !closed(key) {
			continue
		}
		closedKeys = append(closedKeys, key)
		if _, launched := st.Records[key]; !launched {
			st.Forget(key)
			continue
		}
		entry := st.Entries[key]
		// An entry never observed is an agent still being started.
		if !entry.SettledAt.IsZero() || entry.Shelved() || entry.LastStatus == "" {
			continue
		}
		if r.snoozeClosed[key] || st.Entries[st.Root(key)].Snoozed(now) {
			st.EditEntry(key, func(entry *triage.Entry) {
				entry.Shelve(now)
			})
			continue
		}
		// A restore writes the state after it opens the new tab, so the
		// tab's events may not have reached the watcher yet.
		if !entry.RevivedAt.IsZero() && !r.rechecked[key] {
			recheck[key] = true
			continue
		}
		st.EditEntry(key, func(entry *triage.Entry) {
			entry.Settle(now)
		})
	}
	return closedKeys
}
