package newagent

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jordanbyron/agent-inbox/internal/editor"
	"github.com/jordanbyron/agent-inbox/internal/theme"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

const (
	labelWidth    = 12
	valueColumn   = 3 + labelWidth + 1
	minPromptRows = 3
	menuRows      = 6
	maxNameWidth  = 36
	placeholder   = "What should this agent do?"
)

var (
	// The cursor inverts the cell it sits on: a bar between cells would
	// push everything after it a column to the right.
	cursor   = editor.Paint{Cursor: painter(lipgloss.NewStyle().Reverse(true)), Chip: painter(chipStyle)}
	noCursor = editor.Paint{Chip: painter(chipStyle)}

	chipStyle   = theme.Cyan.Bold(true)
	markerStyle = theme.Yellow.Bold(true)
	pickStyle   = theme.Cyan.Bold(true)
	focusedPick = theme.Cyan.Bold(true).Reverse(true)
	startStyle  = theme.Green.Bold(true)
)

func painter(style lipgloss.Style) func(string) string {
	return func(text string) string { return style.Render(text) }
}

// View draws the form across the whole of its layer.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if m.dir.IsOpen() {
		return m.screen(m.dir.Lines(m.width, m.height-len(m.footer())))
	}
	rows, gaps := m.promptLayout()
	lines := []string{m.title()}
	if gaps > 1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.promptBox(rows)...)
	lines = append(lines, m.menuLines(min(menuRows, m.height-len(m.footer())-len(lines)))...)
	if gaps > 0 {
		lines = append(lines, "")
	}
	fields := m.fields()[1:]
	for _, key := range fields {
		// Start stands apart from the fields when there is a row to spare.
		if key == fieldStart && len(lines)+2 <= m.height-len(m.footer()) {
			lines = append(lines, "")
		}
		lines = append(lines, m.fieldLine(key))
	}
	return m.screen(lines)
}

// screen fits lines to the layer above the footer.
func (m Model) screen(lines []string) string {
	footer := m.footer()
	body := max(m.height-len(footer), 0)
	lines = lines[:min(len(lines), body)]
	for len(lines) < body {
		lines = append(lines, "")
	}
	for i, line := range lines {
		lines[i] = theme.Pad(line, m.width)
	}
	return strings.Join(append(lines, footer...), "\n")
}

// promptLayout shares out the rows the fields leave: first a gap under the
// prompt, then one under the title, then the rest to the prompt as it grows,
// short of the rows an open slash menu needs.
func (m Model) promptLayout() (rows, gaps int) {
	spare := m.height - 3 - len(m.footer()) - (len(m.fields()) - 1) - minPromptRows
	gaps = min(max(spare, 0), 2)
	limit := max(minPromptRows+spare-gaps-min(len(m.menu()), menuRows), 1)
	return min(max(m.prompt.Rows(m.promptWidth()), minPromptRows), limit), gaps
}

func (m Model) promptWidth() int {
	return max(m.width-6, 1)
}

func (m Model) title() string {
	if m.confirmDiscard {
		return " " + theme.Red.Bold(true).Render("Discard this prompt? (y/n)")
	}
	if m.confirmTrust != "" {
		question := fmt.Sprintf("%s doesn't trust %s. Trust it? (y/n)", m.result.Harness, theme.ShortenHome(m.confirmTrust, m.opts.Home))
		return " " + theme.Yellow.Bold(true).Render(theme.Truncate(question, max(m.width-1, 1)))
	}
	return " " + theme.Cyan.Bold(true).Render("▌ New agent")
}

func (m Model) promptBox(rows int) []string {
	focused := m.focus == fieldPrompt
	// The box is the form's one frame, so it lights only while it has focus.
	edge := theme.Faint
	switch {
	case focused && m.invalid:
		edge = theme.Red
	case focused:
		edge = theme.Cyan
	}
	inner := m.promptWidth()
	paint := noCursor
	if focused {
		paint = cursor
	}
	text, hidden := m.prompt.View(inner, rows, paint)
	if m.prompt.Empty() {
		text = []string{theme.Dim(placeholder)}
		if focused {
			text[0] = cursor.Cursor(" ") + text[0]
		}
	}
	marker, label := edge.Render("─"), theme.Dim(" Prompt ")
	switch {
	case focused && m.invalid:
		marker, label = theme.Red.Bold(true).Render("✗"), theme.Red.Bold(true).Render(" Prompt ")
	case focused:
		marker, label = markerStyle.Render("▶"), theme.Plain.Bold(true).Render(" Prompt ")
	}
	more := ""
	if hidden > 0 {
		more = theme.Dim(" ↑ " + strconv.Itoa(hidden) + " more ")
	}
	fill := max(m.width-4-1-theme.Width(label)-theme.Width(more), 0)
	out := []string{" " + edge.Render("╭") + marker + label + edge.Render(strings.Repeat("─", fill)) + more + edge.Render("╮")}
	for i := range rows {
		line := ""
		if i < len(text) {
			line = text[i]
		}
		// A wrapped row keeps its trailing space, which may run one column
		// past the text into the margin.
		out = append(out, " "+edge.Render("│")+" "+theme.Pad(line, inner+1)+edge.Render("│"))
	}
	return append(out, " "+edge.Render("╰"+strings.Repeat("─", max(m.width-4, 0))+"╯"))
}

