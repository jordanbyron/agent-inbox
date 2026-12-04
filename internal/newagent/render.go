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
	// A wide layer keeps a column a sentence can be read across, centered,
	// rather than stretch the prompt into a billboard.
	maxColumn      = 96
	minPromptRows  = 3
	maxPromptRows  = 16
	menuRows       = 6
	maxNameWidth   = 36
	maxTokenWidth  = 40
	gutterWidth    = 3
	labelWidth     = 12
	placeholder    = "What should this agent do?"
	placeholderAid = "/ for commands · paste or drop a file to attach it"
)

// View draws the form across the whole of its layer.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) palette() palette {
	return paletteFor(identityOf(m.harness().App), m.dark)
}

func (m Model) accent() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(m.palette().accent)
}

func (m Model) column() (int, int) {
	width := max(min(m.width-4, maxColumn), 1)
	return max((m.width-width)/2, 1), width
}

func (m Model) render() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	left, width := m.column()
	body := m.height - len(m.footer())
	launch := m.launch(width)
	margin := topMargin(m.height)
	room := max(body-margin-len(launch)-1, 1)
	top := m.composer(width, room)
	if m.dir.IsOpen() {
		top = m.picker(width, len(top))
	}
	lines := append(make([]string, margin), top...)
	lines = append(lines, "")
	lines = append(lines, launch...)
	indent := strings.Repeat(" ", left)
	for i, line := range lines {
		lines[i] = indent + line
	}
	return m.screen(lines)
}

// topMargin depends on the layer's height alone, so the form holds still
// as the sentence under the prompt grows and shrinks.
func topMargin(height int) int {
	switch {
	case height > 34:
		return (height - 30) / 3
	case height >= 26:
		return 1
	}
	return 0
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

func (m Model) composer(width, rows int) []string {
	lines := []string{m.title(width)}
	menu := min(len(m.menu()), menuRows)
	if rows-1-menu-minPromptRows >= 2 {
		lines = append(lines, "")
	}
	promptRows := max(min(rows-len(lines)-menu, maxPromptRows), 1)
	lines = append(lines, m.promptLines(width, promptRows)...)
	return append(lines, m.menuLines(width, min(menu, rows-len(lines)))...)
}

// picker takes the prompt's place, so the sentence under it stays put.
func (m Model) picker(width, rows int) []string {
	lines := m.dir.Lines(width+1, rows, m.accent())
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, " ")
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return lines
}

func (m Model) promptWidth() int {
	_, width := m.column()
	return max(width-gutterWidth, 1)
}

func (m Model) title(width int) string {
	if m.confirmDiscard {
		return theme.Red.Bold(true).Render("Discard this prompt? (y/n)")
	}
	if m.confirmTrust != "" {
		question := fmt.Sprintf("%s doesn't trust %s. Trust it? (y/n)", m.result.Harness, theme.ShortenHome(m.confirmTrust, m.opts.Home))
		return theme.Yellow.Bold(true).Render(theme.Truncate(question, width))
	}
	return m.accent().Bold(true).Render("▌ New agent")
}

func (m Model) cursor() editor.Paint {
	pal := m.palette()
	return editor.Paint{
		Cursor: painter(lipgloss.NewStyle().Foreground(pal.accent).Reverse(true)),
		Chip:   m.chip,
	}
}

// chip draws an attachment as a pill the width of its label, so the
// editor's wrapping still holds: the brackets become its ends.
func (m Model) chip(label string) string {
	pal := m.palette()
	inner := strings.TrimSuffix(strings.TrimPrefix(label, "["), "]")
	style := lipgloss.NewStyle().Background(pal.chipBg).Foreground(pal.accent)
	if inner == label {
		return style.Render(label)
	}
	return style.Render(" " + inner + " ")
}

func painter(style lipgloss.Style) func(string) string {
	return func(text string) string { return style.Render(text) }
}

