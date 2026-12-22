// Package harness holds what agent-inbox knows about each coding agent
// harness it runs: how to start and resume it, and what its new-agent form
// offers.
package harness

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Harness is what agent-inbox knows about one coding agent harness, such as
// Claude Code, Codex, agy or Cursor.
type Harness struct {
	// Name is the harness's key under [harnesses].
	Name string `toml:"-"`
	// App is the `app` the harness reports in its Rex status record.
	App string `toml:"app"`
	// Start is the command that starts a new agent.
	Start []string `toml:"start"`
	// Resume is the command that resumes a settled agent.
	Resume []string `toml:"resume"`
	// ResumeLatest resumes the directory's latest conversation, for an
	// agent whose session id was never learned.
	ResumeLatest []string `toml:"-"`
	// Mention is how a prompt mentions a file, with {path} filled in.
	Mention string `toml:"mention"`
	// Commands are the directories that hold the harness's slash commands.
	Commands []string `toml:"commands"`
	// Choices are what the form offers for Model, Effort and Permissions.
	Choices Choices `toml:"choices"`
	// PermissionArgs maps a permissions choice to the arguments it stands
	// for, for a harness that needs more than one flag per choice. When it
	// is set they take the place of Start's {permissions} argument and the
	// flag before it; a choice it doesn't list adds nothing.
	PermissionArgs map[string][]string `toml:"permission_args"`
	// Worktree is false for a harness that makes its own checkout, so
	// agent-inbox never makes it one. Nil, the usual, means it may; read it
	// through TakesWorktree.
	Worktree *bool `toml:"worktree"`
	// Sessions learns the session id of a harness that cannot be given one
	// at start. It is nil for a harness from the config file.
	Sessions SessionFinder `toml:"-"`
	// Titles reads the title the harness gives a conversation. It is nil
	// for a harness from the config file.
	Titles TitleFinder `toml:"-"`
	// Trust lists the folders the harness starts in without asking. It is
	// nil for a harness with no trust prompt and for one from the config file.
	Trust FolderTrust `toml:"-"`
	// DefaultModel and DefaultEffort name what the harness starts on with no
	// model or effort given, where its own settings can't be read for it.
	DefaultModel  string `toml:"default_model"`
	DefaultEffort string `toml:"default_effort"`
	// Defaults reads the harness's own settings for what it starts on. It
	// is nil for a harness from the config file.
	Defaults DefaultFinder `toml:"-"`
	// Models learns the full id each model alias ran as. It is nil for a
	// harness from the config file.
	Models ModelFinder `toml:"-"`
	// Usage asks the harness how much of its subscription it has used. It
	// is nil for a harness that can't tell and for one from the config file.
	Usage UsageFinder `toml:"-"`
	// Status infers OSC 7501 status records for a harness that does not
	// report them to Rex on its own. It is nil for harnesses that report
	// natively and for one from the config file.
	Status StatusFinder `toml:"-"`
}

// bypassing are the permission modes that let an agent act unasked.
var bypassing = map[string]bool{"bypassPermissions": true, "danger-full-access": true, "force": true}

// Bypasses reports whether permissions lets the agent act without asking,
// a choice the form makes the user take again each time.
func Bypasses(permissions string) bool {
	return bypassing[permissions]
}

// Choices are the values the form offers for each of its pickers.
type Choices struct {
	Model       []string `toml:"model"`
	Effort      []string `toml:"effort"`
	Permissions []string `toml:"permissions"`
}

// Values fill a harness's placeholders.
type Values struct {
	SessionID   string
	Name        string
	Model       string
	Effort      string
	Permissions string
	Prompt      string
	Dir         string
}

// StartArgs returns the argv that starts an agent.
func (r Harness) StartArgs(v Values) []string {
	return render(r.withPermissions(r.Start, v.Permissions), v)
}

func (r Harness) withPermissions(template []string, choice string) []string {
	i := slices.IndexFunc(template, func(arg string) bool { return strings.Contains(arg, "{permissions}") })
	if r.PermissionArgs == nil || i < 0 {
		return template
	}
	from := i
	if i > 0 && isFlag(template[i-1]) && !strings.HasPrefix(template[i], "-") {
		from = i - 1
	}
	return slices.Concat(template[:from], r.PermissionArgs[choice], template[i+1:])
}

func isFlag(arg string) bool {
	return strings.HasPrefix(arg, "-") && !placeholder.MatchString(arg)
}

// ResumeArgs returns the argv that resumes an agent, falling back to
// ResumeLatest when v has no session id and the harness has one.
func (r Harness) ResumeArgs(v Values) []string {
	if v.SessionID == "" && r.ResumeLatest != nil {
		return render(r.ResumeLatest, v)
	}
	return render(r.Resume, v)
}

// MentionFile writes path the way a prompt to this harness mentions a
// file. Claude Code reads an @ mention up to a space unless the space is
// escaped.
func (r Harness) MentionFile(path string) string {
	format := r.Mention
	if format == "" {
		format = "{path}"
	}
	if strings.HasPrefix(format, "@") {
		path = strings.ReplaceAll(path, " ", `\ `)
	}
	return strings.ReplaceAll(format, "{path}", path)
}

// TakesSessionID reports whether Start passes a session id, which the
// caller then makes with NewSessionID.
func (r Harness) TakesSessionID() bool {
	return slices.ContainsFunc(r.Start, func(arg string) bool {
		return strings.Contains(arg, "{session_id}")
	})
}

