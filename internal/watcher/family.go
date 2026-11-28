package watcher

import (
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
