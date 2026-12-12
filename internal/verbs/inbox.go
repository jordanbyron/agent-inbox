// Package verbs holds what you do to an agent: start, restore, settle,
// snooze, wake, pin, alias, link, delete and open it. Each operation reads
// the state, acts, writes through the store and returns.
package verbs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// Rex is the part of rex.Client the verbs use.
type Rex interface {
	Sessions(ctx context.Context) ([]rex.Session, error)
	View(ctx context.Context, sessionID string) (rex.View, error)
	Status(ctx context.Context, sessionID, blockID string) ([]rex.StatusRecord, error)
	Process(ctx context.Context, sessionID, blockID string) (rex.Process, error)
	Start(ctx context.Context, opts rex.StartOptions) (rex.Started, error)
	CloseBlock(ctx context.Context, sessionID, blockID string) error
	CloseWindow(ctx context.Context, sessionID, windowID string) error
	DetachBlock(ctx context.Context, sessionID, blockID string) error
	Attach(ctx context.Context, opts rex.AttachOptions) (rex.Started, error)
	SetBlockLabel(ctx context.Context, sessionID, blockID, label string) error
	SetWindowLabel(ctx context.Context, sessionID, windowID, label string) error
	Show(ctx context.Context, sessionID, blockID string) error
	OpenLayer(ctx context.Context, opts rex.LayerOptions) (rex.Layer, error)
	Park(ctx context.Context, opts rex.ParkOptions) (string, error)
}

// Inbox is everything the verbs need. Every field is required except
// Snapshot, which may be nil.
type Inbox struct {
	Store  *state.Store
	Rex    Rex
	Config config.Config
	Git    worktree.Git
	GH     pulls.Runner
	System System
	Now    func() time.Time
	// Snapshot returns the watcher's last snapshot, or an empty one when
	// there is none yet.
	Snapshot func() (snapshot.Snapshot, error)
	// Getenv reads the environment, for the pane a verb runs from.
	Getenv func(string) string
	// Home holds the harnesses' own files, where a session id is looked up.
	Home string
	// Files reads the harnesses' own settings and transcripts, never
	// writing them. Nil reads none.
	Files harness.Reader
	// Layers sizes the form's floating layer. Nil leaves it as it opened.
	Layers LayerFitter
	// Form is the command that shows the new-agent form: this binary's own
	// absolute path and "new".
	Form []string
	// Parked is the command for the inbox parked on the left of each new
	// agent's tab. Empty parks none.
	Parked []string
}

// Target says which agent a verb is aimed at: an agent key, or a block id.
// With neither, it is the agent in the Rex block the command runs from.
type Target struct {
	Key   string
	Block string
}

// Agent is the agent a verb acted on, as the caller names it.
type Agent struct {
	Key string
	// Name is the alias if one is set, else the agent's name.
	Name     string
	Launched bool
}

// resolved is what a Target resolved to.
type resolved struct {
	key      string
	launched bool
	record   state.Record
	row      snapshot.Row
}

type places struct {
	byBlock  map[string]rex.TabBlock
	byLabel  map[string]rex.TabBlock
	byWindow map[string]rex.Window
	all      []rex.TabBlock
}

func (in *Inbox) target(ctx context.Context, t Target) (*state.State, resolved, error) {
	st, err := in.Store.Read()
	if err != nil {
		return nil, resolved{}, err
	}
	a, err := in.resolve(ctx, st, t)
	return st, a, err
}

func (in *Inbox) resolve(ctx context.Context, st *state.State, t Target) (resolved, error) {
	switch {
	case t.Key != "" && t.Block != "":
		return resolved{}, errors.New("give an agent or a block, not both")
	case t.Key != "":
		return in.byKey(st, t.Key)
	case t.Block != "":
		return in.byBlock(ctx, st, t.Block)
	}
	pane, ok := rex.PaneFromEnv(in.Getenv)
	if !ok {
		return resolved{}, errors.New("no agent given: name one, pass --block, or run this from an agent's Rex block")
	}
	return in.byBlock(ctx, st, pane.BlockID)
}

func (in *Inbox) byKey(st *state.State, key string) (resolved, error) {
	if rec, ok := st.Records[key]; ok {
		return resolved{key: key, launched: true, record: rec}, nil
	}
	snap, err := in.snapshot()
	if err != nil {
		return resolved{}, err
	}
	if row, ok := snap.Find(key); ok && !row.Launched {
		return resolved{key: key, row: row}, nil
	}
	return resolved{}, fmt.Errorf("no agent %q", key)
}