// ResumeNeedsSessionID reports whether Resume expects a session id and has
// no ResumeLatest fallback for when one isn't known.
func (r Harness) ResumeNeedsSessionID() bool {
	return r.ResumeLatest == nil && slices.ContainsFunc(r.Resume, func(arg string) bool {
		return strings.Contains(arg, "{session_id}")
	})
}

// TakesWorktree reports whether an agent of this harness may start in a
// worktree agent-inbox makes, which it may unless the config says
// worktree = false.
func (r Harness) TakesWorktree() bool {
	return r.Worktree == nil || *r.Worktree
}

// Installed reports whether onPath finds the program Start runs.
func (r Harness) Installed(onPath func(name string) bool) bool {
	return len(r.Start) > 0 && onPath(r.Start[0])
}

// FindSessionID asks the harness's SessionFinder for the agent's session id.
// It reports false when there is none to ask or it found nothing.
func (r Harness) FindSessionID(ctx context.Context, q SessionQuery) (string, bool, error) {
	if r.Sessions == nil {
		return "", false, nil
	}
	return r.Sessions.FindSessionID(ctx, q)
}

var placeholder = regexp.MustCompile(`\{[^{}]*\}`)

func (v Values) fields() map[string]string {
	return map[string]string{
		"{session_id}":  v.SessionID,
		"{name}":        v.Name,
		"{model}":       v.Model,
		"{effort}":      v.Effort,
		"{permissions}": v.Permissions,
		"{prompt}":      v.Prompt,
		"{dir}":         v.Dir,
	}
}

func isChoice(p string) bool {
	return p == "{model}" || p == "{effort}" || p == "{permissions}"
}

// render fills in template. An argument whose placeholder is empty, or is a
// choice set to "default", is left out, and so is the flag before it unless
// the argument is a flag itself (`--model={model}`).
func render(template []string, v Values) []string {
	fields := v.fields()
	var out []string
	lastIsFlag := false
	for _, arg := range template {
		value, keep := fill(arg, fields)
		if !keep {
			if lastIsFlag && !strings.HasPrefix(arg, "-") {
				out = out[:len(out)-1]
			}
			lastIsFlag = false
			continue
		}
		out = append(out, value)
		lastIsFlag = isFlag(arg)
	}
	return out
}

func fill(arg string, fields map[string]string) (string, bool) {
	keep := true
	value := placeholder.ReplaceAllStringFunc(arg, func(p string) string {
		value := fields[p]
		if value == "" || (isChoice(p) && value == "default") {
			keep = false
		}
		return value
	})
	return value, keep
}

func (r Harness) check() error {
	if r.App == "" {
		return fmt.Errorf("harnesses.%s.app: is empty", r.Name)
	}
	if len(r.Start) == 0 {
		return fmt.Errorf("harnesses.%s.start: is empty", r.Name)
	}
	if len(r.Resume) == 0 {
		return fmt.Errorf("harnesses.%s.resume: is empty", r.Name)
	}
	known := slices.Collect(maps.Keys(Values{}.fields()))
	for key, template := range map[string][]string{"start": r.Start, "resume": r.Resume} {
		for _, arg := range template {
			if err := checkPlaceholders(arg, known); err != nil {
				return fmt.Errorf("harnesses.%s.%s: %w", r.Name, key, err)
			}
		}
	}
	if err := checkPlaceholders(r.Mention, []string{"{path}"}); err != nil {
		return fmt.Errorf("harnesses.%s.mention: %w", r.Name, err)
	}
	for choice, args := range r.PermissionArgs {
		for _, arg := range args {
			if err := checkPlaceholders(arg, nil); err != nil {
				return fmt.Errorf("harnesses.%s.permission_args.%s: %w", r.Name, choice, err)
			}
		}
	}
	return nil
}

func checkPlaceholders(s string, known []string) error {
	for _, p := range placeholder.FindAllString(s, -1) {
		if !slices.Contains(known, p) {
			return fmt.Errorf("unknown placeholder %s", p)
		}
	}
	return nil
}

// Set is the harnesses agent-inbox knows, built-ins first.
type Set []Harness

// WithBuiltins checks the harnesses read from the config file and returns
// them with the built-ins. One with a built-in's name replaces it; the
// rest follow in name order.
func WithBuiltins(configured map[string]Harness) (Set, error) {
	set := Builtins()
	for _, name := range slices.Sorted(maps.Keys(configured)) {
		r := configured[name]
		r.Name = name
		if err := r.check(); err != nil {
			return nil, err
		}
		if i := set.index(name); i >= 0 {
			set[i] = r
		} else {
			set = append(set, r)
		}
	}
	return set, nil
}

// Named returns the harness with the given name.
func (s Set) Named(name string) (Harness, bool) {
	if i := s.index(name); i >= 0 {
		return s[i], true
	}
	return Harness{}, false
}

// ForApp returns the harness for the app a Rex status record names. When
// two harnesses share an app, the first wins.
func (s Set) ForApp(app string) (Harness, bool) {
	for _, r := range s {
		if r.App == app {
			return r, true
		}
	}
	return Harness{}, false
}

// ForProgram returns the harness whose Start program matches name (a bare
// binary name or a path). When two harnesses run the same binary, the first
// wins.
func (s Set) ForProgram(name string) (Harness, bool) {
	if name == "" {
		return Harness{}, false
	}
	base := pathBase(name)
	for _, r := range s {
		if len(r.Start) > 0 && pathBase(r.Start[0]) == base {
			return r, true
		}
	}
	return Harness{}, false
}

func pathBase(p string) string {
	if _, after, ok := strings.CutLast(p, "/"); ok {
		return after
	}
	return p
}

func (s Set) index(name string) int {
	return slices.IndexFunc(s, func(r Harness) bool { return r.Name == name })
}
