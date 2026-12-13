package cli

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/fuzzy"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/images"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

func newFormCommand(open inboxOpener) *cobra.Command {
	return &cobra.Command{
		Use:    "form",
		Short:  "Show the new-agent form and print what was chosen as JSON",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			inbox, err := open(cmd.Context())
			if err != nil {
				return err
			}
			fitForm(cmd.Context(), inbox)
			req := verbs.StartRequest{Worktree: inbox.Config.Worktree.Default}
			pane, ok, err := rex.FindPane(cmd.Context(), inbox.Rex, inbox.Getenv)
			if err != nil {
				return err
			}
			if ok {
				req.Session = pane.SessionID
			}
			// The JSON goes to stdout, so it can be piped while the form shows.
			opts, err := formOptions(cmd.Context(), inbox, req, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			result, ok, err := newagent.Run(cmd.Context(), opts)
			if err != nil || !ok {
				return err
			}
			out := json.NewEncoder(cmd.OutOrStdout())
			out.SetIndent("", "  ")
			if err := out.Encode(result); err != nil {
				return fmt.Errorf("printing the result: %w", err)
			}
			return nil
		},
	}
}

// fitForm sizes the form's layer to it before it first draws. A layer left
// as it opened still works, so a failure here doesn't stop the form.
func fitForm(ctx context.Context, inbox *verbs.Inbox) {
	_ = inbox.FitForm(ctx, newagent.LayerColumns, newagent.LayerRows)
}

// formOptions starts the form from what the request already says, so flags
// given to new pre-fill it. With no Dir it starts in the directory last
// chosen in the form, or the current one when that is gone.
func formOptions(ctx context.Context, inbox *verbs.Inbox, req verbs.StartRequest, output io.Writer) (newagent.Options, error) {
	listed, err := inbox.Rex.Sessions(ctx)
	if err != nil {
		return newagent.Options{}, fmt.Errorf("listing Rex sessions: %w", err)
	}
	var sessions []newagent.Session
	current := ""
	for _, s := range listed {
		sessions = append(sessions, newagent.Session{ID: s.ID, Label: s.Label})
		if req.Session != "" && (s.ID == req.Session || s.Label == req.Session) {
			current = s.ID
		}
	}
	st, _ := inbox.Store.Read()
	req = withLastChoices(st, req)
	dir, err := filepath.Abs(cmp.Or(req.Dir, lastDir(st), "."))
	if err != nil {
		return newagent.Options{}, fmt.Errorf("reading the directory: %w", err)
	}
	installed := offered(inbox, req)
	dirs, dirUses := recentDirs(ctx, inbox.Git, st)
	where := func(dir string) harness.Where {
		return harness.Where{Files: inbox.Files, Getenv: inbox.Getenv, Home: inbox.Home, Dir: dir}
	}
	ids := modelIDs(installed, where(""), st)
	return newagent.Options{
		ModelIDs: ids,
		Defaults: func(r harness.Harness, dir string) harness.Default {
			return r.DefaultIn(where(dir), ids[r.Name])
		},
		Usage:           usage(inbox),
		Harnesses:       preferred(installed, req),
		Runners:         runners(st, installed),
		Sessions:        sessions,
		CurrentSession:  current,
		Dir:             dir,
		WorktreeDefault: req.Worktree,
		WorktreeBranch:  inbox.Config.Worktree.Branch,
		InRepo: func(dir string) bool {
			return worktree.InRepo(ctx, inbox.Git, dir)
		},
		UntrustedRoot: func(r harness.Harness, dir string) string {
			root, err := worktree.RepoRoot(ctx, inbox.Git, dir)
			if err != nil || !r.AsksToTrust(inbox.Home, root) {
				return ""
			}
			return root
		},
		Home:       inbox.Home,
		Now:        time.Now,
		Clipboard:  images.Pasteboard{},
		ImageDir:   filepath.Join(inbox.Store.Dir(), "images"),
		Output:     output,
		RecentDirs: dirs,
		DirUses:    dirUses,
		RunnerUses: runnerUses(st),
	}, nil
}

