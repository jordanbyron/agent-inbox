package watcher

import (
	"context"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

// Reopener re-attaches a detached shelved agent, or resumes one whose block
// exited, once its family's snooze has ended. *verbs.Inbox is the real one.
type Reopener interface {
	Reopen(ctx context.Context, key string) error
}

// toShelve returns every snoozed family that still has tabs open out of
// sight, so their blocks are detached into the background until the snooze
// ends. Detaching leaves the program running, so working, starting and found
// agents can all be shelved right away; only a tab a Rex app is showing
// holds its family open (so peeking at a snoozed tab keeps it on screen).
func toShelve(agents []sighting, st *state.State, now time.Time) []closing {
	var out []closing
	for _, fam := range families(agents, st) {
		if !st.Entries[fam.root.key].Snoozed(now) {
			continue
		}
		var blocks, keys []string
		hold := false
		for _, a := range fam.members() {
			if !a.placed() {
				continue
			}
			blocks, keys = append(blocks, a.block.id), append(keys, a.key)
			hold = hold || a.seen
		}
		if hold || len(blocks) == 0 {
			continue
		}
		out = append(out, closing{root: fam.root.key, blocks: blocks, keys: keys, fate: fateShelve, reason: "it is snoozed"})
	}
	return out
}

// toReopen returns every shelved agent without a tab whose family's snooze
// has ended. A live detached agent can always be re-attached; one whose
// block exited can only be resumed if agent-inbox launched it.
func toReopen(agents []sighting, st *state.State, now time.Time) []string {
	var keys []string
	for _, a := range agents {
		if a.placed() || (!a.live() && !a.launched) || !st.Entries[a.key].Shelved() {
			continue
		}
		if !st.Entries[st.Root(a.key)].Snoozed(now) {
			keys = append(keys, a.key)
		}
	}
	return keys
}
