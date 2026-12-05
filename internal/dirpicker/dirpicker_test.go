package dirpicker_test

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/dirpicker"
	"github.com/jordanbyron/agent-inbox/internal/theme"
)

const home = "/home"

type tree struct {
	dirs   map[string][]string
	repos  map[string]bool
	denied map[string]bool
}

func (t tree) Subdirs(dir string) ([]string, error) {
	if t.denied[dir] {
		return nil, fmt.Errorf("listing %s: %w", dir, &fs.PathError{Op: "open", Path: dir, Err: fs.ErrPermission})
	}
	names, ok := t.dirs[dir]
	if !ok {
		return nil, fmt.Errorf("listing %s: %w", dir, fs.ErrNotExist)
	}
	return names, nil
}

func (t tree) IsRepo(dir string) bool {
	return t.repos[dir]
}

func newTree() tree {
	t := tree{
		dirs: map[string][]string{
			"/":               {"home"},
			"/home":           {"code", "notes", "secret", ".config"},
			"/home/.config":   {},
			"/home/notes":     {},
			"/home/code":      {"zapp", "bap", "Apricot", "app", ".cache"},
			"/home/code/app":  {"src"},
			"/home/code/zapp": {},
		},
		repos:  map[string]bool{"/home/code/app": true},
		denied: map[string]bool{"/home/secret": true},
	}
	for _, dir := range []string{"bap", "Apricot", ".cache", "app/src"} {
		t.dirs["/home/code/"+dir] = []string{}
	}
	return t
}

// driver runs each read at once, where Bubble Tea would run it later.
type driver struct {
	t *testing.T
	p dirpicker.Picker
}

// field returns a picker on start, closed as the form first shows it.
func field(t *testing.T, start string, recents ...string) *driver {
	t.Helper()
	return &driver{t: t, p: dirpicker.New(start, home, recents, newTree())}
}

// open returns a picker on start, opened with Enter.
func open(t *testing.T, start string, recents ...string) *driver {
	t.Helper()
	d := field(t, start, recents...)
	d.press("enter")
	return d
}

func (d *driver) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			d.run(c)
		}
		return
	}
	d.p.Update(cmd())
}

func (d *driver) press(keys ...string) bool {
	handled := true
	for _, k := range keys {
		text := ""
		if len([]rune(k)) == 1 {
			text = k
		}
		handled = d.p.Press(k, text)
		d.run(d.p.Sync())
	}
	return handled
}

func (d *driver) typing(text string) *driver {
	for _, r := range text {
		d.press(string(r))
	}
	return d
}

func (d *driver) lines() []string {
	var out []string
	for _, line := range append([]string{d.p.Input(58)}, d.p.List(60, 18, theme.Cyan)...) {
		out = append(out, strings.Join(strings.Fields(ansi.Strip(line)), " "))
	}
	return out
}

// text is the path being typed, on the picker's first line.
func (d *driver) text() string {
	return d.lines()[0]
}