func (m Model) promptLines(width, rows int) []string {
	focused := m.focus == fieldPrompt
	bar := theme.Faint.Render("│")
	switch {
	case focused && m.invalid:
		bar = theme.Red.Bold(true).Render("┃")
	case focused:
		bar = m.accent().Render("┃")
	}
	inner := max(width-gutterWidth, 1)
	paint := editor.Paint{Chip: m.chip}
	if focused {
		paint = m.cursor()
	}
	text, hidden := m.prompt.View(inner, rows, paint)
	if m.prompt.Empty() {
		hint := lipgloss.NewStyle().Italic(true).Faint(true)
		text = []string{hint.Render(placeholder), "", theme.Dim(theme.Truncate(placeholderAid, inner))}
		if focused {
			text[0] = paint.Cursor(" ") + text[0]
		}
		if rows < 3 {
			text = text[:1]
		}
	}
	out := make([]string, rows)
	for i := range rows {
		line := ""
		if i < len(text) {
			line = text[i]
		}
		if i == 0 && hidden > 0 {
			more := theme.Dim("↑ " + strconv.Itoa(hidden) + " more")
			line = theme.Pad(line, inner-theme.Width(more)) + more
		}
		out[i] = bar + "  " + line
	}
	return out
}

// menuLines keep the pick in view, and count what is cut on the last row
// rather than spend a row of their own on it.
func (m Model) menuLines(width, room int) []string {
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
	accent := m.accent()
	var out []string
	for i, c := range shown {
		on := first+i == pick
		last := i == len(shown)-1
		marker, name, desc := "  ", accent.Render(theme.Pad(c.String(), nameWidth)), theme.Faint
		if on {
			marker, name, desc = theme.Yellow.Bold(true).Render("▶")+" ", accent.Bold(true).Reverse(true).Render(theme.Pad(c.String(), nameWidth)), theme.Plain
		}
		room := width - gutterWidth - 2 - nameWidth - 2
		if last {
			room -= theme.Width(more)
		}
		line := theme.Faint.Render("│") + " " + marker + name + "  " + desc.Render(theme.Truncate(c.Description, room))
		if last && more != "" {
			line = theme.Pad(line, width-theme.Width(more)) + theme.Dim(more)
		}
		out = append(out, line)
	}
	return out
}

func (m Model) launch(width int) []string {
	lines := m.sentence(width)
	return append(append(lines, ""), m.drawer(width))
}

type unbreakable struct {
	text        string
	style       lipgloss.Style
	staysOnLine bool
	spaced      bool
}

func (m Model) sentence(width int) []string {
	atoms := m.atoms(width)
	var lines []string
	line, used := "", 0
	for i := 0; i < len(atoms); {
		j := i + 1
		for j < len(atoms) && atoms[j].staysOnLine {
			j++
		}
		group, w := "", 0
		for _, a := range atoms[i:j] {
			if a.spaced {
				group += " "
				w++
			}
			group += a.style.Render(a.text)
			w += theme.Width(a.text)
		}
		gap := 1
		if used == 0 {
			gap = 0
		}
		if used > 0 && used+gap+w > width {
			lines = append(lines, line)
			line, used, gap = "", 0, 0
		}
		line += strings.Repeat(" ", gap) + group
		used += gap + w
		i = j
	}
	button := m.startButton()
	if bw := theme.Width(button); used+3+bw <= width {
		line = theme.Pad(line, width-bw) + button
	} else {
		lines = append(lines, line)
		line = strings.Repeat(" ", max(width-bw, 0)) + button
	}
	return append(lines, line)
}

