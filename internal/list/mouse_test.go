package list_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// lineOf is the screen line that first shows text.
func lineOf(t *testing.T, s *screen, text string) int {
	t.Helper()
	for y, line := range s.lines() {
		if strings.Contains(line, text) {
			return y
		}
	}
	t.Fatalf("no line shows %q", text)
	return -1
}

func (s *screen) click(y int, button tea.MouseButton) *screen {
	return s.send(tea.MouseClickMsg{X: 10, Y: y, Button: button}).finish()
}

func (s *screen) clickOn(t *testing.T, text string) *screen {
	t.Helper()
	return s.click(lineOf(t, s, text), tea.MouseLeft)
}

func TestClicks(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*screen) *screen
		on    string
		want  []string
	}{
		{name: "a click on a row shows its agent", on: "fix the login redirect loop", want: []string{"open b81e04"}},
		{name: "a click on a row's detail line shows the row above", on: "rm -rf node_modules", want: []string{"open b81e04"}},
		{name: "a click on a child shows the child", on: "queue names", want: []string{"open c4d9ab"}},
		{name: "a click on a section title does nothing", on: "NEEDS YOU"},
		{name: "a click on the header does nothing", on: "agent-inbox"},
		{name: "a click on the footer does nothing", on: "? help"},
		{
			name:  "a click lands on the row drawn there after scrolling",
			setup: func(s *screen) *screen { return s.press("G") },
			on:    "triage github issues",
			want:  []string{"open a6b7c8"},
		},
		{
			name:  "a click is ignored while a dialog is up",
			setup: func(s *screen) *screen { return s.press("s") },
			on:    "release notes for v2",
		},
		{
			name:  "a click is ignored while the filter is open",
			setup: func(s *screen) *screen { return s.press("/") },
			on:    "release notes for v2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, fixture(t), 100, 30)
			if tc.setup != nil {
				s = tc.setup(s)
			}
			s.clickOn(t, tc.on)
			want := tc.want
			if want == nil {
				want = []string{}
			}
			calls := s.actions.calls
			if calls == nil {
				calls = []string{}
			}
			require.Equal(t, want, calls)
		})
	}
}

func TestAClickSelectsTheRow(t *testing.T) {
	s := tall(t).clickOn(t, "migrate billing")
	require.Contains(t, s.selectedLine(), "migrate billing")
}

func TestAClickOnAFoldOpensIt(t *testing.T) {
	s := tall(t).clickOn(t, "… 3 settled")
	require.NotContains(t, s.frame(), "… 3 settled")
	require.Empty(t, s.actions.calls)
}

func TestARightClickDoesNothing(t *testing.T) {
	s := tall(t)
	s.click(lineOf(t, s, "migrate billing"), tea.MouseRight)
	require.Empty(t, s.actions.calls)
	require.Contains(t, s.selectedLine(), "release notes for v2")
}

func TestTheWheelMovesTheCursor(t *testing.T) {
	s := tall(t)
	wheel := func(button tea.MouseButton) { s.send(tea.MouseWheelMsg{Button: button}) }
	wheel(tea.MouseWheelDown)
	wheel(tea.MouseWheelDown)
	require.Contains(t, s.selectedLine(), "migrate billing")
	wheel(tea.MouseWheelUp)
	require.Contains(t, s.selectedLine(), "fix the login redirect loop")
}

func TestTheListAsksForTheMouse(t *testing.T) {
	require.Equal(t, tea.MouseModeCellMotion, tall(t).model.View().MouseMode)
}
