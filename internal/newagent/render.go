package newagent

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jordanbyron/agent-inbox/internal/editor"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/theme"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

const (
	// A wide layer keeps a column a sentence can be read across, centered,
	// rather than stretch the prompt into a billboard.
	maxColumn     = 88
	minPromptRows = 3
	maxPromptRows = 16
	// The picker holds still at this height while its list changes, rather
	// than push the sentence to the bottom of a tall layer.
	maxPickerRows = 12
	menuRows      = 6
	maxNameWidth  = 36
	gutterWidth   = 3
	labelWidth    = 12
	// Below this width the drawers drop their label column.
	narrowDrawer = 60
	// Past this many rows the sentence takes a shorter phrasing, so a
	// narrow layer keeps rows for the prompt.
	maxSentenceRows = 3
	// A failed start's error is often git's, a sentence or two, and its
	// end says what went wrong.
	problemRows    = 4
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

func (m Model) quiet() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(m.palette().quiet)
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
	margin := topMargin(m.height)
	launch := m.launch(width, body-margin-3)
	top := m.composer(width, max(body-margin-len(launch)-1, 2))
	lines := append(make([]string, margin), top...)
	lines = append(lines, "")
	lines = append(lines, launch...)
	if panel := m.usagePanel(width, body-len(lines)-2); len(panel) > 0 {
		for len(lines) < body-len(panel)-1 {
			lines = append(lines, "")
		}
		lines = append(lines, panel...)
	}
	indent := strings.Repeat(" ", left)
	for i, line := range lines {
		lines[i] = indent + line
	}
	return m.screen(lines)
}

// topMargin depends on the layer's height alone, so the form holds still
// as the prompt grows. The layer is sized to the form, so a row is enough.
func topMargin(height int) int {
	if height >= 26 {
		return 1
	}
	return 0
}

// LayerColumns and LayerRows are the size the form asks its floating layer
// to be: its column with a margin, and room for the prompt, the sentence,
// the tallest thing that opens under it and the footer, so the layer needn't
// change as they open.
const (
	LayerColumns = maxColumn + 4
	LayerRows    = 26
)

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
	refused := m.promptProblem(width)
	if rows-1-menu-len(refused)-minPromptRows >= 2 {
		lines = append(lines, "")
	}
	inner := max(width-gutterWidth, 1)
	want := min(max(m.prompt.Rows(inner), minPromptRows), maxPromptRows)
	promptRows := max(min(want, rows-len(lines)-menu-len(refused)), 1)
	lines = append(lines, m.promptLines(width, promptRows)...)
	lines = append(lines, refused...)
	return append(lines, m.menuLines(width, min(menu, rows-len(lines)))...)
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
	title := m.accent().Bold(true).Render("▌ New agent")
	if m.dir.IsOpen() {
		title += theme.Dim(" · choose a directory")
	}
	return title
}

// usagePanel is the subscription usage that limits the chosen runner, a
// row a window with a bar, the share used and the time until it resets, in
// width and at most rows. A window near its limit takes a warning color.
// When rows is short the windows furthest from their limits are left out;
// the panel is nil when even one window won't fit.
func (m Model) usagePanel(width, rows int) []string {
	h := m.harness()
	now := m.opts.Now()
	windows := harness.UsageFor(m.opts.Usage[h.Name], m.modelID(h), now)
	windows = nearestLimits(windows, rows-1)
	if len(windows) == 0 {
		return nil
	}
	const percentW, gap = len("100%"), "  "
	labels := make([]string, len(windows))
	resets := make([]string, len(windows))
	// The bars start where the drawer's values do, so they hold still as
	// the harness changes, unless a group's name is too long for that.
	labelW, resetW := labelWidth+gutterWidth-len(gap), 0
	for i, w := range windows {
		labels[i] = strings.TrimSpace(w.Scope + " " + spanName(w.Span))
		resets[i] = untilReset(w.Resets, now)
		labelW = max(labelW, theme.Width(labels[i]))
		resetW = max(resetW, theme.Width(resets[i]))
	}
	barW := min(width-labelW-percentW-resetW-3*len(gap), 24)
	lines := []string{theme.Dim("Subscription used")}
	for i, w := range windows {
		line := theme.Dim(theme.Pad(labels[i], labelW)) + gap
		if barW >= 4 {
			line += usageBar(w.UsedPercent, barW) + gap
		}
		percent := fmt.Sprintf("%d%%", w.UsedPercent)
		line += strings.Repeat(" ", max(percentW-len(percent), 0)) + usageStyle(w.UsedPercent).Render(percent)
		if resetW > 0 {
			line += gap + theme.Dim(fmt.Sprintf("%*s", resetW, resets[i]))
		}
		lines = append(lines, theme.Truncate(line, width))
	}
	return lines
}

