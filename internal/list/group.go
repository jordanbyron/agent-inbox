package list

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/theme"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// GroupBy is what the list splits Active into sections by: the config's
// `group_by` setting, until b picks another.
type GroupBy string

// The groupings the list offers.
const (
	GroupByStep    GroupBy = "step"
	GroupByRepo    GroupBy = "repo"
	GroupByHarness GroupBy = "harness"
	GroupByNone    GroupBy = "none"
)

type groupChoice struct {
	key   string
	by    GroupBy
	label string
}

var groupChoices = []groupChoice{
	{"s", GroupByStep, "next step"},
	{"r", GroupByRepo, "repository"},
	{"h", GroupByHarness, "harness"},
	{"n", GroupByNone, "nothing"},
}

// groupNames name a family's group by its root, as its children sit under
// it whatever they run in. A repository is named by its path, so two
// checkouts of one name stay apart.
var groupNames = map[GroupBy]func(family []snapshot.Row) string{
	GroupByRepo:    func(family []snapshot.Row) string { return projectPath(family[0]) },
	GroupByHarness: func(family []snapshot.Row) string { return cmp.Or(family[0].Harness, "claude") },
}

// Group sections, like pile sections, are names only the list uses. Each
// carries its grouping, so a fold of the claude harness isn't one of a
// repository called claude.
func groupSection(by GroupBy, name string) triage.Section {
	return triage.Section("group_" + string(by) + "_" + name)
}

func groupOf(section triage.Section) (by GroupBy, name string, ok bool) {
	rest, ok := strings.CutPrefix(string(section), "group_")
	if !ok {
		return "", "", false
	}
	kind, name, _ := strings.Cut(rest, "_")
	return GroupBy(kind), name, true
}

// groupTitle is the group's name as its heading says it: a repository's
// directory name, as its rows show a project.
func groupTitle(section triage.Section) (string, bool) {
	by, name, ok := groupOf(section)
	switch {
	case !ok:
		return "", false
	case name == "":
		return "no directory", true
	case by == GroupByRepo:
		return filepath.Base(name), true
	default:
		return name, true
	}
}

// fromActive reports whether the list made the section out of Active's
// rows, as a pile or a group.
func fromActive(section triage.Section) bool {
	_, _, group := groupOf(section)
	return group || isPile(section)
}

// grouped splits Active by the grouping in use. Only next steps move the
// agents at work, to Working; any other grouping leaves them where the
// watcher put them, so fold_working still decides whether they show.
func (m Model) grouped(snap snapshot.Snapshot) snapshot.Snapshot {
	if m.groupBy == GroupByStep {
		return dissolve(snap)
	}
	name, ok := groupNames[m.groupBy]
	if !ok {
		return snap
	}
	out := snap
	out.Sections = nil
	for _, sec := range snap.Sections {
		if sec.Name != triage.SectionActive {
			out.Sections = append(out.Sections, sec)
			continue
		}
		groups := make([]snapshot.Section, 0, len(sec.Rows))
		for _, g := range sec.Groups(name) {
			groups = append(groups, snapshot.Section{Name: groupSection(m.groupBy, g.Name), Rows: g.Rows})
		}
		// By title, so the groups hold still from one snapshot to the next,
		// with the unnamed one last.
		slices.SortStableFunc(groups, func(a, b snapshot.Section) int {
			_, an, _ := groupOf(a.Name)
			_, bn, _ := groupOf(b.Name)
			at, _ := groupTitle(a.Name)
			bt, _ := groupTitle(b.Name)
			return cmp.Or(cmp.Compare(btoi(an == ""), btoi(bn == "")), cmp.Compare(strings.ToLower(at), strings.ToLower(bt)), cmp.Compare(an, bn))
		})
		out.Sections = append(out.Sections, groups...)
	}
	return out
}

// narrowed keeps the one repository f chose, in every section.
func (m Model) narrowed(snap snapshot.Snapshot) snapshot.Snapshot {
	if m.only == "" {
		return snap
	}
	return snap.Keep(func(family []snapshot.Row) bool { return projectPath(family[0]) == m.only })
}

// toggleOnly narrows the list to the repository of the cursor's family,
// or shows every repository again.
func (m *Model) toggleOnly() {
	if m.only != "" {
		m.only = ""
		return
	}
	row, ok := m.selectedRow()
	if !ok {
		return
	}
	if m.only = projectPath(m.snap.Family(row.Key)[0]); m.only == "" {
		m.say("this agent has no directory to narrow the list to")
	}
}

type groupMenu struct {
	current GroupBy
}

func (d groupMenu) view(screenWidth, _ int) []string {
	var lines []string
	for _, c := range groupChoices {
		line := "  " + theme.KeyName(c.key) + "  " + c.label
		if c.by == d.current {
			line += theme.Dim(" · now")
		}
		lines = append(lines, line)
	}
	lines = append(lines, "", "  "+hint("esc", "cancel"))
	return box(" Group by ", lines, boxWidth(screenWidth, dialogWidth))
}

func (d groupMenu) press(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	if dismissed(msg) {
		m.dialog = nil
		return nil
	}
	for _, c := range groupChoices {
		if c.key == msg.String() {
			m.groupBy, m.dialog = c.by, nil
		}
	}
	return nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
