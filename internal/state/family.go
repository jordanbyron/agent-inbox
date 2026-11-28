package state

import (
	"cmp"
	"slices"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Root follows key's parents as far as they go among s.Records. A missing
// record or a loop leaves key as its own root.
func (s *State) Root(key string) string {
	if _, ok := s.Records[key]; !ok {
		return key
	}
	seen := map[string]bool{key: true}
	cur := key
	for {
		parent := s.Records[cur].Parent
		if parent == "" {
			return cur
		}
		if _, ok := s.Records[parent]; !ok {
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
// sorted by Began ascending and key ascending. A key not in Records is a
// family of one.
func (s *State) Family(key string) []string {
	if _, ok := s.Records[key]; !ok {
		return []string{key}
	}
	root := s.Root(key)
	var children []string
	for k := range s.Records {
		if k != root && s.Root(k) == root {
			children = append(children, k)
		}
	}
	s.sortDescendants(children)
	return append([]string{root}, children...)
}

// Families returns all launched families sorted by root key ascending, each
// slice root first with descendants sorted by Began ascending and key
// ascending.
func (s *State) Families() [][]string {
	var roots []string
	children := map[string][]string{}
	for k := range s.Records {
		root := s.Root(k)
		if root == k {
			roots = append(roots, root)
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

func (s *State) sortDescendants(keys []string) {
	slices.SortFunc(keys, func(a, b string) int {
		if c := s.Records[a].Began.Compare(s.Records[b].Began); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
}

// Name returns key's alias if set, else its record's label.
func (s *State) Name(key string) string {
	return cmp.Or(s.Entries[key].Alias, s.Records[key].Label())
}

// Forget removes key from Records, Entries and PullRequests.
func (s *State) Forget(key string) {
	delete(s.Records, key)
	delete(s.Entries, key)
	delete(s.PullRequests, key)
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
