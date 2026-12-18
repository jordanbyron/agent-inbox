package verbs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// AdoptRequest is what an existing agent run is adopted with.
type AdoptRequest struct {
	// Block is the Rex block to promote in place. When empty and Resume is
	// false, Adopt checks $REX_BLOCK and promotes it when it runs an agent;
	// otherwise, with external session fields, it resumes in a new Rex tab.
	Block string
	// Resume forces resuming an existing session in a new Rex tab instead
	// of promoting the current Rex block.
	Resume bool
	// Harness names the harness. Optional when promoting a Rex block whose
	// harness can be inferred from its status or process.
	Harness string
	// SessionID is the harness's conversation id. When empty, the harness's
	// session finder is asked.
	SessionID string
	// Dir is where the agent works. For a Rex block it defaults to the
	// block's directory; for a resumed session it defaults to ".".
	Dir string
	// Name is the agent's name. When empty, it is inferred from the
	// conversation title, worktree branch or directory name.
	Name string
	// Session is the id or label of the Rex session to open a resumed tab
	// in. Setting it implies resuming an external session.
	Session string
	// DefaultSession is the Rex session to open a resumed tab in when
	// Session is empty, without forcing external mode on its own.
	DefaultSession string
	// Show brings the adopted agent's tab to the front.
	Show bool
}

// Adopt brings an existing agent run under agent-inbox's management: either
// promoting a running Rex block in place (relabeling it and keeping its
// triage state and pull requests) or resuming an external/exited session in
// a new Rex tab. If the run is in a linked git worktree, agent-inbox records
// and owns that worktree as it does for agents it started.
func (in *Inbox) Adopt(ctx context.Context, req AdoptRequest) (Agent, error) {
	if req.Block != "" && req.Resume {
		return Agent{}, errors.New("adopting an agent: cannot use --block with --resume")
	}
	if req.Block != "" && req.Session != "" {
		return Agent{}, errors.New("adopting an agent: cannot use --block with --session")
	}
	if req.Block != "" {
		return in.adoptBlock(ctx, req.Block, req)
	}
	if req.Resume || req.Session != "" {
		return in.adoptExternal(ctx, req)
	}
	hasExternal := req.Harness != "" || req.SessionID != "" || req.Dir != ""
	if pane, ok := rex.PaneFromEnv(in.Getenv); ok {
		return in.adoptFromPane(ctx, pane.BlockID, hasExternal, req)
	}
	if hasExternal {
		return in.adoptExternal(ctx, req)
	}
	return Agent{}, errors.New("no agent given: name a block, run this from an agent's Rex block, or pass --resume or --harness to adopt an external session")
}

func (in *Inbox) adoptFromPane(ctx context.Context, blockID string, hasExternal bool, req AdoptRequest) (Agent, error) {
	st, err := in.Store.Read()
	if err != nil {
		return Agent{}, err
	}
	all, err := in.places(ctx)
	if err != nil {
		return Agent{}, err
	}
	p, ok := all.byBlock[blockID]
	if !ok {
		if hasExternal {
			return in.adoptExternal(ctx, req)
		}
		return Agent{}, fmt.Errorf("block %s not found in Rex", blockID)
	}
	if id, labeled := rex.ParseAgentLabel(p.Label); labeled {
		if rec, known := st.Records[id]; known {
			return Agent{}, fmt.Errorf("block %s is already tracked as %s (%s); pass --resume to adopt another session in a new tab", blockID, rec.Label(), id)
		}
	}
	snap, err := in.snapshot()
	if err != nil {
		return Agent{}, err
	}
	records, _ := in.Rex.Status(ctx, p.SessionID, p.BlockID)
	proc, _ := in.Rex.Process(ctx, p.SessionID, p.BlockID)
	row, hasRow := snap.Find(blockID)
	if _, isAgent := in.inferHarness(records, row, hasRow, proc); isAgent {
		return in.adoptBlockIn(ctx, st, all, p, records, proc, row, hasRow, req)
	}
	if hasExternal {
		return in.adoptExternal(ctx, req)
	}
	return Agent{}, fmt.Errorf("block %s is not an agent; pass --harness or --resume to adopt an external session", blockID)
}

func (in *Inbox) adoptBlock(ctx context.Context, blockID string, req AdoptRequest) (Agent, error) {
	st, err := in.Store.Read()
	if err != nil {
		return Agent{}, err
	}
	all, err := in.places(ctx)
	if err != nil {
		return Agent{}, err
	}
	p, ok := all.byBlock[blockID]
	if !ok {
		return Agent{}, fmt.Errorf("block %s not found in Rex", blockID)
	}
	if id, labeled := rex.ParseAgentLabel(p.Label); labeled {
		if rec, known := st.Records[id]; known {
			return Agent{}, fmt.Errorf("block %s is already tracked as %s (%s)", blockID, rec.Label(), id)
		}
	}
	snap, err := in.snapshot()
	if err != nil {
		return Agent{}, err
	}
	records, _ := in.Rex.Status(ctx, p.SessionID, p.BlockID)
	proc, _ := in.Rex.Process(ctx, p.SessionID, p.BlockID)
	row, hasRow := snap.Find(blockID)
	return in.adoptBlockIn(ctx, st, all, p, records, proc, row, hasRow, req)
}

