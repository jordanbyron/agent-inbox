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
func rows(agents []sighting, st *state.State, now time.Time, foldWorking bool) map[triage.Section][]snapshot.Row {
	out := map[triage.Section][]snapshot.Row{}
	for _, fam := range families(agents, st) {
		members := fam.members()
		tf, triaged := fam.triage(st)
		section := tf.Section(now, foldWorking)
		canSnoozePR := len(st.WatchableOpenPRs(fam.root.key)) > 0
		for i, a := range members {
			row := snapshotRow(a, triaged[i], st.Name(a.key), st.EffectivePullRequests(a.key))
			row.CanSnoozePR = canSnoozePR
			row.Parent = st.Parent(a.key)
			row.Closed = i > 0 && !a.live() && fam.root.live()
			out[section] = append(out[section], row)
		}
	}
	return out
}

func snapshotRow(a sighting, r triage.Row, name string, prs []state.PullRequest) snapshot.Row {
	row := snapshot.Row{
		Key:           a.key,
		Label:         label(name, a.status.title, a.dir(), a.harness),
		Alias:         r.Entry.Alias,
		Harness:       a.harness,
		Status:        r.Agent.Status,
		Kind:          snapshot.Kind(a.status.kind),
		Detail:        a.status.msg,
		Dir:           a.dir(),
		Repo:          a.repo(),
		Unread:        r.Unread(),
		Read:          r.Read(),
		PinnedAt:      r.Entry.PinnedAt,
		Snooze:        r.Entry.Snooze.Summary(),
		StateSince:    r.Entry.StateSince,
		Began:         a.record.Began,
		WaitingOnWork: r.Agent.WaitingOnWork,
		OpenWork:      a.status.openWork,
		PRWoke:        r.Entry.WokeFromPR(),
		PullRequests:  headlineFirst(r.Agent, prs),
		Launched:      a.launched,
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
