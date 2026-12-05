package list

import (
	"maps"
	"slices"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// Pile sections, like sectionTab, are names only the list uses.
func pileSection(p triage.Pile) triage.Section {
	return triage.Section("pile_" + string(p))
}

func isPile(section triage.Section) bool {
	return strings.HasPrefix(string(section), "pile_")
}

// The watcher still writes one Active section, so a snapshot reads the same
// to every version of the list.
func dissolve(snap snapshot.Snapshot) snapshot.Snapshot {
	out := snap
	out.Sections = nil
	var atWork []snapshot.Row
	for _, sec := range snap.Sections {
		switch sec.Name {
		case triage.SectionActive:
			for _, p := range sec.Piles() {
				if p.Name == triage.PileWorking {
					atWork = p.Rows
					continue
				}
				out.Sections = append(out.Sections, snapshot.Section{Name: pileSection(p.Name), Rows: p.Rows})
			}
		case triage.SectionWorking:
			out.Sections = append(out.Sections, snapshot.Section{Name: sec.Name, Rows: slices.Concat(atWork, sec.Rows)})
			atWork = nil
		default:
			out.Sections = append(out.Sections, sec)
		}
	}
	if len(atWork) > 0 {
		out.Sections = append(out.Sections, snapshot.Section{Name: triage.SectionWorking, Rows: atWork})
	}
	return out
}

// The list can't read fold_working, but only with it on does the watcher
// put anyone in Working, so Working starts folded just then, as before.
func (m Model) opened() map[triage.Section]bool {
	open := map[triage.Section]bool{triage.SectionWorking: !m.watcherFoldedWork()}
	for _, sec := range m.shown().Sections {
		if fromActive(sec.Name) {
			open[sec.Name] = true
		}
	}
	maps.Copy(open, m.expanded)
	return open
}

func (m Model) watcherFoldedWork() bool {
	return slices.ContainsFunc(m.snap.Sections, func(sec snapshot.Section) bool {
		return sec.Name == triage.SectionWorking && len(sec.Rows) > 0
	})
}