// menuLines keep the pick in view, and count what is cut on the last row
// rather than spend a row of their own on it.
func (m Model) menuLines(room int) []string {
	items := m.menu()
	if len(items) == 0 || room <= 0 {
		return nil
	}
	pick := m.picked()
	first := max(pick-room+1, 0)
	shown := items[first:min(first+room, len(items))]
	more := ""
	if left := len(items) - first - len(shown); left > 0 {
		more = "  +" + strconv.Itoa(left) + " more"
	}
	nameWidth := 0
	for _, c := range shown {
		nameWidth = max(nameWidth, theme.Width(c.String()))
	}
	nameWidth = min(nameWidth, maxNameWidth)
	var out []string
	for i, c := range shown {
		on := first+i == pick
		last := i == len(shown)-1
		marker, name, desc := "  ", pickStyle.Render(theme.Pad(c.String(), nameWidth)), theme.Faint
		if on {
			marker, name, desc = markerStyle.Render("▶")+" ", focusedPick.Render(theme.Pad(c.String(), nameWidth)), theme.Plain
		}
		room := m.width - 4 - nameWidth - 3
		if last {
			room -= theme.Width(more)
		}
		line := "   " + marker + name + "  " + desc.Render(theme.Truncate(c.Description, room))
		if last && more != "" {
			line = theme.Pad(line, m.width-1-theme.Width(more)) + theme.Dim(more)
		}
		out = append(out, line)
	}
	return out
}

func (m Model) fieldLine(key fieldKey) string {
	if key == fieldStart {
		return m.startButton()
	}
	focused := m.focus == key
	marker, label := " ", theme.Dim(theme.Pad(fieldLabels[key], labelWidth))
	value := m.fieldValue(key, max(m.width-valueColumn-1, 1))
	switch {
	case focused && m.invalid:
		marker, label = theme.Red.Bold(true).Render("✗"), theme.Red.Bold(true).Render(theme.Pad(fieldLabels[key], labelWidth))
		value = theme.Red.Render(ansi.Strip(value))
	case focused:
		marker, label = markerStyle.Render("▶"), theme.Plain.Bold(true).Render(theme.Pad(fieldLabels[key], labelWidth))
	}
	return " " + marker + " " + label + " " + value
}

// startButton keeps its brackets in both states, so it reads as a button
// on a terminal without color. Away from it, it names the key that
// presses it from anywhere.
func (m Model) startButton() string {
	if m.focus == fieldStart {
		return " " + markerStyle.Render("▶") + " " + startStyle.Reverse(true).Render("[ Start ]")
	}
	return "   " + startStyle.Render("[ Start ]") + theme.Dim("  ^S")
}

func (m Model) fieldValue(key fieldKey, width int) string {
	focused := m.focus == key
	paint := noCursor
	if focused {
		paint = cursor
	}
	switch key {
	case fieldName:
		if m.name.Empty() {
			hint := theme.Dim(theme.Truncate(worktree.NameFromPrompt(m.prompt.Expand(m.mention)), width-1))
			if focused {
				return paint.Cursor(" ") + hint
			}
			return hint
		}
		return m.name.Row(width, paint)
	case fieldDir:
		return m.dir.Row(width, focused)
	}
	c := m.choices[key]
	if key == fieldWorktree && c.value() == "yes" {
		row := choiceRow(c, width)
		if !focused {
			row = c.label(c.pick)
		}
		return theme.Truncate(row+theme.Dim("  on branch "+m.branch()), width)
	}
	if !focused {
		// A row away from focus shows only its pick, so the focused row is
		// the one with choices on it, and a pick left on the harness's
		// default dims, so what was changed stands out.
		pick := theme.Truncate(c.label(c.pick), width)
		if c.value() == "default" {
			return theme.Dim(pick)
		}
		return pick
	}
	return choiceRow(c, width)
}