// rows fold the padding, so "▶ app/   git" reads "▶ app/ git".
func (d *driver) rows() []string {
	var out []string
	for _, line := range d.lines()[1:] {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestRows(t *testing.T) {
	many := []string{"/home/code/zapp", "/home/code/bap", "/home/code/Apricot", "/home/code/app", "/home/notes", "/home/code/app/src"}
	cases := []struct {
		name    string
		start   string
		recents []string
		typed   string
		want    []string
	}{
		{
			name: "browsing highlights . then lists the directories sorted, case aside, without hidden ones", start: "/home/code",
			want: []string{"▶ . this directory", "app/ git", "Apricot/", "bap/", "zapp/"},
		},
		{
			name: ". says when the directory is a repository", start: "/home/code/app",
			want: []string{"▶ . this directory git", "src/"},
		},
		{
			name: "a fragment puts prefix matches before substring ones and highlights the first", start: "/home/code", typed: "ap",
			want: []string{"▶ app/ git", "Apricot/", "bap/", "zapp/"},
		},
		{
			name: "a fragment matches whatever its case", start: "/home/code", typed: "APR",
			want: []string{"▶ Apricot/"},
		},
		{
			name: "a fragment starting with a dot shows hidden directories", start: "/home/code", typed: ".",
			want: []string{"▶ .cache/"},
		},
		{
			name: "a directory that cannot be read says so", start: "/home/secret",
			want: []string{"can't read ~/secret: permission denied"},
		},
		{
			name: "a path that does not exist filters its deepest existing directory", start: "/home/code", typed: "zz/y",
			want: []string{"nothing in ~/code matches zz"},
		},
		{
			name: "recents follow . under a heading, skipping missing ones", start: "/home/code",
			recents: []string{"/home/notes", "/gone", "/home/code/app"},
			want: []string{
				"▶ . this directory", "recent", "~/notes", "~/code/app git", "in ~/code", "app/ git", "Apricot/", "bap/", "zapp/",
			},
		},
		{
			name: "recents leave out the directory itself, which is .", start: "/home/code/app",
			recents: []string{"/home/code/app", "/home/notes"},
			want:    []string{"▶ . this directory git", "recent", "~/notes", "in ~/code/app", "src/"},
		},
		{
			name: "recents stop at five", start: "/home/notes", recents: many,
			want: []string{"▶ . this directory", "recent", "~/code/zapp", "~/code/bap", "~/code/Apricot", "~/code/app git", "~/code/app/src"},
		},
		{
			name: "a name typed matches the recents too, ahead of the directory's own", start: "/home/code/app",
			recents: []string{"/home/notes", "/home/code/zapp"}, typed: "s",
			want: []string{"recent", "▶ ~/notes", "in ~/code/app", "src/"},
		},
		{
			name: "a name typed finds a recent where nothing in the directory matches", start: "/home/code",
			recents: []string{"/home/notes"}, typed: "no",
			want: []string{"recent", "▶ ~/notes"},
		},
		{
			name: "recents go once the text changes", start: "/home/code", recents: []string{"/home/notes"}, typed: "a",
			want: []string{"▶ app/ git", "Apricot/", "bap/", "zapp/"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := open(t, tc.start, tc.recents...).typing(tc.typed)
			require.Equal(t, tc.want, d.rows())
		})
	}
}

func TestOpening(t *testing.T) {
	t.Run("Enter opens on the directory, ready to type a name in it", func(t *testing.T) {
		d := field(t, "/home/code")
		require.True(t, d.press("enter"))
		require.True(t, d.p.IsOpen())
		require.Equal(t, "~/code/", d.text())
	})

	t.Run("typing opens it with the typing in", func(t *testing.T) {
		d := field(t, "/home/code").typing("ap")
		require.True(t, d.p.IsOpen())
		require.Equal(t, "~/code/ap", d.text())
	})

	t.Run("Backspace opens it on the parent", func(t *testing.T) {
		d := field(t, "/home/code/app")
		d.press("backspace")
		require.Equal(t, "~/code/", d.text())
		require.Contains(t, d.rows(), "▶ app/ git")
	})

	t.Run("a paste opens it", func(t *testing.T) {
		d := field(t, "/home/code")
		d.p.Paste("/home/notes\n")
		require.True(t, d.p.IsOpen())
	})

	cases := []string{"up", "down", "left", "right", "tab", "shift+tab", "esc", "ctrl+s"}
	// With no recent directory, Left and Right have nothing to step to.
	for _, key := range cases {
		t.Run(key+" is the form's", func(t *testing.T) {
			d := field(t, "/home/code")
			require.False(t, d.press(key))
			require.False(t, d.p.IsOpen())
		})
	}
}

func TestChoosing(t *testing.T) {
	t.Run("Enter right away keeps the directory", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("enter")
		require.False(t, d.p.IsOpen())
		require.Equal(t, "/home/code", d.p.Dir())
	})

	t.Run("Enter takes the highlighted directory", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "down", "enter")
		require.False(t, d.p.IsOpen())
		require.Equal(t, "/home/code/Apricot", d.p.Dir())
	})

	t.Run("Enter takes a fragment's first match", func(t *testing.T) {
		d := open(t, "/home/code").typing("apr")
		d.press("enter")
		require.Equal(t, "/home/code/Apricot", d.p.Dir())
	})

	t.Run("Down, Enter takes the last other directory", func(t *testing.T) {
		d := open(t, "/home/code", "/home/code", "/home/notes")
		d.press("down", "enter")
		require.Equal(t, "/home/notes", d.p.Dir())
	})

	t.Run("a typed name and Enter takes a recent", func(t *testing.T) {
		d := open(t, "/home/code", "/home/notes").typing("not")
		d.press("enter")
		require.Equal(t, "/home/notes", d.p.Dir())
	})

	t.Run("Enter with nothing matching stays open, and isn't offered", func(t *testing.T) {
		d := open(t, "/home/code").typing("zzz")
		require.NotContains(t, d.p.Hints(), "use")
		d.press("enter")
		require.True(t, d.p.IsOpen())
		require.Equal(t, "/home/code", d.p.Dir())
	})

	t.Run("Esc closes it on the directory it had", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "right", "esc")
		require.False(t, d.p.IsOpen())
		require.Equal(t, "/home/code", d.p.Dir())
	})

	t.Run("Dir does not follow browsing", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "right")
		require.Equal(t, "/home/code", d.p.Dir())
	})

	t.Run("it opens again on what was chosen", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "enter", "enter")
		require.Equal(t, "~/code/app/", d.text())
	})
}

