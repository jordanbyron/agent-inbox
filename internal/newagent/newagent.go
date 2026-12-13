// Package newagent is the new-agent form: a Bubble Tea model that collects what
// to start and returns it. Starting the agent is the caller's work.
package newagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jordanbyron/agent-inbox/internal/dirpicker"
	"github.com/jordanbyron/agent-inbox/internal/editor"
	"github.com/jordanbyron/agent-inbox/internal/fuzzy"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/images"
	"github.com/jordanbyron/agent-inbox/internal/slash"
	"github.com/jordanbyron/agent-inbox/internal/theme"
)

// Session is a Rex session the agent can start in.
type Session struct {
	ID    string
	Label string
}

// Options is what the form needs from outside.
type Options struct {
	// Harnesses are the harnesses offered, the first one chosen.
	Harnesses harness.Set
	// Runners are the combinations started before, most recent first,
	// which Left and Right step through on the runner.
	Runners []Runner
	// ModelIDs maps, for each harness by name, a model alias to the full id
	// it ran as when last started, so the form can name its version.
	ModelIDs map[string]map[string]string
	// DirUses and RunnerUses say how often and lately each directory and
	// runner was picked, which the finders rank by.
	DirUses    map[string]fuzzy.Use
	RunnerUses map[Runner]fuzzy.Use
	// Defaults tells what a harness starts on in dir when given no model or
	// effort. Nil tells nothing, and the form says "default model".
	Defaults func(r harness.Harness, dir string) harness.Default
	// Usage tells how much of its subscription a harness has used, read once
	// when the form opens. Nil tells nothing.
	Usage func(r harness.Harness) []harness.Window
	// Sessions are the Rex sessions offered besides a new one.
	Sessions []Session
	// CurrentSession is the id of the session the form starts on; with
	// none of Sessions matching, it starts on a new session.
	CurrentSession string
	// Dir is the directory the form starts with.
	Dir string
	// RecentDirs are directories agents started in before, most recent
	// first, offered while Directory is left as it started.
	RecentDirs []string
	// DirFS is the filesystem Directory browses, the real one when nil.
	DirFS dirpicker.FS
	// WorktreeDefault is config's worktree.default: whether Worktree starts
	// on yes in a git repository.
	WorktreeDefault bool
	// WorktreeBranch is config's worktree.branch, the branch a worktree is
	// made on with {name} filled in; "{name}" when empty.
	WorktreeBranch string
	// InRepo reports whether a directory is in a git repository.
	InRepo func(dir string) bool
	// UntrustedRoot returns the repository root holding dir when the
	// harness does not trust it, so a worktree made from it would stop on
	// the harness's trust prompt, and "" otherwise. Nil never asks.
	UntrustedRoot func(r harness.Harness, dir string) string
	// Home is where ~ points.
	Home string
	Now  func() time.Time
	// Clipboard is read for an image or text on Ctrl-V or an empty paste.
	Clipboard images.Clipboard
	// ImageDir is where a pasted image is saved.
	ImageDir string
	// Output is where the form draws, stdout when nil. A caller that prints
	// to stdout itself draws the form somewhere else.
	Output io.Writer
	// Again is what the user chose last time, to choose again after the
	// agent failed to start; Problem says why it failed. Dir is taken
	// from Again in place of Dir.
	Again   *Result
	Problem string
}

// Runner is who runs the agent: a harness with its model and effort, ""
// where the harness offers none.
type Runner struct {
	Harness string
	Model   string
	Effort  string
}

// Result is what the user chose.
type Result struct {
	// Prompt has each attached file written as the harness mentions one.
	Prompt  string `json:"prompt"`
	Harness string `json:"harness"`
	// Name is empty when the user left it so; the caller makes one from
	// the prompt.
	Name string `json:"name"`
	// Dir is an absolute path.
	Dir string `json:"dir"`
	// Session is the Rex session's id, or "" for a new session.
	Session string `json:"session"`
	// Model, Effort and Permissions are "" when the harness offers none.
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Permissions string `json:"permissions"`
	Worktree    bool   `json:"worktree"`
	// ShowTab says to show the agent's tab once it starts.
	ShowTab bool `json:"show_tab"`
	// TrustRoot is the repository root the user agreed the harness should
	// trust before starting, or "".
	TrustRoot string `json:"trust_root,omitempty"`
}