// nearestLimits keeps the n windows closest to their limits, in the order
// given, so a short layer still shows the one that will stop a run.
func nearestLimits(windows []harness.Window, n int) []harness.Window {
	if n <= 0 {
		return nil
	}
	if len(windows) <= n {
		return windows
	}
	order := make([]int, len(windows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return windows[b].UsedPercent - windows[a].UsedPercent })
	order = order[:n]
	slices.Sort(order)
	kept := make([]harness.Window, n)
	for i, k := range order {
		kept[i] = windows[k]
	}
	return kept
}

// usageBar fills width cells in proportion to percent, with any use at all
// showing as a sliver.
func usageBar(percent, width int) string {
	percent = min(max(percent, 0), 100)
	filled := min(max((percent*width+50)/100, min(percent, 1)), width)
	return usageStyle(percent).Render(strings.Repeat("━", filled)) + theme.Dim(strings.Repeat("─", width-filled))
}

func usageStyle(percent int) lipgloss.Style {
	switch {
	case percent >= 90:
		return theme.Red
	case percent >= 75:
		return theme.Yellow
	}
	return lipgloss.NewStyle()
}

// untilReset is how long until a window resets, to the two largest units:
// 4h 54m, 6d 6h; "" when the harness didn't say.
func untilReset(resets, now time.Time) string {
	if resets.IsZero() {
		return ""
	}
	left := max(resets.Sub(now).Round(time.Minute), time.Minute)
	days, hours, minutes := int(left.Hours())/24, int(left.Hours())%24, int(left.Minutes())%60
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case days > 0:
		return fmt.Sprintf("%dd", days)
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dm", minutes)
}

// modelID is the chosen model as fully as the form knows it, or "" when the
// harness's default is not known.
func (m Model) modelID(h harness.Harness) string {
	model := m.runner.parts[partModel].value()
	if isDefault(model) {
		model = m.defaults[h.Name].Model
	}
	return cmp.Or(m.defaults[h.Name].ModelIDs[model], model)
}

