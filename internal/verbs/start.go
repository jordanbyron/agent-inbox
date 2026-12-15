package verbs

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// StartRequest is what a new agent is started with.
type StartRequest struct {
	Prompt string
	// Harness names the harness to start. Empty is the first one whose
	// program is on PATH, or the first one if none is.
	Harness string
	// Name is filled from the prompt when empty.
	Name string
	Dir  string
	// Session is the id or label of the Rex session to start in. Empty
	// starts a new session.
	Session     string
	Model       string
	Effort      string
	Permissions string
	// Worktree asks for a worktree, which is made only when Dir is in a git
	// repository. Asking for one with a harness that makes its own checkout
	// is an error. WorktreeByDefault says what to ask when the user didn't say.
	Worktree bool
	Show     bool
}

// name is what the agent is called: Name, or one drawn from the prompt.
func (r StartRequest) name() string {
	return cmp.Or(r.Name, worktree.NameFromPrompt(r.Prompt))
}

// Start writes the new agent's record, makes its worktree and starts it in
// a new Rex tab, in that order. A failure undoes the steps before it. When
// only trusting the worktree, parking the inbox or showing the tab fails,
// the agent is running and returned along with the error.
func (in *Inbox) Start(ctx context.Context, req StartRequest) (Agent, error) {
	r, err := in.harness(req.Harness)
	if err != nil {
		return Agent{}, err
	}
	if req.Worktree && !r.TakesWorktree() {
		return Agent{}, fmt.Errorf("starting an agent: %s makes its own checkout, so it takes no worktree", r.Name)
	}
	dir, err := filepath.Abs(req.Dir)
	if err != nil {
		return Agent{}, fmt.Errorf("starting an agent: %w", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return Agent{}, fmt.Errorf("starting an agent: %s is not a directory", dir)
	}
	sessionID, err := in.sessionID(ctx, req.Session)
	if err != nil {
		return Agent{}, err
	}
	parent, err := in.parent(ctx)
	if err != nil {
		return Agent{}, err
	}
	rec := state.Record{
		Harness:    r.Name,
		Name:       req.name(),
		Dir:        dir,
		Model:      req.Model,
		Parent:     parent,
		RexSession: sessionID,
		Began:      unixtime.At(in.Now()),
	}
	if r.TakesSessionID() {
		rec.SessionID = harness.NewSessionID()
	}
	// A harness that titles its own conversations does it only when not
	// given a name, so it gets one only when the user typed it.
	harnessName := rec.Name
	if r.Titles != nil {
		harnessName = req.Name
	}

	id, err := in.addRecord(rec)
	if err != nil {
		return Agent{}, err
	}
	forget := func(err error) error {
		return undone(err, in.Store.Update(func(st *state.State) error {
			st.Forget(id)
			return nil
		}))
	}

	var trustErr error
	if req.Worktree && worktree.InRepo(ctx, in.Git, dir) {
		wt, err := worktree.Create(ctx, in.Git, dir, rec.Name, in.Config.Worktree)
		if err != nil {
			return Agent{}, forget(err)
		}
		rec.Worktree, rec.Branch, rec.Repo, rec.Dir = wt.Path, wt.Branch, wt.Root, wt.Path
		if err := in.putRecord(id, rec); err != nil {
			return Agent{}, forget(undone(err, worktree.Remove(ctx, in.Git, wt.Path, wt.Branch)))
		}
		trustErr = r.TrustWorktree(in.Home, wt.Root, wt.Path)
	}
	removeWorktree := func(err error) error {
		if rec.Worktree == "" {
			return err
		}
		undoErr := worktree.Remove(ctx, in.Git, rec.Worktree, rec.Branch)
		return undone(err, errors.Join(undoErr, r.UntrustWorktree(in.Home, rec.Worktree)))
	}

	started, err := in.Rex.Start(ctx, rex.StartOptions{
		SessionID: sessionID,
		Command: r.StartArgs(harness.Values{
			SessionID:   rec.SessionID,
			Name:        harnessName,
			Model:       req.Model,
			Effort:      req.Effort,
			Permissions: req.Permissions,
			Prompt:      req.Prompt,
			Dir:         rec.Dir,
		}),
		Dir:         rec.Dir,
		BlockLabel:  rex.AgentLabel(id),
		WindowLabel: rec.Name,
	})
	if err != nil {
		return Agent{}, forget(removeWorktree(fmt.Errorf("starting %s in Rex: %w", rec.Name, err)))
	}
	rec.RexSession = started.SessionID
	if err := in.putRecord(id, rec); err != nil {
		closeErr := in.Rex.CloseWindow(ctx, started.SessionID, started.WindowID)
		return Agent{}, forget(removeWorktree(undone(err, closeErr)))
	}

	a := Agent{Key: id, Name: rec.Name, Launched: true}
	var errs []error
	if trustErr != nil {
		errs = append(errs, fmt.Errorf("trusting the worktree for %s: %w", rec.Name, trustErr))
	}
	if err := in.park(ctx, started, rec.Name); err != nil {
		errs = append(errs, err)
	}
	if req.Show {
		errs = append(errs, in.Rex.Show(ctx, started.SessionID, started.BlockID))
	}
	return a, errors.Join(errs...)
}

// WorktreeByDefault reports whether an agent of the named harness gets a
// worktree when the user doesn't say: the config's worktree.default, unless
// the harness makes its own checkout.
func (in *Inbox) WorktreeByDefault(harnessName string) (bool, error) {
	r, err := in.harness(harnessName)
	if err != nil {
		return false, err
	}
	return in.Config.Worktree.Default && r.TakesWorktree(), nil
}

// Starting says what Start is about to do for req, for whoever waits on
// it: the agent's name, and whether origin is fetched first for its
// worktree.
func (in *Inbox) Starting(ctx context.Context, req StartRequest) string {
	name := req.name()
	if req.Worktree && in.Config.Worktree.Base == config.BaseFresh && worktree.InRepo(ctx, in.Git, req.Dir) {
		return "starting " + name + ": fetching origin…"
	}
	return "starting " + name + "…"
}

// The parked inbox takes ParkedWidth of an agent's tab, widened to
// ParkedMinColumns. A tab narrower than ParkedMinTabColumns is taken for a
// phone's view and gets ParkedWidth: the iOS app sizes a block it owns to
// the phone's screen, and the fraction worked out there applies on the
// desktop too. The init.lua snippet parks by the same rule.
const (
	ParkedWidth         = 0.2
	ParkedMinColumns    = 40
	ParkedMinTabColumns = 100
)

// ParkedFraction is the share of a tab tabColumns wide that the parked
// inbox takes, at most ParkedMinColumns/ParkedMinTabColumns. With
// tabColumns unknown (zero) or too narrow to trust, it is ParkedWidth.
func ParkedFraction(tabColumns int) float64 {
	if tabColumns < ParkedMinTabColumns {
		return ParkedWidth
	}
	return max(ParkedWidth, float64(ParkedMinColumns)/float64(tabColumns))
}

// park opens the inbox on the left of a tab just made for an agent, when
// there is a command to park. Its error is a notParkedError: the agent
// runs on without it.
func (in *Inbox) park(ctx context.Context, started rex.Started, name string) error {
	if len(in.Parked) == 0 {
		return nil
	}
	_, err := in.Rex.Park(ctx, rex.ParkOptions{
		SessionID:     started.SessionID,
		BlockID:       started.BlockID,
		Command:       in.Parked,
		WidthFraction: ParkedFraction(in.tabColumns(ctx)),
	})
	if err != nil {
		return notParkedError{fmt.Errorf("parking the inbox beside %s: %w", name, err)}
	}
	return nil
}

// tabColumns is how wide the tab of the pane this runs from is, or zero
// when that can't be told. The agent's own new tab is no use: until the
// app shows it, Rex sizes it 80 columns whatever the window.
func (in *Inbox) tabColumns(ctx context.Context) int {
	pane, ok := rex.PaneFromEnv(in.Getenv)
	if !ok {
		return 0
	}
	columns, err := in.Rex.TabColumns(ctx, pane.Session(), pane.BlockID)
	if err != nil {
		return 0
	}
	return columns
}

// notParkedError is a failure to park the inbox, which leaves the agent
// running in its new tab.
type notParkedError struct{ err error }

func (e notParkedError) Error() string { return e.err.Error() }
func (e notParkedError) Unwrap() error { return e.err }

// agentRunning reports whether err, from opening an agent's tab, still
// left the agent running: it is nil, or only the parking failed.
func agentRunning(err error) bool {
	return err == nil || errors.As(err, new(notParkedError))
}

func (in *Inbox) harness(name string) (harness.Harness, error) {
	if name == "" {
		if len(in.Config.Harnesses) == 0 {
			return harness.Harness{}, errors.New("no harnesses: the config has none and the built-ins are gone")
		}
		for _, r := range in.Config.Harnesses {
			if r.Installed(in.System.Has) {
				return r, nil
			}
		}
		return in.Config.Harnesses[0], nil
	}
	r, ok := in.Config.Harnesses.Named(name)
	if !ok {
		var names []string
		for _, known := range in.Config.Harnesses {
			names = append(names, known.Name)
		}
		return harness.Harness{}, fmt.Errorf("no harness %q: the harnesses are %s", name, strings.Join(names, ", "))
	}
	return r, nil
}

// The record keeps the session's id, since a label can change.
func (in *Inbox) sessionID(ctx context.Context, idOrLabel string) (string, error) {
	if idOrLabel == "" {
		return "", nil
	}
	sessions, err := in.Rex.Sessions(ctx)
	if err != nil {
		return "", fmt.Errorf("listing Rex sessions: %w", err)
	}
	for _, s := range sessions {
		if s.ID == idOrLabel || s.Label == idOrLabel {
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("no Rex session %q", idOrLabel)
}

// Rex keeps no parent for a block, so the block this command runs in is
// the only way to learn one.
func (in *Inbox) parent(ctx context.Context) (string, error) {
	own, ok, err := in.ownBlock(ctx)
	if err != nil || !ok {
		return "", err
	}
	st, err := in.Store.Read()
	if err != nil {
		return "", err
	}
	if own.WindowID == "" {
		return "", nil
	}
	id, launched := rex.ParseAgentLabel(own.Label)
	if _, known := st.Records[id]; launched && known {
		return id, nil
	}
	return "", nil
}

func (in *Inbox) addRecord(rec state.Record) (string, error) {
	var id string
	err := in.Store.Update(func(st *state.State) error {
		for id == "" || hasKey(st, id) {
			id = newID()
		}
		st.Records[id] = rec
		return nil
	})
	return id, err
}

func (in *Inbox) putRecord(id string, rec state.Record) error {
	return in.Store.Update(func(st *state.State) error {
		if _, ok := st.Records[id]; !ok {
			return fmt.Errorf("agent %s was deleted meanwhile", id)
		}
		st.Records[id] = rec
		return nil
	})
}

func hasKey(st *state.State, id string) bool {
	_, record := st.Records[id]
	_, entry := st.Entries[id]
	return record || entry
}

// newID is six characters of lowercase base32: short enough to type, and
// letters and digits only, so it is safe in a block label.
func newID() string {
	return strings.ToLower(rand.Text()[:6])
}

func undone(err, undoErr error) error {
	if undoErr == nil {
		return err
	}
	return errors.Join(err, fmt.Errorf("undoing it: %w", undoErr))
}
