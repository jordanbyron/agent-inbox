package watcher

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

// closing is an agent's block auto-settle closes, and why.
type closing struct {
	key       string
	sessionID string
	windowID  string
	blockID   string
	reason    string
}

// toAutoSettle returns the blocks to close for every family whose work has
// landed. Only a launched root can settle its family: a found agent has no
// start time, so none of its pull requests can be known to be its own.
func toAutoSettle(agents []agent, st *state.State, now time.Time) []closing {
	var out []closing
	for _, fam := range families(agents, st) {
		members := fam.members()
		root := fam.root
		// anyWorking catches a block whose root is blocked while a
		// sub-agent record in the same block is still working; triage only
		// sees the rolled-up blocked status.
		if !root.launched || !root.live() || slices.ContainsFunc(members, agent.anyWorking) {
			continue
		}
		shown := false
		var prs []state.PullRequest
		for _, a := range members {
			prs = append(prs, st.EffectivePullRequests(a.key)...)
			shown = shown || a.seen
		}
		tf, _ := fam.triage(st)
		if !tf.ShouldAutoSettle(now, shown) {
			continue
		}
		reason := "its pull requests resolved: " + resolved(prs)
		for _, a := range members {
			if a.live() {
				out = append(out, closing{key: a.key, sessionID: a.sessionID, windowID: a.block.windowID, blockID: a.block.id, reason: reason})
			}
		}
	}
	return out
}

// resolved names the resolved pull requests, as in "#912 merged".
func resolved(prs []state.PullRequest) string {
	var names []string
	seen := map[string]bool{}
	for _, pr := range prs {
		if pr.ResolvedAt.IsZero() || seen[pr.URL] {
			continue
		}
		seen[pr.URL] = true
		names = append(names, fmt.Sprintf("#%d %s", pr.Number, strings.ToLower(string(pr.State))))
	}
	return strings.Join(names, ", ")
}
