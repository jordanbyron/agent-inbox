package watcher

import (
	"context"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Reopener resumes a shelved agent in a new tab once its family's snooze
// has ended. *verbs.Inbox is the real one.
type Reopener interface {
	Reopen(ctx context.Context, key string) error
}

// toShelve returns every snoozed family whose live members have all stopped,
// so their tabs close until the snooze ends. Closing a tab ends the agent
// in it, so one at work or still starting holds its family open, as does
// a tab a Rex app is showing. Only a launched agent can be reopened, so a
// family with a found agent live in it keeps its tabs.
func toShelve(agents []sighting, st *state.State, now time.Time) []closing {
	var out []closing
	for _, fam := range families(agents, st) {
		if !st.Entries[fam.root.key].Snoozed(now) {
			continue
		}
		var blocks, keys []string
		hold := false
		for _, a := range fam.members() {
			if !a.live() {
				continue
			}
			blocks, keys = append(blocks, a.block.id), append(keys, a.key)
			hold = hold || !a.launched || a.seen || a.anyWorking() || a.status.status == triage.StatusStarting
		}
		if hold || len(blocks) == 0 {
			continue
		}
		out = append(out, closing{root: fam.root.key, blocks: blocks, keys: keys, fate: fateShelve, reason: "it is snoozed"})
	}
	return out
}

// toReopen returns every shelved agent whose family's snooze has ended.
func toReopen(agents []sighting, st *state.State, now time.Time) []string {
	var keys []string
	for _, a := range agents {
		if a.live() || !a.launched || !st.Entries[a.key].Shelved() {
			continue
		}
		if !st.Entries[st.Root(a.key)].Snoozed(now) {
			keys = append(keys, a.key)
		}
	}
	return keys
}
