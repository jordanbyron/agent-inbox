package list

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/theme"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

const compactBelow = 60

var liveSections = []triage.Section{
	triage.SectionPinned, triage.SectionNeedsYou, triage.SectionActive, triage.SectionWorking,
}

func isLive(section triage.Section) bool {
	return slices.Contains(liveSections, section) || fromActive(section)
}

// isGone reports whether row's tab is gone, settled or closed some other way,
// which draws it quiet whatever its news.
func isGone(row snapshot.Row, section triage.Section) bool {
	return section == triage.SectionSettled || row.Closed
}

func (m Model) header() string {
	brand := " " + theme.Cyan.Bold(true).Render("▌ agent-inbox")
	right := m.headerRight(m.width - theme.Width(brand) - 3)
	room := m.width - theme.Width(brand) - theme.Width(right) - 3
	note := m.staleNote(false)
	if theme.Width(note) > room {
		note = m.staleNote(true)
	}
	if theme.Width(note) > room {
		note = ""
	}
	return theme.Pad(brand+"   "+note, m.width-theme.Width(right)) + right
}

func (m Model) headerRight(room int) string {
	status := m.status()
	hue := theme.Faint
	if m.fault {
		hue = theme.Red
	}
	switch {
	case status == "" || m.width < compactBelow:
		return ""
	case theme.Width(status) < room:
		return hue.Render(status) + " "
	case room > 1:
		return hue.Render(theme.Truncate(status, room-1)) + " "
	default:
		return ""
	}
}

func (m Model) watcherNote() string {
	switch {
	case m.restart == nil:
		return "is the watcher running?"
	case m.restartErr != nil && !m.restarting:
		return "the watcher did not start"
	default:
		return "starting the watcher again"
	}
}

// staleNote warns that the snapshot is old, the one thing the header says
// that no row does.
func (m Model) staleNote(compact bool) string {
	if !m.stale() {
		return ""
	}
	old := age(m.now().Sub(m.writtenAt))
	if compact {
		return theme.Red.Bold(true).Render("⚠ " + old + " old")
	}
	return theme.Red.Bold(true).Render("⚠ snapshot " + old + " old — " + m.watcherNote())
}

func (m Model) footer() string {
	var text string
	switch {
	case m.filtering:
		text = " " + theme.KeyName("/") + m.filter.View()
	case m.filter.Value() != "" || m.only != "":
		var kept []string
		if q := m.filter.Value(); q != "" {
			kept = append(kept, theme.KeyName("/")+q)
		}
		if m.only != "" {
			kept = append(kept, theme.Hint("f", "only "+filepath.Base(m.only)))
		}
		text = " " + strings.Join(kept, "  ") + theme.Dim("  esc clears")
	default:
		var hints []string
		// A modal says how to close it first, where a narrow layer won't cut it off.
		if m.modal {
			hints = append(hints, theme.Hint("esc", "close"))
		}
		// The cheat sheet leads, where a narrow pane won't cut it off.
		hints = append(hints, theme.Hint("?", "help"))
		for _, b := range bindings {
			if b.footerKey == "" || (m.modal && b.action == actionQuit) {
				continue
			}
			hints = append(hints, theme.Hint(b.footerKey, b.footerHelp))
		}
		text = " " + strings.Join(hints, "  ")
	}
	// The version takes the right end only when nothing else gives way for it.
	if version := theme.Dim(m.version) + " "; m.version != "" && theme.Width(text)+2+theme.Width(version) <= m.width {
		return theme.Pad(text, m.width-theme.Width(version)) + version
	}
	return theme.Pad(text, m.width)
}

type bodyLine struct {
	text   string
	stop   stop
	detail bool
}

