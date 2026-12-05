package newagent

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// part is one of the three picks the runner is made of. A model belongs to
// a harness and an effort to a model, so they are chosen as one.
type part int

const (
	partHarness part = iota
	partModel
	partEffort
)

var partNames = [...]string{"harness", "model", "effort"}

type runnerPicks struct {
	parts             [3]*choice
	startedThenRecent []Runner
	open              bool
	column            part
}

func newRunnerPicks() runnerPicks {
	return runnerPicks{parts: [3]*choice{{}, {}, {}}}
}

func (m Model) runnerNow() Runner {
	return Runner{
		Harness: m.harness().Name,
		Model:   m.runner.parts[partModel].value(),
		Effort:  m.runner.parts[partEffort].value(),
	}
}

func (m Model) columns() []part {
	var out []part
	if len(m.opts.Harnesses) > 1 {
		out = append(out, partHarness)
	}
	for _, p := range []part{partModel, partEffort} {
		if len(m.runner.parts[p].values) > 1 {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) recentRunners(recent []Runner) []Runner {
	out := []Runner{m.runnerNow()}
	for _, r := range recent {
		if m.offers(r) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

func (m Model) offers(r Runner) bool {
	h, ok := m.opts.Harnesses.Named(r.Harness)
	return ok && offered(h.Choices.Model, r.Model) && offered(h.Choices.Effort, r.Effort)
}

func offered(values []string, value string) bool {
	if len(values) == 0 {
		return value == ""
	}
	return slices.Contains(values, value)
}

func (m *Model) use(r Runner) {
	m.runner.parts[partHarness].choose(r.Harness)
	m.chooseHarness()
	m.runner.parts[partModel].choose(r.Model)
	m.runner.parts[partEffort].choose(r.Effort)
}

// stepRunners lists the runners once each by what they name, so the
// default and the model it stands for, picked by name, are one stop.
func (m Model) stepRunners() ([]Runner, int) {
	key := func(r Runner) string { return r.Harness + "\x00" + m.runnerBrief(r) }
	var list []Runner
	seen := map[string]bool{}
	for _, r := range m.runner.startedThenRecent {
		if !seen[key(r)] {
			seen[key(r)] = true
			list = append(list, r)
		}
	}
	now := m.runnerNow()
	if at := slices.IndexFunc(list, func(r Runner) bool { return key(r) == key(now) }); at >= 0 {
		return list, at
	}
	return append([]Runner{now}, list...), 0
}

func (m *Model) stepRunner(delta int) {
	list, at := m.stepRunners()
	m.use(list[((at+delta)%len(list)+len(list))%len(list)])
}

// openRunner opens the drawer on the model, since the harness changes
// least.
func (m *Model) openRunner() {
	columns := m.columns()
	if len(columns) == 0 {
		return
	}
	m.runner.open, m.runner.column = true, columns[0]
	if slices.Contains(columns, partModel) {
		m.runner.column = partModel
	}
}

func (m *Model) pressRunner(key string) tea.Cmd {
	switch key {
	case "ctrl+c":
		return m.cancel()
	case "ctrl+s", "ctrl+o":
		m.runner.open = false
		return m.submit(key == "ctrl+o")
	case "enter", "esc":
		m.runner.open = false
	case "tab", "shift+tab":
		m.runner.open = false
		m.move(map[string]int{"tab": 1, "shift+tab": -1}[key])
	case "left", "h":
		m.moveColumn(-1)
	case "right", "l":
		m.moveColumn(1)
	case "up", "k":
		m.stepPart(-1)
	case "down", "j", "space":
		m.stepPart(1)
	}
	return nil
}

func (m *Model) moveColumn(delta int) {
	columns := m.columns()
	i := slices.Index(columns, m.runner.column) + delta
	if i >= 0 && i < len(columns) {
		m.runner.column = columns[i]
	}
}

func (m *Model) stepPart(delta int) {
	m.runner.parts[m.runner.column].step(delta)
	if m.runner.column == partHarness {
		m.chooseHarness()
		if !slices.Contains(m.columns(), m.runner.column) {
			m.runner.column = partHarness
		}
	}
}
