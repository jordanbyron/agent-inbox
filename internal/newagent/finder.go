package newagent

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"

	"github.com/jordanbyron/agent-inbox/internal/dirpicker"
	"github.com/jordanbyron/agent-inbox/internal/fuzzy"
	"github.com/jordanbyron/agent-inbox/internal/theme"
)

type finder struct {
	field fieldKey
	query string
	pick  int
}

// A sibling scan reads at most this many parent directories, and this many
// children of each, so a huge directory can't stall it.
const (
	maxParents  = 12
	maxChildren = 300
	maxRows     = 8
)

type row struct {
	parts []rowPart
	use   fuzzy.Use
	dir   string
	run   Runner
	repo  bool
}

type rowPart struct {
	text string
	// field is the fuzzy field the text is, or -1 for text between them.
	field int
}

func (f row) fields() []fuzzy.Field {
	var out []fuzzy.Field
	for _, p := range f.parts {
		if p.field >= 0 {
			weight := 1
			if p.field == 1 && f.dir != "" {
				weight = 2
			}
			out = append(out, fuzzy.Field{Text: p.text, Weight: weight})
		}
	}
	return out
}

// siblings are git repositories beside the directories picked before,
// found off the UI goroutine.
type siblings struct {
	dirs []string
}

func (m Model) scanSiblings() tea.Cmd {
	if m.scanned {
		return nil
	}
	fsys := m.opts.DirFS
	if fsys == nil {
		fsys = dirpicker.OS{}
	}
	var parents []string
	for _, dir := range m.pickedDirs() {
		if parent := filepath.Dir(dir); !slices.Contains(parents, parent) && len(parents) < maxParents {
			parents = append(parents, parent)
		}
	}
	return func() tea.Msg {
		var out siblings
		for _, parent := range parents {
			names, err := fsys.Subdirs(parent)
			if err != nil {
				continue
			}
			for _, name := range names[:min(len(names), maxChildren)] {
				if dir := filepath.Join(parent, name); fsys.IsRepo(dir) {
					out.dirs = append(out.dirs, dir)
				}
			}
		}
		return out
	}
}

