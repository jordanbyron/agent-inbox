package snapshot

// Group is the rows of a section that share a name.
type Group struct {
	Name string
	Rows []Row
}

// Groups splits the section's rows by the name each family is given, a
// family whole, each group keeping the section's order. The groups come in
// the order the section first reaches them.
func (s Section) Groups(name func(family []Row) string) []Group {
	var groups []Group
	at := map[string]int{}
	for _, f := range familiesOf(s.Rows) {
		n := name(f.members)
		i, ok := at[n]
		if !ok {
			i = len(groups)
			at[n] = i
			groups = append(groups, Group{Name: n})
		}
		groups[i].Rows = append(groups[i].Rows, f.members...)
	}
	return groups
}

// Keep keeps the families keep says to, whole, in their sections.
func (s Snapshot) Keep(keep func(family []Row) bool) Snapshot {
	out := s
	out.Sections = nil
	for _, sec := range s.Sections {
		kept := Section{Name: sec.Name, Rows: []Row{}}
		for _, f := range familiesOf(sec.Rows) {
			if keep(f.members) {
				kept.Rows = append(kept.Rows, f.members...)
			}
		}
		out.Sections = append(out.Sections, kept)
	}
	return out
}