func (m Model) body(snap snapshot.Snapshot) []bodyLine {
	message := func(lines ...string) []bodyLine {
		out := []bodyLine{{}, {}}
		for _, line := range lines {
			out = append(out, bodyLine{text: "   " + line})
		}
		return out
	}
	if !m.loaded {
		return message(theme.Plain.Bold(true).Render("No snapshot yet."), theme.Dim("The watcher writes one once it starts."))
	}
	if len(snap.Rows()) == 0 {
		only := filepath.Base(m.only)
		switch q := m.filter.Value(); {
		// Esc in an open filter clears only what was typed.
		case q != "" && m.only != "" && m.filtering:
			return message(theme.Plain.Bold(true).Render("Nothing in "+only+" matches “"+q+"”."), theme.Dim("Esc clears the filter."))
		case q != "" && m.only != "":
			return message(theme.Plain.Bold(true).Render("Nothing in "+only+" matches “"+q+"”."), theme.Dim("Esc shows everything again."))
		case q != "":
			return message(theme.Plain.Bold(true).Render("Nothing matches “"+q+"”."), theme.Dim("Esc clears the filter."))
		case m.only != "":
			return message(theme.Plain.Bold(true).Render("Nothing in "+only+"."), theme.Dim("Esc shows every repository again."))
		}
		return message(theme.Plain.Bold(true).Render("Nothing running."),
			theme.Dim("Press ")+theme.Cyan.Render("n")+theme.Dim(" to start an agent, or run one in a Rex tab."))
	}
	var lines []bodyLine
	open := m.opened()
	var drawn triage.Section
	for _, sec := range snap.Sections {
		if len(sec.Rows) == 0 {
			continue
		}
		// Piles and groups run on without a blank row between them, which
		// at 40 columns would cost the parked list a row for each.
		if !fromActive(sec.Name) || !fromActive(drawn) {
			lines = append(lines, bodyLine{})
		}
		drawn = sec.Name
		lines = append(lines, bodyLine{text: m.titleLine(sec.Name, len(sec.Rows))})
		if folded(sec.Name, open) {
			lines = append(lines, bodyLine{text: m.foldLine(sec.Name, len(sec.Rows)), stop: foldStop(sec.Name)})
			continue
		}
		children := sec.ChildKeys()
		for _, row := range sec.Rows {
			section := sec.Name
			if section == sectionTab {
				section, _ = sectionOf(m.filtered(), rowStop(row.Key))
			}
			for i, text := range m.flash(row, section, m.rowLines(row, section, children[row.Key])) {
				line := bodyLine{text: text, detail: i > 0}
				if i == 0 {
					line.stop = rowStop(row.Key)
				}
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func (m Model) titleLine(section triage.Section, count int) string {
	hue := sectionStyle(section)
	title := " " + sectionTitle(section) + " "
	next := ""
	// A narrow list has no room to say what a pile wants next.
	if step, ok := pileNext[section]; ok && m.width >= compactBelow {
		next = "· " + step + " "
	}
	n := " " + strconv.Itoa(count) + " "
	// A repository's name can be any length, and the count keeps its place.
	title = theme.Truncate(title, max(m.width-3-theme.Width(n), 0))
	fill := max(m.width-3-theme.Width(title)-theme.Width(next)-theme.Width(n), 0)
	return " " + hue.Render("▎") + hue.Bold(true).Render(title) + theme.Dim(next+strings.Repeat("─", fill)) + theme.Dim(n)
}

func (m Model) foldLine(section triage.Section, count int) string {
	selected := m.selected == foldStop(section)
	marker := " "
	hint := ""
	if selected {
		marker = theme.Yellow.Bold(true).Render("▶")
		hint = theme.Dim("   ⏎ or zo to expand")
	}
	summary := "… " + strconv.Itoa(count) + " " + strings.ToLower(sectionTitle(section))
	return " " + marker + " " + theme.Dim(summary) + hint
}

func (m Model) rowLines(row snapshot.Row, section triage.Section, child bool) []string {
	live := isLive(section) && !row.Closed
	selected := m.selected == rowStop(row.Key)
	quiet := isGone(row, section) || (live && row.Read)
	unread := live && row.Unread
	marker := " "
	switch {
	case selected:
		marker = theme.Yellow.Bold(true).Render("▶")
	case unread:
		marker = theme.Blue.Render("●")
	}
	indent := ""
	if child {
		indent = "  "
	}
	lead := " " + marker + " " + m.glyph(row, section) + " " + indent

	if m.width < compactBelow {
		pr := m.compactBadge(row, section)
		// A narrow row has no room for ages, but one that waits on you
		// keeps its own, so a neglected agent shows from the side.
		if waitsOnYou(row, section) {
			if pr != "" {
				pr += " "
			}
			pr += waitAge(m.now().Sub(spokeAt(row)), m.background.dark)
		}
		gap := ""
		if pr != "" {
			gap = "  "
		}
		labelWidth := max(m.width-theme.Width(lead)-theme.Width(gap)-theme.Width(pr)-1, 0)
		label := styleLabel(theme.Truncate(row.Label, labelWidth), row, quiet, selected || unread)
		return []string{lead + theme.Pad(label, labelWidth) + gap + pr + " "}
	}

	meta := m.meta(row, section)
	chrome := theme.Width(lead) + 2 + theme.Width(meta) + 2 + 1
	// The project gives way only once the label has given up all its room,
	// so the row never runs past the screen.
	name := projectName(row)
	// A repository's group says it once, in its title. A child at work
	// somewhere else still says where.
	if by, repo, _ := groupOf(section); by == GroupByRepo && repo == projectPath(row) {
		name = ""
	}
	project := theme.Truncate(name, max(m.width-chrome, 0))
	labelWidth := max(m.width-chrome-theme.Width(project), 0)
	label := styleLabel(theme.Truncate(row.Label, labelWidth), row, quiet, selected || unread)
	projectHue := theme.Cyan
	if quiet {
		projectHue = theme.Faint
	}
	first := lead + theme.Pad(label, labelWidth) + "  " + meta + "  " + projectHue.Render(project) + " "
	if !live {
		return []string{first}
	}
	detail := row.Detail
	if detail == "" {
		detail = theme.ShortenHome(row.Dir, m.home)
	}
	arrow := "       " + indent + "↳ "
	lines := []string{first, theme.Dim(arrow + theme.Truncate(detail, max(m.width-theme.Width(arrow)-1, 0)))}
	bullet := "         " + indent
	for _, work := range shownWork(row.OpenWork) {
		mark := theme.Dim("·")
		if work.Status == triage.StatusBlocked {
			mark = theme.Red.Bold(true).Render("?")
		}
		title := cmp.Or(work.Title, string(work.What))
		lines = append(lines, bullet+mark+theme.Dim(" "+theme.Truncate(title, max(m.width-theme.Width(bullet)-3, 0))))
	}
	return lines
}

// openWorkLines is the most lines a row gives its open work, so one agent
// with a dozen sub-agents can't push the rest of the list off the screen.
const openWorkLines = 3

// shownWork is the open work a row lists, with the rest folded into a last
// "+N more".
func shownWork(open []snapshot.Work) []snapshot.Work {
	if len(open) <= openWorkLines {
		return open
	}
	more := len(open) - openWorkLines + 1
	return append(slices.Clone(open[:openWorkLines-1]), snapshot.Work{Title: "+" + strconv.Itoa(more) + " more"})
}

// openWorkCount names what a working agent has open, "2 agents · 1 shell",
// since that answers "working on what?".
func openWorkCount(open []snapshot.Work) string {
	counts := map[snapshot.WorkKind]int{}
	for _, work := range open {
		counts[work.What]++
	}
	var parts []string
	for _, what := range []snapshot.WorkKind{snapshot.WorkAgent, snapshot.WorkShell, snapshot.WorkTask} {
		if n := counts[what]; n > 0 {
			parts = append(parts, plural(n, string(what)))
		}
	}
	return strings.Join(parts, " · ")
}

func plural(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return strconv.Itoa(n) + " " + word
}

// projectPath is the repository a row works in: its worktree's main
// checkout, whose name a worktree's own directory would only repeat as the
// agent's, else its directory.
func projectPath(row snapshot.Row) string {
	dir := cmp.Or(row.Repo, row.Dir)
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

func projectName(row snapshot.Row) string {
	path := projectPath(row)
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}

// Bold marks an unread row, as a mail client does, and the selected one.
// An alias is italic, so a name you gave reads as yours.
func styleLabel(label string, row snapshot.Row, quiet, bold bool) string {
	style := theme.Plain
	switch {
	case quiet:
		return theme.Dim(label)
	case row.Alias != "":
		style = style.Italic(true)
	}
	return style.Bold(bold).Render(label)
}

func (m Model) glyph(row snapshot.Row, section triage.Section) string {
	switch {
	case section == triage.SectionSnoozed:
		return theme.Purple.Render("z")
	case isGone(row, section):
		return theme.Dim("◦")
	}
	switch row.Status {
	case triage.StatusBlocked:
		return theme.Red.Bold(true).Render("?")
	case triage.StatusError:
		return theme.Red.Bold(true).Render("✗")
	case triage.StatusWorking:
		if row.WaitingOnWork {
			return theme.Yellow.Render("◌")
		}
		return m.spinner.View()
	case triage.StatusDone:
		return theme.Green.Render("✓")
	case triage.StatusIdle:
		return theme.Dim("■")
	default:
		return theme.Dim("·")
	}
}

func (m Model) meta(row snapshot.Row, section triage.Section) string {
	now := m.now()
	ago := age(now.Sub(spokeAt(row)))
	var base string
	switch {
	case section == triage.SectionSnoozed:
		var wake string
		switch row.Snooze.Kind {
		case triage.SnoozeUntilPR:
			wake = "until PR"
		case triage.SnoozeUntilWoken:
			wake = "until woken"
		default:
			wake = "wakes in " + age(row.Snooze.Until.Sub(now))
		}
		base = theme.Purple.Render(wake)
		if row.Pinned() {
			base += theme.Cyan.Render(" ★")
		}
	case section == triage.SectionSettled:
		base = theme.Dim(statusWord(row.Status) + harnessTag(row) + " · " + ago)
	case row.Closed:
		base = theme.Dim("closed" + harnessTag(row) + " · " + ago)
	case waitsOnYou(row, section):
		base = stateBadge(row) + theme.Dim(harnessTag(row)+" · ") + waitAge(now.Sub(spokeAt(row)), m.background.dark)
	default:
		base = stateBadge(row) + theme.Dim(workTag(row)+harnessTag(row)+" · "+ago)
	}
	if pr := m.pullRequestBadge(row, section); pr != "" {
		base += theme.Dim(" · ") + pr
	}
	return base
}

// compactBadge is a narrow row's pull request: its number in its state's
// hue and one glyph for its health, so the label keeps the room. The full
// badge, health in words, is the wide row's.
func (m Model) compactBadge(row snapshot.Row, section triage.Section) string {
	pr, ok := row.Headline()
	if !ok {
		return ""
	}
	quiet := isGone(row, section)
	hue, named := prStateStyles[pr.State]
	if quiet || !named {
		hue = theme.Faint
	}
	name := "PR"
	if pr.Number != 0 {
		name = "#" + strconv.Itoa(pr.Number)
	}
	badge := hue.Underline(true).Hyperlink(pr.URL).Render(name)
	if quiet {
		return badge
	}
	if glyph := healthGlyph(pr); glyph != "" {
		badge += " " + glyph
	}
	return badge
}

func (m Model) pullRequestBadge(row snapshot.Row, section triage.Section) string {
	pr, ok := row.Headline()
	if !ok {
		return ""
	}
	badge := prBadge(pr, prName(pr), isGone(row, section))
	if more := len(row.PullRequests) - 1; more > 0 {
		badge += theme.Dim(" · +" + strconv.Itoa(more))
	}
	return badge
}

func spokeAt(row snapshot.Row) time.Time {
	if row.StateSince.IsZero() {
		return row.Began.Time
	}
	return row.StateSince.Time
}

// workTag counts a working row's open work. A row that needs you says why
// instead, and its open work is listed below it.
func workTag(row snapshot.Row) string {
	if row.Status != triage.StatusWorking || row.PRWoke || len(row.OpenWork) == 0 {
		return ""
	}
	return " · " + openWorkCount(row.OpenWork)
}

// Claude is the default; any other harness names itself.
func harnessTag(row snapshot.Row) string {
	if row.Harness == "" || row.Harness == "claude" {
		return ""
	}
	return " · " + row.Harness
}

func statusWord(status triage.Status) string {
	if status == triage.StatusError {
		return "failed"
	}
	return string(status)
}

func stateBadge(row snapshot.Row) string {
	if row.PRWoke {
		return theme.Red.Bold(true).Render("needs input")
	}
	switch row.Status {
	case triage.StatusBlocked:
		badge := "needs you"
		if row.Kind != snapshot.KindNone {
			badge += ": " + string(row.Kind)
		}
		return theme.Red.Bold(true).Render(badge)
	case triage.StatusError:
		return theme.Red.Bold(true).Render(statusWord(row.Status))
	case triage.StatusWorking:
		if row.WaitingOnWork {
			return theme.Yellow.Render("waiting")
		}
		return theme.Yellow.Render("working")
	case triage.StatusDone:
		return theme.Green.Render("done")
	default:
		return theme.Dim(string(row.Status))
	}
}

func overlay(lines, box []string, screenWidth int) []string {
	boxWidth := 0
	for _, line := range box {
		boxWidth = max(boxWidth, theme.Width(line))
	}
	left := max((screenWidth-boxWidth)/2, 0)
	top := max((len(lines)-len(box))/2, 0)
	out := slices.Clone(lines)
	for i, line := range box {
		y := top + i
		if y >= len(out) {
			break
		}
		under := ansi.Strip(out[y])
		before := theme.Pad(ansi.Truncate(under, left, ""), left)
		after := ansi.TruncateLeft(under, left+boxWidth, "")
		out[y] = theme.Pad(theme.Dim(before)+theme.Pad(line, boxWidth)+theme.Dim(after), screenWidth)
	}
	return out
}

// noticeRows is the most rows a notice wraps to in a narrow list.
const noticeRows = 3

// noticeLines draw a narrow list's notice in rows of its own above the
// footer, wrapped whole, where the header has room for a word or two.
func (m Model) noticeLines() []string {
	status := m.status()
	if m.width >= compactBelow || status == "" || m.height < chromeRows+pillRoom+noticeRows {
		return nil
	}
	hue, lead := theme.Faint, theme.Dim("· ")
	if m.fault {
		hue, lead = theme.Red, theme.Red.Bold(true).Render("✗ ")
	}
	wrapped := strings.Split(ansi.Wrap(strings.Join(strings.Fields(status), " "), max(m.width-4, 1), ""), "\n")
	if len(wrapped) > noticeRows {
		wrapped = wrapped[:noticeRows]
		wrapped[noticeRows-1] = theme.Truncate(wrapped[noticeRows-1]+" …", m.width-4)
	}
	lines := make([]string, len(wrapped))
	for i, line := range wrapped {
		if i > 0 {
			lead = "  "
		}
		lines[i] = theme.Pad(" "+lead+hue.Render(line), m.width)
	}
	return lines
}

// pillRoom is the fewest rows the list keeps for agents before it gives
// up the pill.
const pillRoom = 3

// pill warns that pull requests can't update, offers the newest release,
// or offers Rex its actions, in rows of its own above the footer so it
// hides no agent.
func (m Model) pill() []string {
	if m.height < chromeRows+pillRoom+3 {
		return nil
	}
	switch {
	case m.snap.GHMissing:
		return m.drawPill(theme.Red, "!", "Can't find gh on PATH, so pull requests aren't updating", "gh not found", "", "")
	case m.upgrading():
		return m.drawPill(theme.Yellow, "↑", "Upgrading agent-inbox to "+m.snap.Latest+"…", "Upgrading to "+m.snap.Latest+"…", "", "")
	case m.released() && m.upgrade == nil:
		return m.drawPill(theme.Blue, "↑", "agent-inbox "+m.releasedName()+" available", m.releasedName(), "", "")
	case m.released():
		return m.drawPill(theme.Blue, "↑", "agent-inbox "+m.releasedName()+" available", m.releasedName(), "U", "upgrade")
	}
	return m.rexActionsPill()
}

// rexActionsPill tells of an install the watcher made, offers one it
// would not make, or says that init.lua needs the user first.
func (m Model) rexActionsPill() []string {
	switch m.rexActions.State {
	case RexActionsInstalled:
		news := "Rex actions installed in init.lua"
		if m.rexActions.Migrated {
			news = "Pasted Rex actions replaced in init.lua"
		}
		if m.rexActions.Backup != "" {
			news += ", old one kept as " + filepath.Base(m.rexActions.Backup)
		}
		return m.drawPill(theme.Green, "✓", news, "Rex actions installed", "I", "dismiss")
	case RexActionsMissing:
		return m.drawPill(theme.Blue, "+", "Rex's init.lua has no agent-inbox actions", "No Rex actions", "I", "install")
	case RexActionsPasted:
		return m.drawPill(theme.Blue, "+", "Rex's init.lua has agent-inbox's actions pasted by hand", "Pasted Rex actions", "I", "keep them current")
	case RexActionsDamaged:
		return m.drawPill(theme.Yellow, "!", "Can't install Rex actions: `agent-inbox lua status` says why", "See agent-inbox lua status", "", "")
	}
	return nil
}

// drawPill boxes news, or short where news would not fit the width.
func (m Model) drawPill(hue lipgloss.Style, glyph, news, short, key, what string) []string {
	action := ""
	if key != "" {
		action = "   " + theme.KeyName(key) + " " + hue.Bold(true).Render(what)
	}
	text := hue.Bold(true).Render(glyph) + " " + news + action
	if theme.Width(text)+4 > m.width {
		text = hue.Bold(true).Render(glyph) + " " + short + strings.TrimPrefix(action, " ")
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(hue.GetForeground()).
		Padding(0, 1).
		MaxWidth(m.width).
		Render(text)
	lines := strings.Split(box, "\n")
	left := strings.Repeat(" ", max((m.width-lipgloss.Width(box))/2, 0))
	for i, line := range lines {
		lines[i] = theme.Pad(left+line, m.width)
	}
	return lines
}
