package dirpicker

import (
	"errors"
	"io/fs"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/jordanbyron/agent-inbox/internal/editor"
	"github.com/jordanbyron/agent-inbox/internal/theme"
)

const maxNameWidth = 36

var pickStyle = theme.Cyan.Bold(true)

var cursor = editor.Paint{Cursor: func(cell string) string { return lipgloss.NewStyle().Reverse(true).Render(cell) }}

// Row draws the chosen directory as the field's value in at most width
// columns.
func (p Picker) Row(width int, focused bool) string {
	text := keepEnd(theme.ShortenHome(p.chosen, p.home), width)
	if focused {
		return pickStyle.Render(text)
	}
	return text
}

// StopLabels name the stops as the field shows them, each cut to width.
func (p Picker) StopLabels(width int) ([]string, int) {
	stops, at := p.Stops()
	labels := make([]string, len(stops))
	for i, stop := range stops {
		labels[i] = keepEnd(theme.ShortenHome(stop, p.home), width)
	}
	return labels, at
}

// keepEnd cuts path to width from the left a segment at a time, since its
// end names the repository.
func keepEnd(path string, width int) string {
	if theme.Width(path) <= width {
		return path
	}
	segments := strings.Split(path, "/")
	for i := 1; i < len(segments); i++ {
		if rest := "…/" + strings.Join(segments[i:], "/"); theme.Width(rest) <= width {
			return rest
		}
	}
	return "…" + ansi.TruncateLeft(path, theme.Width(path)-width+1, "")
}

// Input draws the path being typed in the open picker.
func (p Picker) Input(width int) string {
	return p.text.Row(max(width, 1), cursor)
}

// List draws the open picker's rows in at most height rows of width
// columns, scrolled to keep the highlight in view. The highlight takes
// accent's color, so the picker matches what holds it.
func (p Picker) List(width, height int, accent lipgloss.Style) []string {
	if height <= 0 {
		return nil
	}
	accent = accent.Bold(true)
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
	// A recent path may take the width but for its git note; a name in
	// the directory stops sooner, so one long name doesn't push the notes
	// of the rest away.
	nameWidth = max(min(nameWidth, width-2-len("  git")), 1)
	for i, r := range rows {
		recentBefore := i > 0 && rows[i-1].recent
		switch {
		case r.recent && !recentBefore:
			lines = append(lines, "  "+theme.Dim("recent"))
		case !r.recent && recentBefore:
			lines = append(lines, "  "+theme.Dim("in "+theme.ShortenHome(p.listing.dir, p.home)))
		}
		if i == at {
			atLine = len(lines)
		}
		w := nameWidth
		if !r.recent {
			w = min(nameWidth, maxNameWidth)
		}
		lines = append(lines, line(r, i == at, w, accent))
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

func line(r row, on bool, nameWidth int, accent lipgloss.Style) string {
	name := theme.Truncate(label(r), nameWidth)
	if r.recent {
		name = keepEnd(label(r), nameWidth)
	}
	pad := strings.Repeat(" ", max(nameWidth-theme.Width(name), 0))
	marker := "  "
	if on {
		marker, name = accent.Render("▶")+" ", accent.Reverse(true).Render(name)
	}
	name += pad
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
// of a key and what it does. Enter is left out while it has nothing to
// take.
func (p Picker) Hints() []string {
	hints := []string{"↑↓", "move", "→", "open", "←", "parent", "esc", "back"}
	if p.highlight() >= 0 {
		hints = append([]string{"⏎", "use"}, hints...)
	}
	return hints
}
