package watcher

import (
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// fate is what becomes of an agent whose tab the watcher closed.
type fate int

const (
	fateSettle fate = iota + 1
	fateShelve
)

// recorder brings the state file up to date with what Rex shows. It keeps
// what it needs from one observation to the next: which agents were live
// and which were seen. Only the watcher's loop uses it.
type recorder struct {
	// live is nil until the first observation, which then also tidies up
	// after whatever closed while no watcher was running.
	live map[string]bool
	seen map[string]bool
	// fates are the agents whose tabs the watcher closed and has not yet
	// seen closed. A shelve holds even if a wake ended the snooze while the
	// close was under way, so the wake reopens the tab rather than lose it.
	fates map[string]fate
}

// observation is one pass of the recorder over the state, made inside
// Store.Update and kept only if the update succeeds.
type observation struct {
	live map[string]bool
	seen map[string]bool
	// closed are the agents seen closed.
	closed []string
}

// observe records the agents in st: each live agent's state, an
// acknowledgment for each one you are looking at, the pull requests found
// since last time, and what became of the agents whose block closed.
func (r *recorder) observe(st *state.State, agents []sighting, found []finding, harnesses harness.Set, now time.Time) observation {
	obs := observation{live: map[string]bool{}, seen: map[string]bool{}}
	for _, a := range agents {
		if a.live() {
			obs.live[a.key] = true
		}
		if a.seen {
			obs.seen[a.key] = true
		}
	}

	adopt(st, agents)
	obs.closed = r.recordClosed(st, obs.live, now)
	for _, f := range found {
		// A found agent whose block closed while its job ran is gone.
		if _, launched := st.Records[f.key]; f.key == "" || launched || obs.live[f.key] {
			f.mergeInto(st)
		}
	}
	for _, a := range agents {
		if !a.live() {
			continue
		}
		if a.launched && a.status.title != "" && !hasTitleFinder(harnesses, a.harness) {
			if rec, ok := st.Records[a.key]; ok && rec.Title != a.status.title {
				rec.Title = a.status.title
				st.Records[a.key] = rec
			}
		}
		st.EditEntry(a.key, func(entry *triage.Entry) {
			entry.Observe(a.triage(*entry, st.EffectivePullRequests(a.key)), now)
		})
	}
	for _, fam := range families(agents, st) {
		if st.Entries[fam.root.key].Snooze.Kind != triage.SnoozeUntilPR {
			continue
		}
		prs := state.TriagePullRequests(st.WatchablePullRequests(fam.root.key))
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
	r.live, r.seen = obs.live, obs.seen
	for _, key := range obs.closed {
		delete(r.fates, key)
	}
}

// closedFor notes that the watcher closed these agents' tabs, to settle or
// shelve them.
func (r *recorder) closedFor(f fate, keys []string) {
	if r.fates == nil {
		r.fates = map[string]fate{}
	}
	for _, key := range keys {
		r.fates[key] = f
	}
}

// recordClosed records what became of each agent seen closed. One whose tab
// the watcher closed meets its fate. Any other launched agent is shelved
// while its family is snoozed, and otherwise stays where it was, listed as
// closed. A found agent is known only by its block, so nothing could bring
// it back, and all that was kept for it is dropped. It returns every agent
// it found closed.
func (r *recorder) recordClosed(st *state.State, live map[string]bool, now time.Time) (closedKeys []string) {
	// A fate counts once the agent is seen without a tab, even a child
	// whose own tab had closed before the watcher closed its family's.
	closed := func(key string) bool { return !live[key] && (r.live[key] || r.fates[key] != 0) }
	if r.live == nil {
		// At startup nothing is known of what was live, so whatever is
		// remembered and not live now closed while no watcher was running.
		closed = func(key string) bool { return !live[key] }
	}
	keys := slices.Concat(sortedKeys(st.Entries), sortedKeys(st.PullRequests), sortedKeys(st.Adopted), sortedKeys(r.fates))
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
		if !entry.SettledAt.IsZero() {
			continue
		}
		switch {
		case r.fates[key] == fateSettle:
			st.EditEntry(key, func(entry *triage.Entry) {
				entry.Settle(now)
			})
		case entry.Shelved():
		// An agent never observed is still being started, so a snooze
		// leaves it be.
		case r.fates[key] == fateShelve, entry.LastStatus != "" && st.Entries[st.Root(key)].Snoozed(now):
			st.EditEntry(key, func(entry *triage.Entry) {
				entry.Shelve(now)
			})
		}
	}
	return closedKeys
}

// hasTitleFinder reports whether the named harness reads titles of its own.
// Harnesses without one persist their OSC 7501 title into the record so
// settled and shelved rows keep it after their pane closes.
func hasTitleFinder(harnesses harness.Set, name string) bool {
	r, ok := harnesses.Named(name)
	return ok && r.Titles != nil
}
