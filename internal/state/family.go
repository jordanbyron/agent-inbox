package state

import (
	"cmp"
	"maps"
	"slices"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Parent is the launched agent that started key or adopted it, or "" when
// there is none.
func (s *State) Parent(key string) string {
	parent := s.Records[key].Parent
	if _, launched := s.Records[key]; !launched {
		parent = s.Adopted[key]
	}
	if _, ok := s.Records[parent]; !ok {
		return ""
	}
	return parent
}

// Root follows key's parents as far as they go among s.Records. A missing
// record or a loop leaves key as its own root.
func (s *State) Root(key string) string {
	seen := map[string]bool{key: true}
	cur := key
	for {
		parent := s.Parent(cur)
		if parent == "" {
			return cur
		}
		if seen[parent] {
			return key
		}
		seen[parent] = true
		cur = parent
	}
}

// Family returns every member of key's family, root first, then descendants
// sorted by Began ascending and key ascending, adopted agents last. A key
// with no parent and no descendants is a family of one.
func (s *State) Family(key string) []string {
	root := s.Root(key)
	var children []string
	for _, k := range s.launchedAndAdopted() {
		if k != root && s.Root(k) == root {
			children = append(children, k)
		}
	}
	s.sortDescendants(children)
	return append([]string{root}, children...)
}

// Families returns all launched families sorted by root key ascending, each
// slice root first with descendants ordered as Family orders them.
func (s *State) Families() [][]string {
	var roots []string
	children := map[string][]string{}
	for _, k := range s.launchedAndAdopted() {
		root := s.Root(k)
		if root == k {
			if _, launched := s.Records[k]; launched {
				roots = append(roots, root)
			}
			continue
		}
		children[root] = append(children[root], k)
	}
	slices.Sort(roots)
	out := make([][]string, 0, len(roots))
	for _, root := range roots {
		kids := children[root]
		s.sortDescendants(kids)
		out = append(out, append([]string{root}, kids...))
	}
	return out
}

func (s *State) launchedAndAdopted() []string {
	keys := slices.Collect(maps.Keys(s.Records))
	for k := range s.Adopted {
		if _, launched := s.Records[k]; !launched {
			keys = append(keys, k)
		}
	}
	return keys
}

// sortDescendants orders adopted agents after launched ones: with no start
// time, they would otherwise come before the agents that adopted them.
func (s *State) sortDescendants(keys []string) {
	slices.SortFunc(keys, func(a, b string) int {
		_, aLaunched := s.Records[a]
		_, bLaunched := s.Records[b]
		if aLaunched != bLaunched {
			if aLaunched {
				return -1
			}
			return 1
		}
		if c := s.Records[a].Began.Compare(s.Records[b].Began.Time); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
}

// Name returns key's alias if set, else its record's label.
func (s *State) Name(key string) string {
	return cmp.Or(s.Entries[key].Alias, s.Records[key].Label())
}

// Adopt takes the found agent key into the family of parent, a launched
// agent, or with parent "" leaves it on its own.
func (s *State) Adopt(key, parent string) {
	if s.Adopted == nil {
		s.Adopted = map[string]string{}
	}
	s.Adopted[key] = parent
}

// Forget removes key from Records, Entries, PullRequests and Adopted.
func (s *State) Forget(key string) {
	delete(s.Adopted, key)
	delete(s.Records, key)
	delete(s.Entries, key)
	delete(s.PullRequests, key)
	delete(s.Diffs, key)
}

// DiffBlocks returns the rexdiff blocks remembered for keys.
func (s *State) DiffBlocks(keys []string) []string {
	var blocks []string
	for _, key := range keys {
		if block, ok := s.Diffs[key]; ok {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

// EditEntry runs fn on key's triage entry and stores the result back.
func (s *State) EditEntry(key string, fn func(*triage.Entry)) {
	if s.Entries == nil {
		s.Entries = map[string]triage.Entry{}
	}
	e := s.Entries[key]
	fn(&e)
	s.Entries[key] = e
}
