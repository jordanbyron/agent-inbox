package watcher

import (
	"context"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// typeNudges types each due pull request nudge into its agent's prompt,
// unsent, so you see what woke it and send it, or change it, yourself. A
// nudge is cleared before it is typed: one that failed is logged rather
// than typed twice.
func (w *watcher) typeNudges(ctx context.Context) {
	type due struct {
		agent sighting
		text  string
	}
	var nudges []due
	err := w.update(func(st *state.State) {
		nudges = nil
		for _, a := range w.agents {
			if !a.live() {
				continue
			}
			entry := st.Entries[a.key]
			text, ok := entry.NudgeDue(a.triage(entry, st.EffectivePullRequests(a.key)))
			if !ok {
				continue
			}
			st.EditEntry(a.key, func(e *triage.Entry) { e.Nudged() })
			nudges = append(nudges, due{agent: a, text: text})
		}
	})
	if err != nil {
		w.log.Error("clearing pull request nudges", "err", err)
		return
	}
	for _, n := range nudges {
		if err := w.rex.Send(ctx, n.agent.sessionID, n.agent.block.id, n.text); err != nil {
			w.log.Error("typing a pull request nudge", "agent", n.agent.key, "err", err)
			continue
		}
		w.log.Info("typed a pull request nudge", "agent", n.agent.key)
	}
}
