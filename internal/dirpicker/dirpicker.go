// Package dirpicker is the new-agent form's Directory field: a path shown on
// one row, and a picker it opens to browse, filter and choose a directory.
package dirpicker

import (
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jordanbyron/agent-inbox/internal/editor"
)

const maxRecents = 5

// Picker is the chosen directory and, while open, the picker choosing it.
type Picker struct {
	dirs   FS
	base   string
	home   string
	chosen string

	open bool
	text editor.Buffer
	// opened is the text as the picker opened; recents show until it changes.
	opened string

	recents     []string
	liveRecents []entry
	// history is the directory the picker started on and then the recent
	// ones, which Left and Right step through while it is closed.
	history []string

	listing   listed
	requested string

	// pick is the highlighted row, or -1 for the row a fresh list starts
	// on: "." to keep the directory, or a fragment's first match.
	pick int
	// landOn names the row to highlight once the pending read arrives.
	landOn string
}

type row struct {
	entry
	here   bool
	recent bool
}

// New returns a picker holding dir. Relative paths typed into it are taken
// from dir, ~ is home, and recents are offered at the top when it opens.
func New(dir, home string, recents []string, dirs FS) Picker {
	if dirs == nil {
		dirs = OS{}
	}
	history := []string{filepath.Clean(dir)}
	for _, r := range recents {
		if r = filepath.Clean(r); !slices.Contains(history, r) {
			history = append(history, r)
		}
	}
	return Picker{dirs: dirs, base: dir, home: home, chosen: filepath.Clean(dir), recents: recents, history: history, pick: -1}
}

// HasRecent reports whether Left and Right have another directory to
// step to.
func (p Picker) HasRecent() bool {
	return len(p.history) > 1
}

// Choose takes dir as the directory chosen, as the form's finder picks it.
func (p *Picker) Choose(dir string) {
	p.chosen = filepath.Clean(dir)
}

// Dir is the absolute directory chosen. It changes only when the picker
// closes on one, never while browsing.
func (p Picker) Dir() string {
	return p.chosen
}

// IsOpen reports whether the picker has the screen and every key.
func (p Picker) IsOpen() bool {
	return p.open
}

// Sync reads what the list needs while the picker is open.
func (p *Picker) Sync() tea.Cmd {
	if !p.open {
		return nil
	}
	var cmds []tea.Cmd
	if len(p.recents) > 0 {
		cmds = append(cmds, checkRecents(p.dirs, p.recents, p.home))
		p.recents = nil
	}
	if dir := p.typed(); dir != p.requested {
		p.requested = dir
		cmds = append(cmds, read(p.dirs, dir))
	}
	return tea.Batch(cmds...)
}

// Update takes the result of a read, dropping one for a path the text has
// since left.
func (p *Picker) Update(msg tea.Msg) {
	switch msg := msg.(type) {
	case listed:
		if msg.path != p.requested {
			return
		}
		p.listing = msg
		if p.landOn != "" {
			p.pick, p.landOn = p.rowNamed(p.landOn), ""
		}
	case recentsChecked:
		p.liveRecents = msg
	}
}

// Press handles a key. Closed, the field opens on Enter, Backspace, Ctrl-U
// or typing, and the typing goes into the picker, and Left and Right step
// through the recent directories; it reports false for any other key, the
// form's to move or start with. Open, it takes every key.
func (p *Picker) Press(key, text string) bool {
	if p.open {
		p.pressOpen(key, text)
		return true
	}
	switch {
	case (key == "left" || key == "right") && p.HasRecent():
		p.step(map[string]int{"left": -1, "right": 1}[key])
	case key == "enter":
		p.show()
	case key == "backspace" || key == "ctrl+u" || text != "":
		p.show()
		p.pressOpen(key, text)
	default:
		return false
	}
	return true
}

// Stops are the directories Left and Right step through, and the chosen one's index.
func (p Picker) Stops() ([]string, int) {
	if at := slices.Index(p.history, p.chosen); at >= 0 {
		return p.history, at
	}
	return append([]string{p.chosen}, p.history...), 0
}

// step chooses the next stop, as Left and Right change every other field,
// passing over a directory that has gone.
func (p *Picker) step(delta int) {
	stops, at := p.Stops()
	for range stops {
		at = ((at+delta)%len(stops) + len(stops)) % len(stops)
		if _, err := p.dirs.Subdirs(stops[at]); err == nil {
			p.chosen = stops[at]
			return
		}
	}
}

// Paste opens the picker and types text into it, starting over for a
// whole path.
func (p *Picker) Paste(text string) {
	if !p.open {
		p.show()
	}
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if strings.HasPrefix(text, "/") || strings.HasPrefix(text, "~") {
		p.text.Replace(text)
	} else {
		p.text.Insert(text)
	}
	p.pick = -1
}

