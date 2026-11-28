package watcher

import (
	"path/filepath"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// family is a root agent and every agent it started, however deep.
type family struct {
	root agent
	// children preserve the order of the agents slice (key order).
	children []agent
}

func (f family) members() []agent {
	return append([]agent{f.root}, f.children...)
}

// triage builds the triage.Family and per-member triage.Row slice for f.
func (f family) triage(st *state.State) (triage.Family, []triage.Row) {
	members := f.members()
	triaged := make([]triage.Row, len(members))
	for i, a := range members {
		entry := st.Entries[a.key]
		triaged[i] = triage.Row{Agent: a.triage(entry, st.EffectivePullRequests(a.key)), Entry: entry}
	}
	return triage.Family{Root: triaged[0], Children: triaged[1:]}, triaged
}

// families groups agents under their roots in st. An agent whose root is
// missing from agents heads its own family rather than disappearing.
func families(agents []agent, st *state.State) []family {
	byKey := map[string]agent{}
	for _, a := range agents {
		byKey[a.key] = a
	}
	var order []string
	children := map[string][]agent{}
	for _, a := range agents {
		root := st.Root(a.key)
		if _, ok := byKey[root]; !ok {
			root = a.key
		}
		if root == a.key {
			order = append(order, root)
			continue
		}
		children[root] = append(children[root], a)
	}
	out := make([]family, 0, len(order))
	for _, key := range order {
		out = append(out, family{root: byKey[key], children: children[key]})
	}
	return out
}

// adopt takes each found agent into the family of the launched agent in
// whose tab and directory it works: a sub-agent opened with a plain Rex
// split leaves nothing else to tie the two. With two such agents in the tab
// it is left on its own, and once taken it stays.
func adopt(st *state.State, agents []agent) {
	for _, a := range agents {
		if _, taken := st.Adopted[a.key]; taken || a.launched || !a.live() || a.dir() == "" {
			continue
		}
		var adopters []string
		for _, l := range agents {
			if l.launched && l.live() && l.sessionID == a.sessionID && l.block.windowID == a.block.windowID && within(a.dir(), l.dir()) {
				adopters = append(adopters, l.key)
			}
		}
		if len(adopters) == 1 {
			st.Adopt(a.key, adopters[0])
		}
	}
}

func within(dir, parent string) bool {
	rel, err := filepath.Rel(parent, dir)
	return parent != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
