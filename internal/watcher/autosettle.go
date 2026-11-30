package watcher

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

// settling is a family auto-settle closes: the blocks of its live members,
// and why.
type settling struct {
	root   string
	blocks []string
	reason string
}

// toAutoSettle returns every family whose work has landed. Only a launched
// root can settle its family: a found agent has no start time, so none of
// its pull requests can be known to be its own.
func toAutoSettle(agents []sighting, st *state.State, now time.Time) []settling {
	var out []settling
	for _, fam := range families(agents, st) {
		members := fam.members()
		root := fam.root
		// anyWorking catches a block whose root is blocked while a
		// sub-agent record in the same block is still working; triage only
		// sees the rolled-up blocked status.
		if !root.launched || !root.live() || slices.ContainsFunc(members, sighting.anyWorking) {
			continue
		}
		shown := false
		var prs []state.PullRequest
		var blocks, keys []string
		for _, a := range members {
			keys = append(keys, a.key)
			if a.launched {
				prs = append(prs, st.EffectivePullRequests(a.key)...)
			}
			if a.live() {
				blocks = append(blocks, a.block.id)
			}
			shown = shown || a.seen
		}
		tf, _ := fam.triage(st)
		if !tf.ShouldAutoSettle(now, shown) {
			continue
		}
		blocks = append(blocks, st.DiffBlocks(keys)...)
		out = append(out, settling{root: root.key, blocks: blocks, reason: "its pull requests resolved: " + resolved(prs)})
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