func (m Model) atoms(width int) []unbreakable {
	quiet := theme.Faint
	var atoms []unbreakable
	words := func(text string) {
		for _, w := range strings.Fields(text) {
			atoms = append(atoms, unbreakable{text: w, style: quiet, staysOnLine: w == "," || w == "."})
		}
	}
	token := func(key fieldKey, text string, changed bool) {
		text = theme.Truncate(text, min(maxTokenWidth, width))
		atoms = append(atoms, unbreakable{text: text, style: m.tokenStyle(key, changed)})
	}
	words("In")
	token(fieldDir, theme.ShortenHome(m.dir.Dir(), m.opts.Home), m.dir.Dir() != m.opts.Dir)
	words(", start")
	id := identityOf(m.harness().App)
	token(fieldHarness, id.glyph+" "+m.harness().Name, true)
	words("as")
	name := strings.TrimSpace(m.name.String())
	if name == "" {
		name = worktree.NameFromPrompt(m.prompt.Expand(m.mention))
	}
	if name == "" {
		token(fieldName, "a name from the prompt", false)
	} else {
		token(fieldName, "“"+theme.Truncate(name, maxTokenWidth-2)+"”", !m.name.Empty())
	}
	words("in")
	session, changed := m.sessionWords()
	token(fieldSession, session, changed)
	var knobs []fieldKey
	for _, key := range []fieldKey{fieldModel, fieldEffort, fieldPermissions} {
		if m.fieldShown(key) {
			knobs = append(knobs, key)
		}
	}
	startsRun := func(i int) bool { return i == 0 || m.choices[knobs[i-1]].value() != "default" }
	for i, key := range knobs {
		switch {
		case i == 0:
			words(", with")
		case i == len(knobs)-1:
			words("and")
		default:
			words(",")
		}
		value := m.choices[key].value()
		if value != "default" {
			token(key, knobWords(key, value), true)
			continue
		}
		// A run of defaults shares its article: the default model, effort
		// and permissions.
		if startsRun(i) {
			atoms = append(atoms, unbreakable{text: "the default", style: quiet})
		}
		atoms = append(atoms, unbreakable{
			text: strings.ToLower(fieldLabels[key]), style: m.tokenStyle(key, false), staysOnLine: startsRun(i), spaced: startsRun(i),
		})
	}
	if m.fieldShown(fieldWorktree) {
		words(",")
		yes := m.choices[fieldWorktree].value() == "yes"
		changed := yes != m.opts.WorktreeDefault
		if yes {
			token(fieldWorktree, "on a new worktree", changed)
			atoms = append(atoms, unbreakable{text: theme.Truncate(m.branch(), width), style: quiet})
		} else {
			token(fieldWorktree, "without a worktree", changed)
		}
	}
	words(".")
	return atoms
}

func knobWords(key fieldKey, value string) string {
	if key == fieldEffort {
		return value + " effort"
	}
	return value
}

func (m Model) sessionWords() (string, bool) {
	c := m.choices[fieldSession]
	changed := c.value() != m.opts.CurrentSession
	switch {
	case c.value() == "":
		return "a new session", changed
	case c.value() == m.opts.CurrentSession:
		return "this session", false
	}
	return "session " + c.label(c.pick), true
}

func (m Model) tokenStyle(key fieldKey, changed bool) lipgloss.Style {
	focused := m.focus == key
	switch {
	case focused && m.invalid:
		return theme.Red.Bold(true).Reverse(true)
	case focused:
		return m.accent().Bold(true).Reverse(true)
	case key == fieldHarness, changed:
		return m.accent().Bold(true)
	case key == fieldName:
		return lipgloss.NewStyle().Italic(true)
	case key == fieldDir:
		return theme.Plain
	}
	return lipgloss.NewStyle().Foreground(m.palette().quiet)
}

// startButton keeps its brackets in both states, so it reads as a button
// on a terminal without color.
func (m Model) startButton() string {
	green := lipgloss.NewStyle().Foreground(m.palette().start).Bold(true)
	if m.focus == fieldStart {
		return green.Reverse(true).Render("[ Start ]")
	}
	return green.Render("[ Start ]") + theme.Dim(" ^S")
}

func (m Model) drawer(width int) string {
	key := m.focus
	if key == fieldPrompt {
		return ""
	}
	if key == fieldStart {
		return theme.Faint.Render(theme.Pad("", labelWidth+2)) + theme.Hint("⏎", "start it") + "   " + theme.Hint("^O", "start it and show its tab")
	}
	marker, label := m.accent().Render("▸"), m.accent().Bold(true).Render(theme.Pad(fieldLabels[key], labelWidth))
	if m.invalid {
		marker, label = theme.Red.Bold(true).Render("✗"), theme.Red.Bold(true).Render(theme.Pad(fieldLabels[key], labelWidth))
	}
	room := max(width-labelWidth-2, 1)
	return marker + " " + label + m.drawerValue(key, room)
}