func TestBrowsing(t *testing.T) {
	t.Run("Right goes into a row and highlights .", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "right")
		require.Equal(t, "~/code/app/", d.text())
		require.Equal(t, []string{"▶ . this directory git", "src/"}, d.rows())
	})

	t.Run("Tab goes in as Right does, completing a fragment", func(t *testing.T) {
		d := open(t, "/home/code").typing("apr")
		d.press("tab")
		require.Equal(t, "~/code/Apricot/", d.text())
	})

	t.Run("Right on . stays put", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("right")
		require.Equal(t, "~/code/", d.text())
	})

	t.Run("Left goes to the parent and highlights the directory it left", func(t *testing.T) {
		d := open(t, "/home/code/app")
		d.press("left")
		require.Equal(t, "~/code/", d.text())
		require.Contains(t, d.rows(), "▶ app/ git")
	})

	t.Run("Left at the root stays there", func(t *testing.T) {
		d := open(t, "/")
		d.press("left")
		require.Equal(t, "/", d.text())
	})

	t.Run("Backspace after a slash goes to the parent", func(t *testing.T) {
		d := open(t, "/home/code/app")
		d.press("backspace")
		require.Equal(t, "~/code/", d.text())
	})

	t.Run("Backspace in a fragment deletes as usual", func(t *testing.T) {
		d := open(t, "/home/code").typing("ap")
		d.press("backspace")
		require.Equal(t, "~/code/a", d.text())
	})

	t.Run("Up and Down stop at the ends", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("up")
		require.Equal(t, "▶ . this directory", d.rows()[0])
		d.press("down", "down", "down", "down", "down", "down")
		require.Equal(t, "▶ zapp/", d.rows()[4])
	})

	t.Run("typing again highlights the first match", func(t *testing.T) {
		d := open(t, "/home/code")
		d.press("down", "down", "down")
		d.typing("z")
		require.Equal(t, "▶ zapp/", d.rows()[0])
	})
}

func TestTypingAWholePath(t *testing.T) {
	cases := []struct {
		name  string
		typed string
		want  string
	}{
		{"/ starts over at the root", "/", "/"},
		{"~ starts over at home", "~", "~"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, open(t, "/home/code").typing(tc.typed).text())
		})
	}

	t.Run("a pasted path replaces the text", func(t *testing.T) {
		d := open(t, "/home/code")
		d.p.Paste("/home/notes\n")
		require.Equal(t, "/home/notes", d.text())
	})

	t.Run("a pasted name is typed in", func(t *testing.T) {
		d := open(t, "/home/code")
		d.p.Paste("app")
		d.press("enter")
		require.Equal(t, "/home/code/app", d.p.Dir())
	})
}

func TestARelativePathIsFromTheStart(t *testing.T) {
	d := open(t, "/home/code")
	d.press("ctrl+u")
	d.typing("app/src")
	d.press("enter")
	require.Equal(t, filepath.Join("/home/code", "app", "src"), d.p.Dir())
}

func TestAStaleReadIsIgnored(t *testing.T) {
	d := open(t, "/home/code")
	for _, k := range []string{"a", "p", "p"} {
		d.p.Press(k, k)
	}
	stale := d.p.Sync()
	d.press("backspace", "backspace", "backspace")
	require.Equal(t, "~/code/", d.text())
	d.run(stale)
	require.Equal(t, []string{"▶ . this directory", "app/ git", "Apricot/", "bap/", "zapp/"}, d.rows())
}

func TestADeepRecentKeepsItsName(t *testing.T) {
	deep := "/home/code/app/src"
	d := open(t, "/home/code", deep)
	var lines []string
	for _, line := range d.p.List(18, 18, theme.Cyan) {
		lines = append(lines, strings.TrimSpace(ansi.Strip(line)))
	}
	require.Contains(t, lines, "…/app/src")
}

func TestLeftAndRightStepThroughRecents(t *testing.T) {
	d := field(t, "/home/code", "/home/notes", "/gone", "/home/code/app")
	require.True(t, d.press("right"))
	require.False(t, d.p.IsOpen())
	require.Equal(t, "/home/notes", d.p.Dir())
	d.press("right")
	require.Equal(t, "/home/code/app", d.p.Dir(), "/gone is passed over")
	d.press("right")
	require.Equal(t, "/home/code", d.p.Dir(), "it wraps around to where it started")
	d.press("left")
	require.Equal(t, "/home/code/app", d.p.Dir())
}

func TestADeepDirectoryKeepsItsNameOnTheField(t *testing.T) {
	d := field(t, "/home/code/app/src")
	require.Equal(t, "…/app/src", ansi.Strip(d.p.Row(9, false)))
}

func TestTheChosenPathIsCutAtASegment(t *testing.T) {
	cases := []struct {
		width int
		want  string
	}{
		{40, "~/code/agent-inbox-for-billing/src"},
		{30, "…/agent-inbox-for-billing/src"},
		{20, "…/src"},
		{4, "…src"},
	}
	for _, tc := range cases {
		d := field(t, "/home/code/agent-inbox-for-billing/src")
		require.Equal(t, tc.want, d.p.Row(tc.width, false), "width %d", tc.width)
	}
}
