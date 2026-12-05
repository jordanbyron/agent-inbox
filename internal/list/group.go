package list

import (
	"cmp"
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
// it whatever they run in.
var groupNames = map[GroupBy]func(family []snapshot.Row) string{
	GroupByRepo:    func(family []snapshot.Row) string { return projectName(family[0]) },
	GroupByHarness: func(family []snapshot.Row) string { return cmp.Or(family[0].Harness, "claude") },
}

// Group sections, like pile sections, are names only the list uses.
func groupSection(name string) triage.Section {
	return triage.Section("group_" + name)
}

func groupName(section triage.Section) (string, bool) {
	return strings.CutPrefix(string(section), "group_")
}

// fromActive reports whether the list made the section out of Active's
// rows, as a pile or a group.
func fromActive(section triage.Section) bool {
	_, group := groupName(section)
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
		for _, g := range sec.Groups(name) {
			out.Sections = append(out.Sections, snapshot.Section{Name: groupSection(g.Name), Rows: g.Rows})
		}
	}
	return out
}

// narrowed keeps the one repository f chose, in every section.
func (m Model) narrowed(snap snapshot.Snapshot) snapshot.Snapshot {
	if m.only == "" {
		return snap
	}
	return snap.Keep(func(family []snapshot.Row) bool { return projectName(family[0]) == m.only })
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
	if m.only = projectName(m.snap.Family(row.Key)[0]); m.only == "" {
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