func (in *Inbox) adoptBlockIn(
	ctx context.Context,
	st *state.State,
	all places,
	p rex.TabBlock,
	records []rex.StatusRecord,
	proc rex.Process,
	row snapshot.Row,
	hasRow bool,
	req AdoptRequest,
) (Agent, error) {
	var (
		r   harness.Harness
		err error
	)
	if req.Harness != "" {
		r, err = in.harness(req.Harness)
		if err != nil {
			return Agent{}, err
		}
	} else {
		var ok bool
		r, ok = in.inferHarness(records, row, hasRow, proc)
		if !ok {
			return Agent{}, fmt.Errorf("block %s is not a recognized agent; pass --harness to name it", p.BlockID)
		}
	}

	rawDir := cmp.Or(req.Dir, proc.Dir, row.Dir)
	if rawDir == "" {
		return Agent{}, fmt.Errorf("adopting block %s: could not determine its directory; pass --cwd", p.BlockID)
	}
	dir, err := resolveDir(rawDir)
	if err != nil {
		return Agent{}, fmt.Errorf("adopting block %s: %w", p.BlockID, err)
	}

	wt, isWT, err := worktree.Detect(ctx, in.Git, dir)
	if err != nil {
		return Agent{}, fmt.Errorf("adopting block %s: %w", p.BlockID, err)
	}

	convID := req.SessionID
	if convID == "" {
		found, ok, err := r.FindSessionID(ctx, harness.SessionQuery{Home: in.Home, Dir: dir, PID: proc.PID})
		if err != nil {
			return Agent{}, fmt.Errorf("adopting block %s: %w", p.BlockID, err)
		}
		if ok {
			convID = found
		}
	}
	if err := checkDuplicateSession(st, r.Name, convID); err != nil {
		return Agent{}, err
	}

	rec := state.Record{
		Harness:    r.Name,
		SessionID:  convID,
		Dir:        dir,
		RexSession: p.SessionID,
		Began:      unixtime.At(in.Now()),
	}
	if isWT {
		rec.Worktree, rec.Branch, rec.Repo = wt.Path, wt.Branch, wt.Root
	}
	if convID != "" && r.Titles != nil {
		if title, ok, err := r.Titles.FindTitle(ctx, harness.TitleQuery{Home: in.Home, SessionID: convID}); err == nil && ok {
			rec.Title = title
		}
	}
	rec.Name = cmp.Or(req.Name, rootStatusTitle(records), rec.Branch, filepath.Base(dir), r.Name)

	id := freshID(st)
	// Relabel before writing state so the watcher never sees a record with an
	// already-observed entry before its block wears the label.
	if err := in.Rex.SetBlockLabel(ctx, p.SessionID, p.BlockID, rex.AgentLabel(id)); err != nil {
		return Agent{}, fmt.Errorf("relabeling block %s: %w", p.BlockID, err)
	}

	var name string
	err = in.Store.Update(func(st *state.State) error {
		if err := checkDuplicateSession(st, r.Name, convID); err != nil {
			return err
		}
		if hasKey(st, id) {
			return fmt.Errorf("agent id %s was taken meanwhile", id)
		}
		if entry, ok := st.Entries[p.BlockID]; ok {
			st.Entries[id] = entry
			delete(st.Entries, p.BlockID)
		}
		if prs, ok := st.PullRequests[p.BlockID]; ok {
			st.PullRequests[id] = prs
			delete(st.PullRequests, p.BlockID)
		}
		if parent := st.Adopted[p.BlockID]; parent != "" {
			if _, ok := st.Records[parent]; ok {
				rec.Parent = parent
			}
		}
		delete(st.Adopted, p.BlockID)
		st.Records[id] = rec
		name = st.Name(id)
		return nil
	})
	if err != nil {
		return Agent{}, undone(err, in.Rex.SetBlockLabel(ctx, p.SessionID, p.BlockID, p.Label))
	}

	a := Agent{Key: id, Name: name, Launched: true}
	var errs []error
	win := all.byWindow[p.WindowID]
	if req.Name != "" || win.Label == "" || win.Label == win.ID {
		if err := in.Rex.SetWindowLabel(ctx, p.SessionID, p.WindowID, rec.Label()); err != nil {
			errs = append(errs, fmt.Errorf("relabeling tab for %s: %w", name, err))
		}
	}
	if !windowHasParked(win) {
		if err := in.park(ctx, rex.Started{SessionID: p.SessionID, WindowID: p.WindowID, BlockID: p.BlockID}, name); err != nil {
			errs = append(errs, err)
		}
	}
	if req.Show {
		errs = append(errs, in.Rex.Show(ctx, p.SessionID, p.BlockID))
	}
	return a, errors.Join(errs...)
}

