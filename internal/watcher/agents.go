package watcher

import (
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// sighting is one look at an agent: a block that is an agent, or a
// launched agent's record whose block has closed.
type sighting struct {
	identity
	// record is the zero Record for a found agent.
	record state.Record
	// block is nil when a launched agent's block has closed.
	block     *block
	sessionID string
	status    rolled
	seen      bool
}

func (a sighting) live() bool {
	return a.block != nil
}

func (a sighting) placed() bool {
	return a.block != nil && a.block.windowID != ""
}

func (a sighting) anyWorking() bool {
	return a.live() && a.status.anyWorking
}

// dir is where the agent works: its record says, or else Rex does.
func (a sighting) dir() string {
	if a.record.Dir != "" {
		return a.record.Dir
	}
	if a.block != nil {
		return a.block.dir
	}
	return ""
}

// repo is the main checkout of the repository the agent's worktree belongs
// to: as the record kept it, else read from the worktree's .git file, which
// costs a file read rather than a git run, since it is asked on every
// loop.
func (a sighting) repo() string {
	if a.record.Repo != "" {
		return a.record.Repo
	}
	return worktree.MainCheckout(a.dir())
}

// triage is what the rules need to know about the agent. prs are the
// agent's effective pull requests. One whose block has closed keeps the
// status it was last seen with, unless that was working: its work ended
// with its tab, and nothing that reads the status should take it for busy.
func (a sighting) triage(entry triage.Entry, prs []state.PullRequest) triage.Agent {
	status := a.status.status
	if !a.live() {
		switch entry.LastStatus {
		case "":
			status = triage.StatusStarting
		case triage.StatusWorking:
			status = triage.StatusIdle
		default:
			status = entry.LastStatus
		}
	}
	return triage.Agent{
		Status:        status,
		HasBlock:      a.live(),
		WaitingOnWork: a.live() && a.status.waitingOnWork,
		Began:         a.record.Began.Time,
		PullRequests:  state.TriagePullRequests(prs),
	}
}

// collectAgents lists every agent in the world and every launched agent in
// st, sorted by key. When two blocks carry the same agent's label, the
// first in the world's order speaks for it.
func collectAgents(w *world, st *state.State, harnesses harness.Set) []sighting {
	byKey := map[string]sighting{}
	for _, b := range w.blocks() {
		id, ok := identify(b.id, b.label, b.records, st.Records, harnesses)
		if !ok {
			continue
		}
		if _, dup := byKey[id.key]; dup {
			continue
		}
		records := b.records
		if len(records) == 0 {
			records = w.inferred[id.key]
		}
		byKey[id.key] = sighting{
			identity:  id,
			record:    st.Records[id.key],
			block:     b.block,
			sessionID: b.sessionID,
			status:    rollUp(records),
			seen:      w.shown(b.sessionID, b.windowID),
		}
	}
	for id, record := range st.Records {
		if _, ok := byKey[id]; !ok {
			a := sighting{record: record, sessionID: record.RexSession}
			a.key, a.launched, a.harness = id, true, record.Harness
			byKey[id] = a
		}
	}
	agents := make([]sighting, 0, len(byKey))
	for _, key := range sortedKeys(byKey) {
		agents = append(agents, byKey[key])
	}
	return agents
}