// branch is the branch a worktree would be made on, as worktree.Create
// names it, short of the -2 it adds when the name is taken.
func (m Model) branch() string {
	name := strings.TrimSpace(m.name.String())
	if name == "" {
		name = worktree.NameFromPrompt(m.prompt.Expand(m.mention))
	}
	return strings.ReplaceAll(cmp.Or(m.opts.WorktreeBranch, "{name}"), "{name}", worktree.Slug(name))
}

// choiceRow marks the pick with brackets as well as color, so it reads on
// a terminal without color. A row too long for width scrolls to the pick.
func choiceRow(c *choice, width int) string {
	items := make([]string, len(c.values))
	for i := range c.values {
		items[i] = " " + c.label(i) + " "
		if i == c.pick {
			items[i] = "[" + c.label(i) + "]"
		}
	}
	first, last := 0, len(items)
	for first < c.pick && spanWidth(items[first:c.pick+1], first > 0, false) > width {
		first++
	}
	for last > c.pick+1 && spanWidth(items[first:last], first > 0, last < len(items)) > width {
		last--
	}
	var parts []string
	if first > 0 {
		parts = append(parts, theme.Dim("…"))
	}
	for i := first; i < last; i++ {
		if i == c.pick {
			parts = append(parts, focusedPick.Render(items[i]))
		} else {
			parts = append(parts, theme.Dim(items[i]))
		}
	}
	if last < len(items) {
		parts = append(parts, theme.Dim("…"))
	}
	return theme.Truncate(strings.Join(parts, " "), width)
}

func spanWidth(items []string, before, after bool) int {
	w := theme.Width(strings.Join(items, " "))
	if before {
		w += 2
	}
	if after {
		w += 2
	}
	return w
}

// problemRows is the most rows a problem wraps to: a failed start's error
// is often git's, a sentence or two, and its end says what went wrong.
const problemRows = 4

// footer is one row of hints, or the rows a problem wraps to.
func (m Model) footer() []string {
	if m.problem != "" && !m.confirmDiscard && m.confirmTrust == "" {
		text := strings.Join(strings.Fields(m.problem), " ")
		wrapped := strings.Split(ansi.Wrap(text, max(m.width-3, 1), ""), "\n")
		if len(wrapped) > problemRows {
			wrapped = wrapped[:problemRows]
			wrapped[problemRows-1] = theme.Truncate(wrapped[problemRows-1]+" …", m.width-3)
		}
		lines := make([]string, len(wrapped))
		for i, line := range wrapped {
			lead := "  "
			if i == 0 {
				lead = theme.Red.Bold(true).Render("✗ ")
			}
			lines[i] = theme.Pad(" "+lead+theme.Red.Render(line), m.width)
		}
		return lines
	}
	var text string
	switch {
	case m.confirmDiscard:
		text = m.hints("y", "discard", "esc", "keep editing")
	case m.confirmTrust != "":
		text = m.hints("y", "trust & start", "n", "start without", "esc", "keep editing")
	case m.dir.IsOpen():
		text = m.hints(m.dir.Hints()...)
	case len(m.menu()) > 0:
		text = m.hints("↑↓", "choose", "⇥ ⏎", "pick", "esc", "close")
	default:
		text = m.keyHints()
	}
	return []string{theme.Pad(" "+text, m.width)}
}

func (m Model) keyHints() string {
	// Start leads, where a narrow layer won't cut it off.
	pairs := []string{"^S", "start"}
	switch {
	case m.focus == fieldDir && m.dir.HasRecent():
		pairs = append(pairs, "⏎", "browse", "← →", "recent")
	case m.focus == fieldDir:
		pairs = append(pairs, "⏎", "browse")
	case m.focus == fieldStart:
		pairs = []string{"⏎", "start"}
	case m.focus == fieldPrompt:
		pairs = append(pairs, "⏎", "newline", "^V", "image")
	case m.buffer() == nil:
		pairs = append(pairs, "← →", "change")
	}
	pairs = append(pairs, "^O", "start & show", "esc", "cancel", "⇥", "next")
	return m.hints(pairs...)
}

// hints leaves out whole hints from the end that the footer has no room
// for, rather than cut one off partway.
func (m Model) hints(pairs ...string) string {
	out := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		next := theme.Hint(pairs[i], pairs[i+1])
		if out != "" {
			next = "  " + next
		}
		if theme.Width(out+next) > m.width-2 {
			break
		}
		out += next
	}
	return out
}
