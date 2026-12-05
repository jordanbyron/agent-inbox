package list

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jordanbyron/agent-inbox/internal/theme"
)

// sheetEntry is one line of the cheat sheet.
type sheetEntry struct {
	keys, help string
}

// sheet pairs up the bindings in keys.go and leaves out R and U, which the
// pill offers when they apply. A new binding belongs here too.
var sheet = []sheetEntry{
	{"j/k", "move"},
	{"gg/G", "top / bottom"},
	{"^d/^u", "half page"},
	{"^f/^b", "page"},
	{"⇥/⇧⇥", "section"},
	{"⏎/l", "show"},
	{"n", "new agent"},
	{"t", "pin"},
	{"s", "snooze"},
	{"u", "wake"},
	{"a", "alias"},
	{"x", "settle"},
	{"^x", "delete"},
	{"o", "open PR"},
	{"y", "copy PR"},
	{"P", "link PR"},
	{"za", "fold"},
	{"zo/zc", "open / close fold"},
	{"/", "filter"},
	{"b", "group by"},
	{"f", "only this repo"},
}

const sheetKeyWidth = 7

// cheatSheet lists every key, sized to the pane, with the version in its
// title for a pane too narrow for the footer to show it.
type cheatSheet struct {
	version string
	modal   bool
}

// view lays the entries out in as few columns as the screen's height
// allows, and drops the ones that fit in no column.
func (d cheatSheet) view(screenWidth, screenHeight int) []string {
	entries := append(slices.Clip(sheet), sheetEntry{"esc", "clear filter"}, sheetEntry{"q", "quit"})
	if d.modal {
		entries = append(slices.Clip(sheet), sheetEntry{"esc", "close"})
	}
	cells := make([]string, len(entries))
	cellWidth := 0
	for i, e := range entries {
		cells[i] = " " + theme.KeyName(theme.Pad(e.keys, sheetKeyWidth)) + theme.Dim(e.help)
		cellWidth = max(cellWidth, theme.Width(cells[i]))
	}
	// The borders, a blank line and the close hint take four rows.
	rows := max(screenHeight-4, 1)
	columns := max((len(cells)+rows-1)/rows, 1)
	columns = max(min(columns, (screenWidth-4)/(cellWidth+1)), 1)
	rows = min(rows, (len(cells)+columns-1)/columns)
	var lines []string
	for r := range rows {
		var row []string
		for c := range columns {
			if i := c*rows + r; i < len(cells) {
				row = append(row, theme.Pad(cells[i], cellWidth))
			}
		}
		lines = append(lines, strings.Join(row, " "))
	}
	lines = append(lines, "", " "+hint("?", "close"))
	title := " Help "
	if d.version != "" {
		title += "· " + d.version + " "
	}
	fit := max(columns*(cellWidth+1)-1, theme.Width(title)) + 4
	return box(title, lines, boxWidth(screenWidth, fit))
}

func (d cheatSheet) press(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	if dismissed(msg) || msg.String() == "?" {
		m.dialog = nil
	}
	return nil
}