// Run shows the form until the user starts the agent or cancels, and
// reports false when they canceled.
func Run(ctx context.Context, opts Options) (Result, bool, error) {
	if len(opts.Harnesses) == 0 {
		return Result{}, false, errors.New("starting the form: no harnesses")
	}
	// The program detects the terminal's color profile and NO_COLOR, and
	// brings the form's colors down to match.
	options := []tea.ProgramOption{tea.WithContext(ctx)}
	if opts.Output != nil {
		options = append(options, tea.WithOutput(opts.Output))
	}
	final, err := tea.NewProgram(New(opts), options...).Run()
	if err != nil {
		return Result{}, false, fmt.Errorf("running the form: %w", err)
	}
	m, ok := final.(Model)
	if !ok || !m.submitted {
		return Result{}, false, nil
	}
	return m.result, true, nil
}

type fieldKey int

// The fields go in the order people change them, most often first: the
// directory, then who runs it.
const (
	fieldPrompt fieldKey = iota
	fieldDir
	fieldRunner
	fieldName
	fieldSession
	fieldPermissions
	fieldWorktree
	// fieldStart is the Start button, the last stop before Tab wraps.
	fieldStart
)

var fieldLabels = map[fieldKey]string{
	fieldPrompt:      "Prompt",
	fieldDir:         "Directory",
	fieldRunner:      "Runner",
	fieldName:        "Name",
	fieldSession:     "Rex session",
	fieldPermissions: "Permissions",
	fieldWorktree:    "Worktree",
}

const newSession = "new session"

// Model is the form.
type Model struct {
	opts Options

	width, height int
	focus         fieldKey

	prompt, name editor.Buffer
	dir          dirpicker.Picker
	choices      map[fieldKey]*choice
	runner       runnerPicks
	// defaults are what each harness starts on in the chosen directory, by
	// harness name, read again when the directory changes.
	defaults map[string]harness.Default
	// usage is each harness's subscription usage, by harness name.
	usage map[string][]harness.Window

	find finder
	// siblingList are the repositories found beside the directories picked
	// before, once scanned.
	siblingList []string
	scanned     bool

	inRepo  bool
	repoFor string

	commands    []slash.Command
	commandsFor string
	menuPick    int
	// dismissed is the query Esc closed the menu on, so it stays shut
	// until the query changes.
	dismissed    string
	hasDismissed bool

	problem string
	// invalid says the problem is with the focused field, which Start
	// refused, so the field shows it as well as the footer.
	invalid        bool
	confirmDiscard bool
	// confirmTrust is the untrusted repository root asked about on Start,
	// with the result waiting in result until the user answers.
	confirmTrust string

	submitted bool
	result    Result

	dark bool
}

// New returns the form, focused on the prompt.
func New(opts Options) Model {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.InRepo == nil {
		opts.InRepo = func(string) bool { return false }
	}
	m := Model{
		// Most terminals that run agents are dark, until the terminal says.
		dark:   true,
		opts:   opts,
		prompt: editor.New(""),
		name:   editor.New(""),
		dir:    dirpicker.New(opts.Dir, opts.Home, opts.RecentDirs, opts.DirFS),
		choices: map[fieldKey]*choice{
			fieldSession:     sessionChoice(opts.Sessions, opts.CurrentSession),
			fieldPermissions: {},
			fieldWorktree:    {values: []string{"no", "yes"}},
		},
		runner: newRunnerPicks(),
	}
	for _, r := range opts.Harnesses {
		m.runner.parts[partHarness].values = append(m.runner.parts[partHarness].values, r.Name)
	}
	m.chooseHarness()
	m.readUsage()
	m.refresh()
	if opts.Again != nil {
		m.again(*opts.Again)
	}
	m.runner.startedThenRecent = m.recentRunners(opts.Runners)
	m.problem = opts.Problem
	return m
}

// again fills the form in as the user had it. An attachment comes back as
// the text the harness was to read for it, which it still reads the same.
func (m *Model) again(r Result) {
	m.prompt, m.name = editor.New(r.Prompt), editor.New(r.Name)
	m.dir = dirpicker.New(r.Dir, m.opts.Home, m.opts.RecentDirs, m.opts.DirFS)
	m.use(Runner{Harness: r.Harness, Model: r.Model, Effort: r.Effort})
	m.choices[fieldSession].choose(r.Session)
	m.choices[fieldPermissions].choose(r.Permissions)
	m.refresh()
	m.choices[fieldWorktree].pick = boolIndex(r.Worktree)
}

func sessionChoice(sessions []Session, current string) *choice {
	c := &choice{pick: len(sessions)}
	for i, s := range sessions {
		c.values = append(c.values, s.ID)
		c.labels = append(c.labels, s.Label)
		if s.ID == current {
			c.pick = i
		}
	}
	c.values = append(c.values, "")
	c.labels = append(c.labels, newSession)
	return c
}

// Init asks the terminal for its background, which the colors follow.
func (m Model) Init() tea.Cmd {
	return tea.RequestBackgroundColor
}