// spanName names a window by its length, as a harness's own usage screen
// does: 5h, 7d.
func spanName(span time.Duration) string {
	if span < 24*time.Hour {
		return fmt.Sprintf("%dh", int(span.Round(time.Hour).Hours()))
	}
	return fmt.Sprintf("%dd", int(span.Round(24*time.Hour).Hours()/24))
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

func (m Model) promptProblem(width int) []string {
	if !m.invalid || m.focus != fieldPrompt || m.problem == "" {
		return nil
	}
	return m.problemAt(width, gutterWidth)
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

func (m Model) launch(width, rows int) []string {
	lines := m.sentence(width)
	lines = append(lines, m.startProblem(width)...)
	if drawer := m.drawer(width, rows-len(lines)-1); len(drawer) > 0 {
		lines = append(append(lines, ""), drawer...)
	}
	return lines
}

type atom struct {
	text  string
	width int
	// glued keeps a comma on the line of the word before it, and the word
	// before a token on the token's line, so no "in" ends a line.
	glued bool
	field fieldKey
	token bool
}

type place struct{ line, col int }

// spaced is the space before the kth atom of a group: none before the
// first, which the line spaces, nor before a comma.
func spaced(k int, a atom) int {
	if k == 0 || a.glued {
		return 0
	}
	return 1
}

func leadsInto(word, next atom) bool {
	return !word.token && word.width > 1 && next.token
}

const (
	phrasingFull = iota
	phrasingShort
	phrasingGlyph
)

func (m Model) sentence(width int) []string {
	lines, at := m.layout(m.atoms(width, phrasingFull), width)
	for phrasing := phrasingShort; phrasing <= phrasingGlyph && len(lines) > maxSentenceRows; phrasing++ {
		if shorter, shorterAt := m.layout(m.atoms(width, phrasing), width); len(shorter) < len(lines) {
			lines, at = shorter, shorterAt
		}
	}
	if spot, ok := at[m.focus]; ok && m.invalid {
		refused := m.problemAt(width, spot.col)
		lines = append(lines[:spot.line+1], append(refused, lines[spot.line+1:]...)...)
	}
	return lines
}

func (m Model) layout(atoms []atom, width int) ([]string, map[fieldKey]place) {
	at := map[fieldKey]place{}
	var lines []string
	line, used := "", 0
	for i := 0; i < len(atoms); {
		j := i + 1
		for j < len(atoms) && (atoms[j].glued || leadsInto(atoms[j-1], atoms[j])) {
			j++
		}
		group := atoms[i:j]
		w := 0
		for k, a := range group {
			w += a.width + spaced(k, a)
		}
		gap := 1
		if used == 0 {
			gap = 0
		}
		if used > 0 && used+gap+w > width {
			lines = append(lines, line)
			line, used, gap = "", 0, 0
		}
		line += strings.Repeat(" ", gap)
		used += gap
		for k, a := range group {
			line += strings.Repeat(" ", spaced(k, a))
			used += spaced(k, a)
			if a.token {
				at[a.field] = place{line: len(lines), col: used}
			}
			line += a.text
			used += a.width
		}
		i = j
	}
	button := m.startButton()
	if bw := theme.Width(button); used+3+bw <= width {
		line = theme.Pad(line, width-bw) + button
	} else {
		lines = append(lines, line)
		line = strings.Repeat(" ", max(width-bw, 0)) + button
	}
	return append(lines, line), at
}

func (m Model) atoms(width, phrasing int) []atom {
	var atoms []atom
	words := func(text string) {
		for w := range strings.FieldsSeq(text) {
			atoms = append(atoms, atom{text: theme.Faint.Render(w), width: theme.Width(w), glued: w == "," || w == "."})
		}
	}
	token := func(key fieldKey, text string, changed bool) {
		atoms = append(atoms, atom{text: m.tokenStyle(key, changed).Render(text), width: theme.Width(text), field: key, token: true})
	}
	short := phrasing > phrasingFull

	words("In")
	token(fieldDir, m.dir.Row(m.pathWidth(width, short)), m.dir.Dir() != m.opts.Dir)
	words(", start")
	atoms = append(atoms, m.runnerToken(phrasing))
	words("as")
	nameWidth := min(40, width/2)
	if short {
		nameWidth = min(24, width/2)
	}
	if name := m.nameShown(); name == "" {
		token(fieldName, "a name from the prompt", false)
	} else {
		token(fieldName, "“"+cutWords(name, nameWidth-2, " ")+"”", !m.name.Empty())
	}
	m.sessionWords(short, words, token)
	if m.fieldShown(fieldPermissions) {
		switch value := m.choices[fieldPermissions].value(); {
		case value == "default" && short && m.focus != fieldPermissions:
		case value == "default":
			words(", with")
			token(fieldPermissions, "default permissions", false)
		default:
			words(", in")
			token(fieldPermissions, value+" mode", true)
		}
	}
	if m.fieldShown(fieldWorktree) {
		words(",")
		yes := m.worktreeChosen()
		changed := yes != m.opts.WorktreeDefault
		switch {
		case !yes:
			token(fieldWorktree, "without a worktree", changed)
		case short:
			token(fieldWorktree, "on a new worktree", changed)
		default:
			token(fieldWorktree, "on a new worktree", changed)
			branch := cutWords(m.branch(), min(40, width/2), "-/")
			atoms = append(atoms, atom{text: theme.Faint.Render(branch), width: theme.Width(branch)})
		}
	}
	words(".")
	return atoms
}

// pathWidth leaves the directory room for its last segment, the repository,
// whenever the line has it.
func (m Model) pathWidth(width int, short bool) int {
	w := min(max(width/2, 16), 48)
	if short {
		w = max(width/3, 16)
	}
	repo := theme.Width("…/" + filepath.Base(m.dir.Dir()))
	return max(w, min(repo, width-4))
}

func (m Model) nameShown() string {
	if name := strings.TrimSpace(m.name.String()); name != "" {
		return name
	}
	return worktree.NameFromPrompt(m.prompt.Expand(m.harness().MentionFile))
}

func (m Model) sessionWords(short bool, words func(string), token func(fieldKey, string, bool)) {
	c := m.choices[fieldSession]
	switch {
	case c.value() == "":
		words("in")
		token(fieldSession, "a new session", c.value() != m.opts.CurrentSession)
	case c.value() == m.opts.CurrentSession && short:
		token(fieldSession, "here", false)
	case c.value() == m.opts.CurrentSession:
		words("in")
		token(fieldSession, "this session", false)
	case short:
		words("in")
		token(fieldSession, c.label(c.pick), true)
	default:
		words("in")
		token(fieldSession, "session "+c.label(c.pick), true)
	}
}

// runnerWord is a model or an effort as the runner names it: by what it
// stands for, so "opus 5.5" at the default too, and as "default model" only
// when that can't be told.
type runnerWord struct {
	text    string
	brief   string
	changed bool
}

// maxModelWidth cuts a model id written out in full, which can run long.
const maxModelWidth = 28

func (m Model) runnerWords(h harness.Harness, r Runner) []runnerWord {
	var out []runnerWord
	if offersChoice(h.Choices.Model, m.defaults[h.Name].Model) {
		name, text := m.modelName(h, r.Model), "default model"
		if name != "" {
			name = cutWords(name, maxModelWidth, "-")
			text = name
		}
		out = append(out, runnerWord{text: text, brief: cmp.Or(name, "default"), changed: !isDefault(r.Model)})
	}
	if offersChoice(h.Choices.Effort, m.defaults[h.Name].Effort) {
		name := cmp.Or(m.effortName(h, r.Effort), "default")
		out = append(out, runnerWord{text: name + " effort", brief: name, changed: !isDefault(r.Effort)})
	}
	return out
}

// offersChoice says a part is worth naming: there is a choice in it, or its
// default is known.
func offersChoice(values []string, known string) bool {
	return len(values) > 1 || known != ""
}

func isDefault(value string) bool {
	return value == "" || value == "default"
}

// modelName is a model as the form names it, the default by what it
// stands for; "" for a default that can't be told.
func (m Model) modelName(h harness.Harness, model string) string {
	if isDefault(model) {
		if model = m.defaults[h.Name].Model; model == "" {
			return ""
		}
	}
	return harness.ModelName(model, m.defaults[h.Name].ModelIDs)
}

func (m Model) effortName(h harness.Harness, effort string) string {
	if isDefault(effort) {
		return m.defaults[h.Name].Effort
	}
	return effort
}

// pickName is a choice in the drawer: a default with what it stands for,
// "default (opus 5.5)".
func pickName(value, name string) string {
	switch {
	case value != "default":
		return name
	case name == "":
		return value
	}
	return value + " (" + name + ")"
}

// runnerBrief names a runner by its values alone, ✳ opus 5.5 · high, so a
// row of them shows several at once.
func (m Model) runnerBrief(r Runner) string {
	h, _ := m.opts.Harnesses.Named(r.Harness)
	var values []string
	for _, w := range m.runnerWords(h, r) {
		values = append(values, w.brief)
	}
	if len(values) == 0 {
		return identityOf(h.App).glyph + " " + h.Name
	}
	return identityOf(h.App).glyph + " " + strings.Join(values, " · ")
}

func (m Model) runnerLabel(r Runner, withName bool) string {
	h, _ := m.opts.Harnesses.Named(r.Harness)
	label := identityOf(h.App).glyph
	if withName {
		label += " " + h.Name
	}
	var texts []string
	for _, w := range m.runnerWords(h, r) {
		texts = append(texts, w.text)
	}
	if len(texts) == 0 {
		return label
	}
	return label + " " + strings.Join(texts, " · ")
}

func (m Model) runnerToken(phrasing int) atom {
	r := m.runnerNow()
	plain := m.runnerLabel(r, phrasing < phrasingGlyph)
	a := atom{width: theme.Width(plain), field: fieldRunner, token: true}
	if m.focus == fieldRunner {
		a.text = m.accent().Bold(true).Reverse(true).Render(plain)
		return a
	}
	id := identityOf(m.harness().App)
	head := id.glyph
	if phrasing < phrasingGlyph {
		head += " " + r.Harness
	}
	a.text = lipgloss.NewStyle().Foreground(id.color(m.dark)).Render(head)
	for i, w := range m.runnerWords(m.harness(), r) {
		sep := " "
		if i > 0 {
			sep = theme.Faint.Render(" · ")
		}
		style := m.quiet()
		if w.changed {
			style = m.accent().Bold(true)
		}
		a.text += sep + style.Render(w.text)
	}
	return a
}

func (m Model) tokenStyle(key fieldKey, changed bool) lipgloss.Style {
	focused := m.focus == key
	switch {
	case focused && m.invalid:
		return theme.Red.Bold(true).Reverse(true)
	case focused:
		return m.accent().Bold(true).Reverse(true)
	case changed:
		return m.accent().Bold(true)
	case key == fieldName:
		return lipgloss.NewStyle().Italic(true)
	case key == fieldDir:
		return theme.Plain
	}
	return m.quiet()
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

// problemAt puts the ✗ under what was refused, at column col, so the two
// read together.
func (m Model) problemAt(width, col int) []string {
	text := "✗ " + strings.Join(strings.Fields(m.problem), " ")
	if w := theme.Width(text); w <= width {
		return []string{strings.Repeat(" ", min(col, width-w)) + theme.Red.Bold(true).Render(text)}
	}
	return m.problemLines(width)
}

func (m Model) startProblem(width int) []string {
	if m.problem == "" || m.invalid || m.confirmDiscard || m.confirmTrust != "" {
		return nil
	}
	return m.problemLines(width)
}

func (m Model) problemLines(width int) []string {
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
		lines[i] = lead + theme.Red.Render(line)
	}
	return lines
}

func (m Model) drawer(width, rows int) []string {
	switch {
	case m.focus == fieldPrompt:
		return nil
	case m.focus == fieldStart:
		indent := labelWidth + 2
		if width < narrowDrawer {
			indent = 2
		}
		return []string{theme.Pad("", indent) + theme.Hint("⏎", "start it") + "   " + theme.Hint("^O", "start it and show its tab")}
	case m.runner.open:
		return m.runnerDrawer(width, rows)
	case m.dir.IsOpen():
		return m.dirDrawer(width, rows)
	case m.find.field != fieldPrompt:
		return m.finderLines(width, rows)
	}
	label := m.drawerLabel(width)
	return []string{label + m.drawerValue(m.focus, max(width-theme.Width(label), 1))}
}

// drawerLabel lines the values up in a column, but for a narrow layer,
// where the choices need the room more.
func (m Model) drawerLabel(width int) string {
	style := m.accent().Bold(true)
	if m.invalid {
		style = theme.Red.Bold(true)
	}
	label := fieldLabels[m.focus]
	if width >= narrowDrawer {
		label = theme.Pad(label, labelWidth)
	} else {
		label += "  "
	}
	return style.Render("▸ " + label)
}

func (m Model) drawerValue(key fieldKey, width int) string {
	switch key {
	case fieldName:
		if m.name.Empty() {
			hint := theme.Dim(theme.Truncate(m.nameShown(), width-1))
			return m.cursor().Cursor(" ") + hint
		}
		return m.name.Row(width, m.cursor())
	case fieldDir:
		hint := "  " + theme.Hint("⏎", "browse")
		room := max(width-theme.Width(hint), 1)
		if !m.dir.HasRecent() {
			path := m.dir.Row(width)
			if theme.Width(path) > room {
				return m.accent().Render(path)
			}
			return m.accent().Render(path) + hint
		}
		labels, at := m.dir.StopLabels(max(room-2, 1))
		return m.choiceRow(&choice{values: labels, pick: at}, room) + hint
	case fieldRunner:
		list, at := m.stepRunners()
		c := &choice{pick: at}
		for _, r := range list {
			c.values = append(c.values, m.runnerBrief(r))
		}
		hint := "  " + theme.Hint("⏎", "change")
		return m.choiceRow(c, max(width-theme.Width(hint), 1)) + hint
	}
	c := m.choices[key]
	row := m.choiceRow(c, width)
	if key == fieldWorktree && m.worktreeChosen() {
		row = theme.Truncate(row+theme.Dim("  on branch "+m.branch()), width)
	}
	return row
}

// dirDrawer opens the directory picker under its field, as the runner's
// drawer opens, with the rows lined up under the path.
func (m Model) dirDrawer(width, rows int) []string {
	label := m.drawerLabel(width)
	indent := labelWidth
	if width < narrowDrawer {
		indent = 0
	}
	lines := []string{label + m.dir.Input(width-theme.Width(label)-1)}
	pad := strings.Repeat(" ", indent)
	for _, line := range m.dir.List(width-indent, min(rows-1, maxPickerRows), m.accent()) {
		lines = append(lines, pad+line)
	}
	return lines
}

func (m Model) runnerDrawer(width, rows int) []string {
	cols, total := m.drawerColumns(true)
	indent := labelWidth + 2
	if indent+total > width {
		indent = 2
	}
	if indent+total > width {
		cols, _ = m.drawerColumns(false)
	}
	columns := m.columns()
	longest := 0
	for _, col := range cols {
		longest = max(longest, len(col.items))
	}
	var header strings.Builder
	label := m.drawerLabel(width)
	if indent == 2 {
		label = m.accent().Bold(true).Render("▸")
	}
	header.WriteString(theme.Pad(label, indent))
	for i, p := range columns {
		style := theme.Faint
		if p == m.runner.column {
			style = m.accent().Bold(true)
		}
		header.WriteString(style.Render(theme.Pad(" "+partNames[p], cols[i].width)))
	}
	shown := max(min(longest, rows-1), 1)
	lines := []string{header.String()}
	for row := range shown {
		var line strings.Builder
		line.WriteString(strings.Repeat(" ", indent))
		for i, p := range columns {
			col := cols[i]
			j := row + max(col.pick-shown+1, 0)
			cell := ""
			if j < len(col.items) {
				cell = " " + col.items[j] + " "
			}
			style := theme.Faint
			switch {
			case j == col.pick && p == m.runner.column:
				style = m.accent().Bold(true).Reverse(true)
			case j == col.pick:
				style = m.accent().Bold(true)
			case p == partHarness && j < len(col.items):
				style = lipgloss.NewStyle().Foreground(identityOf(m.opts.Harnesses[j].App).color(m.dark))
			}
			line.WriteString(style.Render(cell) + strings.Repeat(" ", max(col.width-theme.Width(cell), 0)))
		}
		lines = append(lines, theme.Truncate(line.String(), width))
	}
	return lines
}

type drawerColumn struct {
	items []string
	pick  int
	width int
}

// drawerColumns are the runner's parts as columns, a default named with
// what it stands for when there is room for it.
func (m Model) drawerColumns(named bool) ([]drawerColumn, int) {
	var cols []drawerColumn
	total := 0
	for _, p := range m.columns() {
		c := m.runner.parts[p]
		col := drawerColumn{pick: c.pick, width: len(partNames[p])}
		for j := range c.values {
			item := c.label(j)
			switch {
			case p == partHarness:
				item = identityOf(m.opts.Harnesses[j].App).glyph + " " + item
			case p == partModel && (named || item != "default"):
				item = pickName(item, m.modelName(m.harness(), item))
			case p == partEffort && named:
				item = pickName(item, m.effortName(m.harness(), item))
			}
			col.items = append(col.items, item)
			col.width = max(col.width, theme.Width(item))
		}
		col.width += 3
		cols = append(cols, col)
		total += col.width
	}
	return cols, total
}

// branch is the branch a worktree would be made on, as worktree.Create
// names it, short of the -2 it adds when the name is taken.
func (m Model) branch() string {
	return worktree.BranchName(cmp.Or(m.opts.WorktreeBranch, "{name}"), worktree.Slug(m.nameShown()))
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

func (m Model) footer() []string {
	left, width := m.column()
	indent := strings.Repeat(" ", left)
	var text string
	switch {
	case m.confirmDiscard:
		text = m.hints(width, "y", "discard", "esc", "keep editing")
	case m.confirmTrust != "":
		text = m.hints(width, "y", "trust & start", "n", "start without", "esc", "keep editing")
	case m.dir.IsOpen():
		text = m.hints(width, m.dir.Hints()...)
	case m.runner.open:
		text = m.hints(width, "↑↓", "choose", "← →", "harness, model, effort", "⏎", "done", "^S", "start")
	case m.find.field != fieldPrompt:
		text = m.hints(width, "↑↓", "choose", "⏎", "take", "⇥", "take & next", "^S", "take & start", "esc", "back")
	case len(m.menu()) > 0:
		text = m.hints(width, "↑↓", "choose", "⇥ ⏎", "pick", "esc", "close")
	default:
		text = m.keyHints(width)
	}
	return []string{theme.Pad(indent+text, m.width)}
}

func (m Model) keyHints(width int) string {
	// Start and Tab lead, where a narrow layer won't cut them off.
	pairs := []string{"^S", "start", "⇥", "next field"}
	switch {
	case m.focus == fieldDir && m.dir.HasRecent():
		pairs = append(pairs, "← →", "recent", "type", "find", "⏎", "browse")
	case m.focus == fieldDir:
		pairs = append(pairs, "type", "find", "⏎", "browse")
	case m.focus == fieldRunner:
		pairs = append(pairs, "← →", "recent", "type", "find", "⏎", "change")
	case m.focus == fieldStart:
		pairs = []string{"⏎", "start", "⇥", "next field"}
	case m.focus == fieldPrompt:
		pairs = append(pairs, "⏎", "newline", "^V", "image")
	case m.buffer() == nil:
		pairs = append(pairs, "← →", "change")
	}
	if m.fieldShown(fieldWorktree) {
		pairs = append(pairs, "^W", "worktree")
	}
	pairs = append(pairs, "^O", "start & show", "esc", "cancel")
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

func cutWords(text string, width int, seps string) string {
	if theme.Width(text) <= width {
		return text
	}
	cut := ansi.Truncate(text, max(width-1, 0), "")
	if i := strings.LastIndexAny(cut, seps); i > len(cut)/2 {
		cut = strings.TrimRight(cut[:i], seps)
	}
	return cut + "…"
}