// Left, Right and Tab browse rather than move the cursor: the text is a
// path to walk, and Ctrl-A and Ctrl-E still reach its ends.
func (p *Picker) pressOpen(key, text string) {
	rows, at := p.rows(), p.highlight()
	switch key {
	case "up":
		if len(rows) > 0 {
			p.pick = max(at-1, 0)
		}
	case "down":
		if len(rows) > 0 {
			p.pick = min(at+1, len(rows)-1)
		}
	case "enter":
		if at >= 0 {
			p.chosen = rows[at].path
			p.close()
		}
	case "esc":
		p.close()
	case "right", "tab":
		if at >= 0 && !rows[at].here {
			p.descend(rows[at].path, "")
		}
	case "left":
		p.toParent()
	case "backspace":
		typed := p.text.String()
		if strings.HasSuffix(typed, "/") && typed != "/" && p.text.Head() == typed {
			p.toParent()
			return
		}
		p.edit(key, text)
	default:
		p.edit(key, text)
	}
}

func (p *Picker) show() {
	p.open, p.pick, p.landOn = true, -1, ""
	p.text = editor.New(asTyped(p.chosen, p.home))
	p.opened = p.text.String()
}

// Close closes the picker on the directory it had, as Esc does.
func (p *Picker) Close() {
	p.close()
}

func (p *Picker) close() {
	p.open, p.requested, p.listing = false, "", listed{}
}

func (p *Picker) descend(dir, landOn string) {
	p.text.Replace(asTyped(dir, p.home))
	p.pick, p.landOn = -1, landOn
}

// toParent leaves the directory listed, which is not the text's when the
// text ends in a fragment. Backspace opening the field comes before any
// listing, and the text then names a directory.
func (p *Picker) toParent() {
	dir := p.listing.dir
	if p.listing.path == "" {
		dir = p.typed()
	}
	if parent := filepath.Dir(dir); parent != dir {
		p.descend(parent, filepath.Base(dir))
	}
}

// Typing // or /~ starts the path over, as in Emacs's find-file.
func (p *Picker) edit(key, text string) {
	if !p.text.Press(key, text) {
		return
	}
	p.pick = -1
	typed := p.text.String()
	if p.text.Head() == typed {
		switch {
		case strings.HasSuffix(typed, "//"):
			p.text.Replace("/")
		case strings.HasSuffix(typed, "/~"):
			p.text.Replace("~")
		}
	}
}

func (p Picker) typed() string {
	return expandPath(strings.TrimSpace(p.text.String()), p.base, p.home)
}

func (p Picker) showRecents() bool {
	return p.text.String() == p.opened
}

// place splits the text into the directory listed and the fragment of a
// name typed after it.
func (p Picker) place() (dir, fragment string, ok bool) {
	typed, listed := p.typed(), p.listing.dir
	if p.listing.path == "" {
		return "", "", false
	}
	if typed == listed {
		if strings.HasSuffix(strings.TrimSpace(p.text.String()), "/.") {
			return listed, ".", true
		}
		return listed, "", true
	}
	rel, err := filepath.Rel(listed, typed)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", "", false
	}
	first, _, _ := strings.Cut(rel, "/")
	return listed, first, true
}

// rows lead with . to keep the directory, then the recent ones, then the
// directory's own. A name typed instead matches the recent directories
// as well as the directory's own, the recent ones first.
func (p Picker) rows() []row {
	dir, fragment, listed := p.place()
	listed = listed && p.listing.err == nil
	var out []row
	if listed && fragment == "" {
		out = append(out, row{name: ".", path: dir, repo: p.listing.repo, here: true})
	}
	for _, e := range p.recentRows(fragment) {
		out = append(out, row{entry: e, recent: true})
	}
	if listed {
		for _, e := range match(p.listing.entries, fragment) {
			out = append(out, row{entry: e})
		}
	}
	return out
}

// recentRows are the recent directories offered for the text: all of
// them as the picker opens, those whose name matches a fragment after.
// The directory the picker opened on is the . row, so it is left out.
func (p Picker) recentRows(fragment string) []entry {
	var out []entry
	for _, e := range p.liveRecents {
		switch {
		case len(out) == maxRecents || e.path == p.chosen:
		case p.showRecents():
			out = append(out, e)
		case fragment != "" && fragment != "." && len(match([]entry{{name: filepath.Base(e.path)}}, fragment)) > 0:
			out = append(out, e)
		}
	}
	return out
}

// highlight is the row Enter takes, or -1 for none.
func (p Picker) highlight() int {
	rows := p.rows()
	if p.pick >= 0 {
		return min(p.pick, len(rows)-1)
	}
	// Until the listing arrives the recents stand alone, and Enter waits
	// for . rather than take one of them.
	for i, r := range rows {
		if !r.recent || !p.showRecents() {
			return i
		}
	}
	return -1
}

func (p Picker) rowNamed(name string) int {
	for i, r := range p.rows() {
		if !r.recent && !r.here && r.name == name {
			return i
		}
	}
	return -1
}
