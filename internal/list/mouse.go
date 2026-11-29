package list

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// click shows the agent under the pointer, as Enter would, or opens the
// fold there. A dialog or an open filter takes the keys, so it takes the
// mouse too.
func (m *Model) click(mouse tea.Mouse) tea.Cmd {
	if m.dialog != nil || m.filtering || mouse.Button != tea.MouseLeft {
		return nil
	}
	at, ok := m.stopAt(mouse.Y)
	if !ok {
		return nil
	}
	m.choose(m.stops(), slices.Index(m.stops(), at))
	return m.activate()
}

func (m *Model) wheel(mouse tea.Mouse) {
	if m.dialog != nil || m.filtering {
		return
	}
	switch mouse.Button {
	case tea.MouseWheelUp:
		m.move(-1)
	case tea.MouseWheelDown:
		m.move(1)
	}
}

// stopAt is the stop drawn on screen line y. The header takes the first
// line, and a row's detail line belongs to the row above it.
func (m Model) stopAt(y int) (stop, bool) {
	if y < 1 || y > m.page() {
		return stop{}, false
	}
	body := m.body(m.shown())
	i := m.top + y - 1
	if i >= len(body) {
		return stop{}, false
	}
	for i > 0 && body[i].detail {
		i--
	}
	at := body[i].stop
	return at, at != stop{}
}
