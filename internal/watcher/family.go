package watcher

import "github.com/jordanbyron/agent-inbox/internal/state"

// family is a root agent and every agent it started, however deep. An
// agent whose parent is not among the agents heads a family of its own.
type family struct {
	root agent
	// children are in key order.
	children []agent
}

func (f family) members() []agent {
	return append([]agent{f.root}, f.children...)
}

// families groups agents, which are in key order, under their roots.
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