func (in *Inbox) byBlock(ctx context.Context, st *state.State, blockID string) (resolved, error) {
	all, err := in.places(ctx)
	if err != nil {
		return resolved{}, err
	}
	if p, ok := all.byBlock[blockID]; ok {
		if id, ok := rex.ParseAgentLabel(p.Label); ok {
			if rec, ok := st.Records[id]; ok {
				return resolved{key: id, launched: true, record: rec}, nil
			}
		}
	}
	snap, err := in.snapshot()
	if err != nil {
		return resolved{}, err
	}
	if row, ok := snap.Find(blockID); ok && !row.Launched {
		return resolved{key: blockID, row: row}, nil
	}
	return resolved{}, fmt.Errorf("block %s is not an agent", blockID)
}

func (in *Inbox) snapshot() (snapshot.Snapshot, error) {
	if in.Snapshot == nil {
		return snapshot.Snapshot{}, nil
	}
	snap, err := in.Snapshot()
	if err != nil {
		return snapshot.Snapshot{}, fmt.Errorf("reading the snapshot: %w", err)
	}
	return snap, nil
}

func rootAgent(st *state.State, a resolved) resolved {
	key := st.Root(a.key)
	if key == a.key {
		return a
	}
	return memberAgent(st, key)
}

func familyAgents(st *state.State, top resolved) []resolved {
	keys := st.Family(top.key)
	members := make([]resolved, len(keys))
	for i, key := range keys {
		members[i] = memberAgent(st, key)
	}
	return members
}

func memberAgent(st *state.State, key string) resolved {
	record, launched := st.Records[key]
	return resolved{key: key, launched: launched, record: record}
}

func describe(st *state.State, a resolved) Agent {
	return Agent{Key: a.key, Name: cmp.Or(st.Name(a.key), a.row.Label), Launched: a.launched}
}

// Rex can't look a block up by label, so finding a launched agent's block
// means reading every session's view.
func (in *Inbox) places(ctx context.Context) (places, error) {
	sessions, err := in.Rex.Sessions(ctx)
	if err != nil {
		return places{}, fmt.Errorf("listing Rex sessions: %w", err)
	}
	all := places{
		byBlock:  map[string]rex.TabBlock{},
		byLabel:  map[string]rex.TabBlock{},
		byWindow: map[string]rex.Window{},
	}
	for _, s := range sessions {
		view, err := in.Rex.View(ctx, s.ID)
		// A session can go between listing it and asking for its view.
		if errors.Is(err, rex.ErrNotFound) {
			continue
		}
		if err != nil {
			return places{}, fmt.Errorf("reading Rex session %s: %w", s.Label, err)
		}
		for _, w := range view.Windows {
			all.byWindow[w.ID] = w
			for _, b := range w.Blocks {
				p := rex.TabBlock{SessionID: s.ID, WindowID: w.ID, BlockID: b.ID, Label: b.Label}
				all.all = append(all.all, p)
				all.byBlock[b.ID] = p
				if b.Label != "" {
					all.byLabel[b.Label] = p
				}
			}
		}
		for _, b := range view.Detached {
			p := rex.TabBlock{SessionID: s.ID, BlockID: b.ID, Label: b.Label}
			all.all = append(all.all, p)
			all.byBlock[b.ID] = p
			if b.Label != "" {
				all.byLabel[b.Label] = p
			}
		}
	}
	return all, nil
}

func (p places) placeOf(a resolved) (rex.TabBlock, bool) {
	if a.launched {
		found, ok := p.byLabel[rex.AgentLabel(a.key)]
		return found, ok
	}
	found, ok := p.byBlock[a.key]
	return found, ok
}

func (in *Inbox) closeBlocks(ctx context.Context, members []resolved) error {
	all, err := in.places(ctx)
	if err != nil {
		return err
	}
	return in.closeBlocksIn(ctx, all, members)
}

func (in *Inbox) closeBlocksIn(ctx context.Context, all places, members []resolved) error {
	var blocks []string
	for _, m := range members {
		if p, ok := all.placeOf(m); ok {
			blocks = append(blocks, p.BlockID)
		}
	}
	if _, err := rex.CloseAll(ctx, in.Rex, all.all, blocks); err != nil {
		return fmt.Errorf("closing the tabs of %s: %w", members[0].key, err)
	}
	return nil
}