// usage is what the watcher last heard of each harness's subscription
// usage. A form without it still works, so a snapshot it can't read is no
// error.
func usage(inbox *verbs.Inbox) map[string][]harness.Window {
	if inbox.Snapshot == nil {
		return nil
	}
	snap, _ := inbox.Snapshot()
	return snap.Usage
}

func lastDir(st *state.State) string {
	if st == nil || st.LastDir == "" {
		return ""
	}
	if info, err := os.Stat(st.LastDir); err != nil || !info.IsDir() {
		return ""
	}
	return st.LastDir
}

// withLastChoices fills in what the flags left out with the harness and
// picks last started from the form. A harness named on the command line
// other than the last one keeps its own defaults.
func withLastChoices(st *state.State, req verbs.StartRequest) verbs.StartRequest {
	if st == nil || (req.Harness != "" && req.Harness != st.LastChoices.Harness) {
		return req
	}
	last := st.LastChoices
	req.Harness = cmp.Or(req.Harness, last.Harness)
	req.Model = cmp.Or(req.Model, last.Model)
	req.Effort = cmp.Or(req.Effort, last.Effort)
	req.Permissions = cmp.Or(req.Permissions, last.Permissions)
	return req
}

// remember keeps the directory, harness and picks chosen in the form for
// the next one, all but a permission mode that bypasses asking: someone
// who types a prompt and presses Ctrl-S without looking shouldn't get it
// unawares.
func remember(inbox *verbs.Inbox, result newagent.Result) error {
	choices := state.Choices{
		Harness: result.Harness, Model: result.Model, Effort: result.Effort, Permissions: result.Permissions,
	}
	if harness.Bypasses(choices.Permissions) {
		choices.Permissions = ""
	}
	err := inbox.Store.Update(func(st *state.State) error {
		st.LastDir, st.LastChoices = result.Dir, choices
		st.Ran(state.Runner{Harness: result.Harness, Model: result.Model, Effort: result.Effort}, inbox.Now())
		st.UsedDir(result.Dir, inbox.Now())
		return nil
	})
	if err != nil {
		return fmt.Errorf("remembering the form's choices: %w", err)
	}
	return nil
}

// modelIDs maps, for each harness, the aliases its agents were started on to
// the ids they ran as, from the newest agents first.
func modelIDs(harnesses harness.Set, where harness.Where, st *state.State) map[string]map[string]string {
	if st == nil {
		return nil
	}
	records := slices.Collect(maps.Values(st.Records))
	slices.SortFunc(records, func(a, b state.Record) int { return b.Began.Compare(a.Began.Time) })
	out := map[string]map[string]string{}
	for _, r := range harnesses {
		var started []harness.Started
		for _, rec := range records {
			if rec.Harness == r.Name {
				started = append(started, harness.Started{Model: rec.Model, SessionID: rec.SessionID})
			}
		}
		if ids := r.ModelIDs(where, started); len(ids) > 0 {
			out[r.Name] = ids
		}
	}
	return out
}

// runners are the combinations started before, then each harness's
// default, so the first form has them to step through too.
func runners(st *state.State, harnesses harness.Set) []newagent.Runner {
	var out []newagent.Runner
	add := func(r newagent.Runner) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if st != nil {
		for _, r := range st.Runners {
			add(newagent.Runner{Harness: r.Harness, Model: r.Model, Effort: r.Effort})
		}
	}
	for _, h := range harnesses {
		add(newagent.Runner{Harness: h.Name, Model: firstOf(h.Choices.Model), Effort: firstOf(h.Choices.Effort)})
	}
	return out
}

func runnerUses(st *state.State) map[newagent.Runner]fuzzy.Use {
	if st == nil {
		return nil
	}
	out := map[newagent.Runner]fuzzy.Use{}
	for _, r := range st.Runners {
		out[newagent.Runner{Harness: r.Harness, Model: r.Model, Effort: r.Effort}] = fuzzy.Use{Uses: max(r.Uses, 1), Last: r.Last.Time}
	}
	return out
}