// Update handles a key, a paste, a resize or a directory read.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case tea.KeyPressMsg:
		cmd = m.press(msg)
	case tea.PasteMsg:
		m.paste(msg.Content)
	case siblings:
		m.siblingList, m.scanned = msg.dirs, true
	default:
		m.dir.Update(msg)
	}
	m.refresh()
	return m, tea.Batch(cmd, m.dir.Sync())
}

// refresh catches up on what follows from the Directory and Harness fields.
// It runs here rather than when drawing, since it reads the filesystem.
func (m *Model) refresh() {
	if dir := m.dir.Dir(); dir != m.repoFor {
		was := m.inRepo
		m.repoFor = dir
		m.inRepo = m.opts.InRepo(dir)
		m.readDefaults(dir)
		if m.inRepo && !was {
			m.choices[fieldWorktree].pick = boolIndex(m.opts.WorktreeDefault)
		}
		if !m.fieldShown(m.focus) {
			m.focus = fieldDir
		}
	}
	if _, open := m.menuQuery(); open {
		r := m.harness()
		key := r.Name + "\x00" + m.dir.Dir()
		if key != m.commandsFor {
			m.commandsFor = key
			m.commands = slash.List(slash.Where{
				Dirs: r.Commands, Project: m.dir.Dir(), Home: m.opts.Home, Plugins: r.App == "claude-code",
			})
		}
	}
}

func (m *Model) readDefaults(dir string) {
	if m.opts.Defaults == nil {
		return
	}
	m.defaults = map[string]harness.Default{}
	for _, r := range m.opts.Harnesses {
		m.defaults[r.Name] = m.opts.Defaults(r, dir)
	}
}

func (m *Model) readUsage() {
	if m.opts.Usage == nil {
		return
	}
	m.usage = map[string][]harness.Window{}
	for _, r := range m.opts.Harnesses {
		m.usage[r.Name] = m.opts.Usage(r)
	}
}

func boolIndex(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m Model) harness() harness.Harness {
	if pick := m.runner.parts[partHarness].pick; pick < len(m.opts.Harnesses) {
		return m.opts.Harnesses[pick]
	}
	return harness.Harness{}
}

func (m Model) fields() []fieldKey {
	var out []fieldKey
	for key := fieldPrompt; key <= fieldStart; key++ {
		if m.fieldShown(key) {
			out = append(out, key)
		}
	}
	return out
}

func (m Model) fieldShown(key fieldKey) bool {
	switch key {
	case fieldRunner:
		return len(m.columns()) > 0
	case fieldWorktree:
		return m.inRepo && m.harness().TakesWorktree()
	case fieldPermissions:
		return len(m.choices[key].values) > 0
	default:
		return true
	}
}

// chooseHarness offers the harness's values, keeping each pick the new
// harness also offers and starting the rest on the first.
func (m *Model) chooseHarness() {
	offered := m.harness().Choices
	for c, values := range map[*choice][]string{
		m.runner.parts[partModel]: offered.Model, m.runner.parts[partEffort]: offered.Effort,
		m.choices[fieldPermissions]: offered.Permissions,
	} {
		was := c.value()
		c.values, c.pick = values, 0
		for i, v := range values {
			if v == was {
				c.pick = i
			}
		}
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (m *Model) submit(showTab bool) tea.Cmd {
	r := Result{
		Prompt:      strings.TrimSpace(m.prompt.Expand(m.harness().MentionFile)),
		Harness:     m.harness().Name,
		Name:        strings.TrimSpace(m.name.String()),
		Dir:         m.dir.Dir(),
		Session:     m.choices[fieldSession].value(),
		Model:       m.runner.parts[partModel].value(),
		Effort:      m.runner.parts[partEffort].value(),
		Permissions: m.choices[fieldPermissions].value(),
		Worktree:    m.fieldShown(fieldWorktree) && m.choices[fieldWorktree].value() == "yes",
		ShowTab:     showTab,
	}
	switch {
	case r.Prompt == "":
		m.problem, m.focus, m.invalid = "a prompt is required", fieldPrompt, true
		return nil
	case !isDir(r.Dir):
		m.problem, m.focus, m.invalid = "no such directory: "+theme.ShortenHome(r.Dir, m.opts.Home), fieldDir, true
		return nil
	}
	if r.Worktree && m.opts.UntrustedRoot != nil {
		if root := m.opts.UntrustedRoot(m.harness(), r.Dir); root != "" {
			m.confirmTrust, m.result = root, r
			return nil
		}
	}
	m.submitted, m.result = true, r
	return tea.Quit
}

// Submitted returns what the user chose, and false until they started it.
func (m Model) Submitted() (Result, bool) {
	return m.result, m.submitted
}