func (m Model) drawerValue(key fieldKey, width int) string {
	switch key {
	case fieldName:
		if m.name.Empty() {
			hint := theme.Dim(theme.Truncate(worktree.NameFromPrompt(m.prompt.Expand(m.mention)), width-1))
			return m.cursor().Cursor(" ") + hint
		}
		return m.name.Row(width, m.cursor())
	case fieldDir:
		path := m.accent().Render(m.dir.Row(max(width-12, 1), false))
		return path + "  " + theme.Hint("⏎", "browse")
	case fieldHarness:
		return m.harnessRow(width)
	}
	c := m.choices[key]
	row := m.choiceRow(c, width)
	if key == fieldWorktree && c.value() == "yes" {
		row = theme.Truncate(row+theme.Dim("  on branch "+m.branch()), width)
	}
	return row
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

func (m Model) harnessRow(width int) string {
	c := m.choices[fieldHarness]
	var parts []string
	for i, r := range m.opts.Harnesses {
		id := identityOf(r.App)
		style := lipgloss.NewStyle().Foreground(id.color(m.dark))
		text := " " + id.glyph + " " + r.Name + " "
		if i == c.pick {
			style = style.Bold(true).Reverse(true)
		}
		parts = append(parts, style.Render(text))
	}
	return theme.Truncate(strings.Join(parts, " "), width)
}

// choiceRow scrolls a row too long for width to the pick.
func (m Model) choiceRow(c *choice, width int) string {
	items := make([]string, len(c.values))
	for i := range c.values {
		items[i] = " " + c.label(i) + " "
	}
	first, last := 0, len(items)
	for first < c.pick && spanWidth(items[first:c.pick+1], first > 0, false) > width {
		first++
	}
	for last > c.pick+1 && spanWidth(items[first:last], first > 0, last < len(items)) > width {
		last--
	}
	pick := m.accent().Bold(true).Reverse(true)
	var parts []string
	if first > 0 {
		parts = append(parts, theme.Dim("…"))
	}
	for i := first; i < last; i++ {
		if i == c.pick {
			parts = append(parts, pick.Render(items[i]))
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
	left, width := m.column()
	indent := strings.Repeat(" ", left)
	if m.problem != "" && !m.confirmDiscard && m.confirmTrust == "" {
		text := strings.Join(strings.Fields(m.problem), " ")
		wrapped := strings.Split(ansi.Wrap(text, max(width-2, 1), ""), "\n")
		if len(wrapped) > problemRows {
			wrapped = wrapped[:problemRows]
			wrapped[problemRows-1] = theme.Truncate(wrapped[problemRows-1]+" …", width-2)
		}
		lines := make([]string, len(wrapped))
		for i, line := range wrapped {
			lead := "  "
			if i == 0 {
				lead = theme.Red.Bold(true).Render("✗ ")
			}
			lines[i] = theme.Pad(indent+lead+theme.Red.Render(line), m.width)
		}
		return lines
	}
	var text string
	switch {
	case m.confirmDiscard:
		text = m.hints(width, "y", "discard", "esc", "keep editing")
	case m.confirmTrust != "":
		text = m.hints(width, "y", "trust & start", "n", "start without", "esc", "keep editing")
	case m.dir.IsOpen():
		text = m.hints(width, m.dir.Hints()...)
	case len(m.menu()) > 0:
		text = m.hints(width, "↑↓", "choose", "⇥ ⏎", "pick", "esc", "close")
	default:
		text = m.keyHints(width)
	}
	return []string{theme.Pad(indent+text, m.width)}
}

func (m Model) keyHints(width int) string {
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
	return m.hints(width, pairs...)
}

// hints leaves out whole hints from the end that the footer has no room
// for, rather than cut one off partway.
func (m Model) hints(width int, pairs ...string) string {
	out := ""
	for i := 0; i+1 < len(pairs); i += 2 {
		next := theme.Hint(pairs[i], pairs[i+1])
		if out != "" {
			next = "  " + next
		}
		if theme.Width(out+next) > width {
			break
		}
		out += next
	}
	return out
}