func firstOf(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// recentDirs lists where agents were started, most recent first, and how
// often and lately each. An agent in a worktree counts as its repository,
// since that is what was chosen. Records are forgotten as families are
// reaped, so the counts state keeps are taken where they are higher.
func recentDirs(ctx context.Context, git worktree.Git, st *state.State) ([]string, map[string]fuzzy.Use) {
	if st == nil {
		return nil, nil
	}
	records := slices.Collect(maps.Values(st.Records))
	slices.SortFunc(records, func(a, b state.Record) int { return b.Began.Compare(a.Began.Time) })
	var dirs []string
	uses := map[string]fuzzy.Use{}
	for _, r := range records {
		dir := r.Dir
		if r.Worktree != "" {
			root, err := worktree.RepoRoot(ctx, git, r.Worktree)
			if err != nil {
				continue
			}
			dir = root
		}
		if dir == "" {
			continue
		}
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		u := uses[dir]
		u.Uses++
		if r.Began.After(u.Last) {
			u.Last = r.Began.Time
		}
		uses[dir] = u
	}
	for _, d := range st.Dirs {
		u := uses[d.Dir]
		u.Uses = max(u.Uses, d.Uses, 1)
		if d.Last.After(u.Last) {
			u.Last = d.Last.Time
		}
		uses[d.Dir] = u
	}
	return dirs, uses
}

// offered is the harnesses installed here, so one the user can't run stays
// out of the form. One named on the command line stays in, and with none
// installed the form offers them all.
func offered(inbox *verbs.Inbox, req verbs.StartRequest) harness.Set {
	all := inbox.Config.Harnesses
	out := slices.DeleteFunc(slices.Clone(all), func(r harness.Harness) bool {
		return r.Name != req.Harness && !r.Installed(inbox.System.Has)
	})
	if len(out) == 0 {
		return all
	}
	return out
}

// preferred puts the harness the request names first, and its model,
// effort and permissions first among their choices, since the form starts
// on whatever comes first.
func preferred(harnesses harness.Set, req verbs.StartRequest) harness.Set {
	out := slices.Clone(harnesses)
	if i := slices.IndexFunc(out, func(r harness.Harness) bool { return r.Name == req.Harness }); i > 0 {
		chosen := out[i]
		out = slices.Insert(slices.Delete(out, i, i+1), 0, chosen)
	}
	if len(out) == 0 {
		return out
	}
	choices := &out[0].Choices
	choices.Model = first(choices.Model, req.Model)
	choices.Effort = first(choices.Effort, req.Effort)
	choices.Permissions = first(choices.Permissions, req.Permissions)
	return out
}

func first(values []string, value string) []string {
	i := slices.Index(values, value)
	if i <= 0 {
		return values
	}
	return slices.Insert(slices.Delete(slices.Clone(values), i, i+1), 0, value)
}

// trustRoot has the harness trust the repository root the user agreed to in
// the form, so the worktree made from it is trusted too.
func trustRoot(inbox *verbs.Inbox, result newagent.Result) error {
	if result.TrustRoot == "" {
		return nil
	}
	r, _ := inbox.Config.Harnesses.Named(result.Harness)
	if err := r.TrustFolder(inbox.Home, result.TrustRoot); err != nil {
		return fmt.Errorf("trusting %s: %w", result.TrustRoot, err)
	}
	return nil
}

// fromForm is what to start: the form's choices, with the name and --show
// from the flags when the form left them unset.
func fromForm(result newagent.Result, flags verbs.StartRequest) verbs.StartRequest {
	req := verbs.StartRequest{
		Prompt:      result.Prompt,
		Harness:     result.Harness,
		Name:        result.Name,
		Dir:         result.Dir,
		Session:     result.Session,
		Model:       result.Model,
		Effort:      result.Effort,
		Permissions: result.Permissions,
		Worktree:    result.Worktree,
		Show:        result.ShowTab || flags.Show,
	}
	if req.Name == "" {
		req.Name = flags.Name
	}
	return req
}

func terminalIn(cmd *cobra.Command) (*os.File, bool) {
	in, ok := cmd.InOrStdin().(*os.File)
	return in, ok && term.IsTerminal(in.Fd())
}

// holdOnError keeps a failed start on screen until Enter. The form may be
// in a Rex layer, which closes the moment this program exits.
func holdOnError(cmd *cobra.Command, in *os.File, err error) {
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "agent-inbox: %v\npress Enter to close", err)
	_, _ = bufio.NewReader(in).ReadString('\n')
}
