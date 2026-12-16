package watcher

import (
	"path/filepath"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// family is a root agent and every agent it started, however deep.
type family struct {
	root sighting
	// children preserve the order of the agents slice (key order).
	children []sighting
}

func (f family) members() []sighting {
	return append([]sighting{f.root}, f.children...)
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
func families(agents []sighting, st *state.State) []family {
	byKey := map[string]sighting{}
	for _, a := range agents {
		byKey[a.key] = a
	}
	var order []string
	children := map[string][]sighting{}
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
// split leaves nothing else to tie the two. It decides once Rex says where
// the found agent works. With no such agent in the tab, or two, it is left
// on its own, so moving it into a tab later doesn't hand it over, and it
// goes back to being on its own when the agent that took it closes, rather
// than follow it into a closed row or pass to whichever agent is left.
func adopt(st *state.State, agents []sighting) {
	live := map[string]bool{}
	for _, a := range agents {
		if a.live() {
			live[a.key] = true
		}
	}
	for _, a := range agents {
		if a.launched || !a.live() {
			continue
		}
		if parent, decided := st.Adopted[a.key]; decided {
			if parent != "" && !live[parent] {
				st.Adopt(a.key, "")
			}
			continue
		}
		if !a.placed() || a.dir() == "" {
			continue
		}
		var adopters []string
		for _, l := range agents {
			if l.launched && l.placed() && l.sessionID == a.sessionID && l.block.windowID == a.block.windowID && within(a.dir(), l.dir()) {
				adopters = append(adopters, l.key)
			}
		}
		if len(adopters) == 1 {
			st.Adopt(a.key, adopters[0])
		} else {
			st.Adopt(a.key, "")
		}
	}
}

// within reports whether dir is parent or under it. Rex gives a process's
// directory with symlinks resolved (macOS's /tmp is /private/tmp), and a
// record keeps the path it was started with, so both are resolved first.
func within(dir, parent string) bool {
	if parent == "" {
		return false
	}
	rel, err := filepath.Rel(realPath(parent), realPath(dir))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}