func (m Model) pickedDirs() []string {
	out := slices.Clone(m.opts.RecentDirs)
	for _, dir := range slices.Sorted(maps.Keys(m.opts.DirUses)) {
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

func (m Model) dirRows() []row {
	var out []row
	seen := map[string]bool{}
	add := func(dir string, repo bool) {
		if seen[dir] {
			return
		}
		seen[dir] = true
		short := theme.ShortenHome(dir, m.opts.Home)
		parent, name := filepath.Dir(short), filepath.Base(short)
		if parent == "." || short == "/" {
			parent, name = "", short
		} else if !strings.HasSuffix(parent, "/") {
			parent += "/"
		}
		out = append(out, row{
			parts: []rowPart{{text: parent, field: 0}, {text: name, field: 1}},
			use:   m.opts.DirUses[dir], dir: dir, repo: repo,
		})
	}
	for _, dir := range m.pickedDirs() {
		add(dir, slices.Contains(m.siblingList, dir))
	}
	for _, dir := range m.siblingList {
		add(dir, true)
	}
	return out
}

// runnerRows are every combination the harnesses allow, once each by what
// it names, so the default and the model it stands for are one row.
func (m Model) runnerRows() []row {
	uses := map[string]fuzzy.Use{}
	for r, u := range m.opts.RunnerUses {
		k := m.runnerKey(r)
		was := uses[k]
		was.Uses += max(u.Uses, 1)
		if u.Last.After(was.Last) {
			was.Last = u.Last
		}
		uses[k] = was
	}
	var out []row
	seen := map[string]bool{}
	for _, h := range m.opts.Harnesses {
		for _, model := range orNone(h.Choices.Model) {
			for _, effort := range orNone(h.Choices.Effort) {
				r := Runner{Harness: h.Name, Model: model, Effort: effort}
				k := m.runnerKey(r)
				if seen[k] {
					continue
				}
				seen[k] = true
				parts := []rowPart{{text: identityOf(h.App).glyph + " ", field: -1}, {text: h.Name, field: 0}}
				for i, w := range m.runnerWords(h, r) {
					sep := " "
					if i > 0 {
						sep = " · "
					}
					parts = append(parts, rowPart{text: sep, field: -1}, rowPart{text: w.text, field: i + 1})
				}
				out = append(out, row{parts: parts, use: uses[k], run: r})
			}
		}
	}
	return out
}

func orNone(values []string) []string {
	if len(values) == 0 {
		return []string{""}
	}
	return values
}

func (m Model) runnerKey(r Runner) string {
	return r.Harness + "\x00" + m.runnerBrief(r)
}

func (m Model) findRows() []row {
	if m.find.field == fieldDir {
		return m.dirRows()
	}
	return m.runnerRows()
}

func (m Model) ranked() ([]row, []fuzzy.Match) {
	rows := m.findRows()
	candidates := make([]fuzzy.Candidate, len(rows))
	for i, r := range rows {
		candidates[i] = fuzzy.Candidate{Fields: r.fields(), Use: r.use}
	}
	return rows, fuzzy.Rank(m.find.query, candidates, m.opts.Now())
}

func startsPath(text string) bool {
	return strings.HasPrefix(text, "/") || strings.HasPrefix(text, "~") || strings.HasPrefix(text, ".")
}

func (m *Model) openFinder(text string) tea.Cmd {
	m.find = finder{field: m.focus, query: text}
	if m.focus == fieldDir {
		return m.scanSiblings()
	}
	return nil
}

func (m *Model) pressFinder(key, text string) tea.Cmd {
	rows, matches := m.ranked()
	switch key {
	case "ctrl+c":
		return m.cancel()
	case "esc":
		m.find = finder{}
	case "up", "ctrl+p":
		m.find.pick = max(m.find.pick-1, 0)
	case "down", "ctrl+n":
		m.find.pick = min(m.find.pick+1, max(len(matches)-1, 0))
	case "backspace":
		if q := m.find.query; q != "" {
			m.find.query, m.find.pick = q[:len(q)-len(lastGrapheme(q))], 0
		}
	case "enter", "tab", "shift+tab", "ctrl+s", "ctrl+o":
		if len(matches) > 0 {
			m.take(rows[matches[min(m.find.pick, len(matches)-1)].Index])
		}
		m.find = finder{}
		switch key {
		case "tab":
			m.move(1)
		case "shift+tab":
			m.move(-1)
		case "ctrl+s", "ctrl+o":
			return m.submit(key == "ctrl+o")
		}
	default:
		if text == "" {
			return nil
		}
		if m.find.field == fieldDir && m.find.query == "" && startsPath(text) {
			m.find = finder{}
			m.browse(key, text)
			return nil
		}
		m.find.query, m.find.pick = m.find.query+text, 0
	}
	return nil
}

// browse opens the path picker on a path typed from scratch.
func (m *Model) browse(key, text string) {
	m.dir.Press("ctrl+u", "")
	m.dir.Press(key, text)
}

func lastGrapheme(s string) string {
	g := uniseg.NewGraphemes(s)
	last := ""
	for g.Next() {
		last = g.Str()
	}
	return last
}

func (m *Model) take(f row) {
	if f.dir != "" {
		m.dir.Choose(f.dir)
		return
	}
	m.use(f.run)
}

func (m Model) finderLines(width, rows int) []string {
	cursor := m.cursor().Cursor(" ")
	label := m.drawerLabel(width)
	lines := []string{label + m.accent().Render(m.find.query) + cursor}
	all, matches := m.ranked()
	if len(matches) == 0 {
		return append(lines, theme.Dim("  nothing matches "+m.find.query))
	}
	shown := matches[:min(len(matches), max(rows-1, 1), maxRows)]
	pick := min(m.find.pick, len(matches)-1)
	if pick >= len(shown) {
		shown = matches[pick-len(shown)+1 : pick+1]
	}
	for _, match := range shown {
		on := match.Index == matches[pick].Index
		lines = append(lines, theme.Truncate(m.findRow(fitRow(all[match.Index], width), match, on), width))
	}
	if more := len(matches) - len(shown); more > 0 {
		lines[len(lines)-1] = theme.Pad(lines[len(lines)-1], width-12) + theme.Dim(theme.Pad("+"+strconv.Itoa(more)+" more", 12))
	}
	return lines
}

// fitRow drops a directory's parents for "…/" when the row is too wide, so
// its name and git mark stay.
func fitRow(r row, width int) row {
	w := 2
	for _, p := range r.parts {
		w += theme.Width(p.text)
	}
	if r.repo {
		w += 5
	}
	if r.dir == "" || w <= width || r.parts[0].text == "" {
		return r
	}
	r.parts = slices.Clone(r.parts)
	r.parts[0] = rowPart{text: "…/", field: -1}
	return r
}

func (m Model) findRow(f row, match fuzzy.Match, on bool) string {
	text, hit := m.accent(), m.accent().Bold(true).Underline(true)
	marker := "  "
	if on {
		marker = m.accent().Render("▶") + " "
		text = text.Bold(true)
	} else {
		text = lipgloss.NewStyle()
	}
	var b strings.Builder
	b.WriteString(marker)
	for _, p := range f.parts {
		if p.field < 0 {
			b.WriteString(theme.Dim(p.text))
			continue
		}
		var hits []int
		if p.field < len(match.Hits) {
			hits = match.Hits[p.field]
		}
		for i, r := range []rune(p.text) {
			style := text
			if slices.Contains(hits, i) {
				style = hit
			}
			b.WriteString(style.Render(string(r)))
		}
	}
	if f.repo {
		b.WriteString("  " + theme.Dim("git"))
	}
	return b.String()
}
