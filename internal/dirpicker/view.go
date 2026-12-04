package dirpicker

import (
	"errors"
	"io/fs"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/jordanbyron/agent-inbox/internal/editor"
	"github.com/jordanbyron/agent-inbox/internal/theme"
)

const maxNameWidth = 36

var (
	markerStyle = theme.Yellow.Bold(true)
	pickStyle   = theme.Cyan.Bold(true)
	focusedPick = theme.Cyan.Bold(true).Reverse(true)
)

var cursor = editor.Paint{Cursor: func(cell string) string { return lipgloss.NewStyle().Reverse(true).Render(cell) }}

// Row draws the chosen directory as the field's value in at most width
// columns.
func (p Picker) Row(width int, focused bool) string {
	text := theme.Truncate(theme.ShortenHome(p.chosen, p.home), width)
	if focused {
		return pickStyle.Render(text)
	}
	return text
}

// Lines draw the open picker in height rows of width columns: a title, the
// path being typed, and the list under it scrolled to keep the highlight in
// view.
func (p Picker) Lines(width, height int) []string {
	lines := []string{
		" " + theme.Plain.Bold(true).Render("Choose a directory"),
		"",
		"   " + p.text.Row(max(width-4, 1), cursor),
		"",
	}
	for _, line := range p.list(max(width-2, 1), height-len(lines)) {
		lines = append(lines, " "+line)
	}
	return lines[:min(len(lines), max(height, 0))]
}

func (p Picker) list(width, height int) []string {
	if height <= 0 {
		return nil
	}
	if p.listing.err != nil && p.listing.path == p.requested {
		return []string{theme.Dim(theme.Truncate(p.unreadable(), width))}
	}
	rows, at := p.rows(), p.highlight()
	if dir, fragment, ok := p.place(); ok && fragment != "" && len(rows) == 0 {
		return []string{theme.Dim(theme.Truncate("  nothing in "+theme.ShortenHome(dir, p.home)+" matches "+fragment, width))}
	}
	var lines []string
	atLine := -1
	nameWidth := 0
	for _, r := range rows {
		nameWidth = max(nameWidth, theme.Width(label(r)))
	}
	nameWidth = min(nameWidth, maxNameWidth, max(width-6, 1))
	for i, r := range rows {
		if i == 0 && r.recent {
			lines = append(lines, "  "+theme.Dim("recent"))
		}
		if i == at {
			atLine = len(lines)
		}
		lines = append(lines, line(r, i == at, nameWidth))
	}
	first := max(atLine-height+1, 0)
	shown := lines[first:min(first+height, len(lines))]
	if left := len(lines) - first - len(shown); left > 0 {
		more := "+" + strconv.Itoa(left) + " more"
		last := len(shown) - 1
		shown[last] = theme.Pad(shown[last], width-theme.Width(more)) + theme.Dim(more)
	}
	for i, line := range shown {
		shown[i] = theme.Truncate(line, width)
	}
	return shown
}

func label(r row) string {
	if r.here || r.recent {
		return r.name
	}
	return r.name + "/"
}

func line(r row, on bool, nameWidth int) string {
	name := theme.Pad(label(r), nameWidth)
	marker := "  "
	if on {
		marker, name = markerStyle.Render("▶")+" ", focusedPick.Render(name)
	}
	var notes []string
	if r.here {
		notes = append(notes, "this directory")
	}
	if r.repo {
		notes = append(notes, "git")
	}
	if len(notes) == 0 {
		return marker + name
	}
	return marker + name + "  " + theme.Dim(strings.Join(notes, "  "))
}

func (p Picker) unreadable() string {
	reason := p.listing.err
	if pathErr, ok := errors.AsType[*fs.PathError](reason); ok {
		reason = pathErr.Err
	}
	return "  can't read " + theme.ShortenHome(p.listing.dir, p.home) + ": " + reason.Error()
}

// Hints are the keys the footer offers while the picker is open, as pairs
// of a key and what it does.
func (p Picker) Hints() []string {
	return []string{"⏎", "use", "↑↓", "move", "→", "open", "←", "parent", "esc", "back"}
}