func (in *Inbox) adoptExternal(ctx context.Context, req AdoptRequest) (Agent, error) {
	r, err := in.harness(req.Harness)
	if err != nil {
		return Agent{}, err
	}
	dir, err := resolveDir(cmp.Or(req.Dir, "."))
	if err != nil {
		return Agent{}, fmt.Errorf("adopting an agent: %w", err)
	}
	sessionID, err := in.sessionID(ctx, cmp.Or(req.Session, req.DefaultSession))
	if err != nil {
		return Agent{}, err
	}
	wt, isWT, err := worktree.Detect(ctx, in.Git, dir)
	if err != nil {
		return Agent{}, fmt.Errorf("adopting an agent: %w", err)
	}

	convID := req.SessionID
	if convID == "" {
		found, ok, err := r.FindSessionID(ctx, harness.SessionQuery{Home: in.Home, Dir: dir})
		if err != nil {
			return Agent{}, fmt.Errorf("adopting an agent: %w", err)
		}
		if ok {
			convID = found
		}
	}
	if convID == "" && r.ResumeNeedsSessionID() {
		return Agent{}, fmt.Errorf("adopting a %s session: could not find a session id in %s; pass --session-id", r.Name, dir)
	}

	rec := state.Record{
		Harness:    r.Name,
		SessionID:  convID,
		Dir:        dir,
		RexSession: sessionID,
		Began:      unixtime.At(in.Now()),
	}
	if isWT {
		rec.Worktree, rec.Branch, rec.Repo = wt.Path, wt.Branch, wt.Root
	}
	if convID != "" && r.Titles != nil {
		if title, ok, err := r.Titles.FindTitle(ctx, harness.TitleQuery{Home: in.Home, SessionID: convID}); err == nil && ok {
			rec.Title = title
		}
	}
	rec.Name = cmp.Or(req.Name, rec.Branch, filepath.Base(dir), r.Name)

	var id string
	err = in.Store.Update(func(st *state.State) error {
		if err := checkDuplicateSession(st, r.Name, convID); err != nil {
			return err
		}
		id = freshID(st)
		st.Records[id] = rec
		return nil
	})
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
	if rec.Worktree != "" {
		trustErr = r.TrustWorktree(in.Home, rec.Repo, rec.Worktree)
	}

	started, err := in.Rex.Start(ctx, rex.StartOptions{
		SessionID:   sessionID,
		Command:     r.ResumeArgs(harness.Values{SessionID: rec.SessionID, Name: rec.Name, Dir: rec.Dir}),
		Dir:         rec.Dir,
		BlockLabel:  rex.AgentLabel(id),
		WindowLabel: rec.Label(),
	})
	if err != nil {
		return Agent{}, forget(fmt.Errorf("resuming %s in Rex: %w", rec.Label(), err))
	}
	rec.RexSession = started.SessionID
	if err := in.putRecord(id, rec); err != nil {
		closeErr := in.Rex.CloseWindow(ctx, started.SessionID, started.WindowID)
		return Agent{}, forget(undone(err, closeErr))
	}

	a := Agent{Key: id, Name: rec.Label(), Launched: true}
	var errs []error
	if trustErr != nil {
		errs = append(errs, fmt.Errorf("trusting the worktree for %s: %w", rec.Label(), trustErr))
	}
	if err := in.park(ctx, started, rec.Label()); err != nil {
		errs = append(errs, err)
	}
	if req.Show {
		errs = append(errs, in.Rex.Show(ctx, started.SessionID, started.BlockID))
	}
	return a, errors.Join(errs...)
}

func (in *Inbox) inferHarness(records []rex.StatusRecord, row snapshot.Row, hasRow bool, proc rex.Process) (harness.Harness, bool) {
	for _, rec := range records {
		if rec.ID != "" {
			continue
		}
		if r, ok := in.Config.Harnesses.ForApp(cmp.Or(rec.App, rec.EffectiveApp)); ok {
			return r, true
		}
	}
	if hasRow && row.Harness != "" {
		if r, ok := in.Config.Harnesses.Named(row.Harness); ok {
			return r, true
		}
	}
	for _, program := range []string{proc.Argv0, proc.Name} {
		if r, ok := in.Config.Harnesses.ForProgram(program); ok {
			return r, true
		}
	}
	return harness.Harness{}, false
}

func rootStatusTitle(records []rex.StatusRecord) string {
	for _, rec := range records {
		if rec.ID == "" && rec.Title != "" {
			return rec.Title
		}
	}
	return ""
}

func windowHasParked(w rex.Window) bool {
	return slices.ContainsFunc(w.Blocks, func(b rex.Block) bool { return b.Label == rex.ParkedLabel })
}

func resolveDir(raw string) (string, error) {
	dir, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return dir, nil
}

func checkDuplicateSession(st *state.State, harnessName, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	for id, rec := range st.Records {
		if rec.Harness == harnessName && rec.SessionID == sessionID {
			return fmt.Errorf("session %s is already tracked as %s (%s)", sessionID, rec.Label(), id)
		}
	}
	return nil
}

func freshID(st *state.State) string {
	for {
		if id := newID(); !hasKey(st, id) {
			return id
		}
	}
}
