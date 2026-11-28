package watcher

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// rows builds the snapshot's rows from the agents and the state, by
// section. A family's members all go in the family's section, root first.
func rows(agents []agent, st *state.State, now time.Time, foldWorking bool) map[triage.Section][]snapshot.Row {
	out := map[triage.Section][]snapshot.Row{}
	for _, fam := range families(agents, st) {
		members := fam.members()
		triaged := make([]triage.Row, len(members))
		for i, a := range members {
			entry := st.Entries[a.key]
			triaged[i] = triage.Row{Agent: a.triage(entry, st.PullRequests[a.key]), Entry: entry}
		}
		section := triage.Family{Root: triaged[0], Children: triaged[1:]}.Section(now, foldWorking)
		for i, a := range members {
			row := snapshotRow(a, triaged[i], st)
			row.Closed = i > 0 && !a.live() && fam.root.live()
			out[section] = append(out[section], row)
		}
	}
	return out
}

func snapshotRow(a agent, r triage.Row, st *state.State) snapshot.Row {
	row := snapshot.Row{
		Key:           a.key,
		Label:         label(st.Name(a.key), a.status.title, a.dir(), a.harness),
		Alias:         r.Entry.Alias,
		Harness:       a.harness,
		Status:        r.Agent.Status,
		Kind:          snapshot.Kind(a.status.kind),
		Detail:        a.status.msg,
		Dir:           a.dir(),
		Unread:        r.Unread(),
		Read:          r.Read(),
		PinnedAt:      r.Entry.PinnedAt,
		WakeAt:        r.Entry.WakeAt,
		UntilWoken:    r.Entry.UntilWoken,
		StateSince:    r.Entry.StateSince,
		Began:         a.record.Began,
		WaitingOnWork: r.Agent.WaitingOnWork,
		PullRequests:  headlineFirst(r.Agent, st.EffectivePullRequests(a.key)),
		Launched:      a.launched,
		Parent:        a.record.Parent,
	}
	if a.live() {
		row.RexSession, row.RexWindow, row.RexBlock = a.sessionID, a.block.windowID, a.block.id
	}
	return row
}

// label is what a row is called: the agent's name (its alias, harness title
// or launch name), else the title its status reports, else its directory's
// name. The harness's name is the last resort, so no row is blank.
func label(name, title, dir, harness string) string {
	for _, l := range []string{name, title} {
		if l != "" {
			return l
		}
	}
	if dir != "" {
		return filepath.Base(dir)
	}
	return harness
}

func headlineFirst(a triage.Agent, prs []state.PullRequest) []state.PullRequest {
	head, ok := a.Headline()
	i := slices.IndexFunc(prs, func(pr state.PullRequest) bool { return pr.URL == head.URL })
	if !ok || i <= 0 {
		return prs
	}
	out := append([]state.PullRequest{prs[i]}, prs[:i]...)
	return append(out, prs[i+1:]...)
}
