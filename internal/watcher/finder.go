package watcher

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// finder finds and refreshes agents' pull requests through git, gh and
// Rex captures. Those calls can take seconds, so it runs on a goroutine of
// its own, which alone uses the Refresher.
type finder struct {
	rex       Rex
	gh        *ghProbe
	git       worktree.Git
	refresher *pulls.Refresher
	log       *slog.Logger
}

// job is one piece of work for the finder.
type job interface {
	// id is the same for two jobs that would do the same work, so the
	// queue keeps only one.
	id() string
	run(ctx context.Context, f *finder) finding
}

// finding is what a job found, for the loop to merge into the state.
type finding struct {
	// key is the agent the pull requests are for, and empty for a refresh.
	key string
	prs []state.PullRequest
	// title is the harness's new title for a launched agent, if it has one.
	title string
	// sessionID is the harness's session id learned for a launched agent.
	sessionID string
	// hasStatus reports whether status holds a fresh reading from the
	// harness's StatusFinder (including nil when nothing is written yet).
	hasStatus bool
	status    []rex.StatusRecord
	// gh is whether the job found gh, if it ran gh at all.
	gh ghSeen
}

type ghSeen int

const (
	ghUntried ghSeen = iota
	ghFound
	ghMissing
)

// ghProbe runs gh and notes whether the last call found it. A watcher
// started from a login shell can lack the PATH that holds gh, and every
// pull request then stops updating with nothing on screen to say why.
type ghProbe struct {
	gh   pulls.Runner
	seen ghSeen
}

func (p *ghProbe) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	out, err := p.gh.Run(ctx, dir, args...)
	p.seen = ghFound
	if errors.Is(err, exec.ErrNotFound) {
		p.seen = ghMissing
	}
	return out, err
}

// work runs jobs until ctx ends.
func (f *finder) work(ctx context.Context, jobs <-chan job, findings chan<- finding) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-jobs:
			found := f.run(ctx, j)
			select {
			case findings <- found:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (f *finder) run(ctx context.Context, j job) finding {
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	f.gh.seen = ghUntried
	found := j.run(ctx, f)
	found.gh = f.gh.seen
	return found
}

// warn logs a failed gh, git or capture call, unless the watcher is
// stopping and the failure is only that.
func (f *finder) warn(ctx context.Context, msg string, args ...any) {
	if !errors.Is(ctx.Err(), context.Canceled) {
		f.log.Warn(msg, args...)
	}
}

// mergeInto adds what was found to the pull requests remembered in st.
func (fd finding) mergeInto(st *state.State) {
	if fd.key != "" {
		if len(fd.prs) > 0 {
			st.MergePullRequests(fd.key, fd.prs)
		}
		if rec, ok := st.Records[fd.key]; ok {
			changed := false
			if fd.sessionID != "" && rec.SessionID == "" {
				rec.SessionID = fd.sessionID
				changed = true
			}
			if fd.title != "" {
				rec.Title = fd.title
				changed = true
			}
			if changed {
				st.Records[fd.key] = rec
			}
		}
		return
	}
	fresh := map[string]state.PullRequest{}
	for _, pr := range fd.prs {
		fresh[pr.URL] = pr
	}
	for key, prs := range st.PullRequests {
		var update []state.PullRequest
		for _, pr := range prs {
			if f, ok := fresh[pr.URL]; ok {
				update = append(update, f)
			}
		}
		if update != nil {
			st.MergePullRequests(key, update)
		}
	}
}

// branchJob finds the pull requests of every branch checked out in a
// launched agent's worktree.
type branchJob struct {
	key      string
	worktree string
}

func (j branchJob) id() string { return "branches " + j.key }

func (j branchJob) run(ctx context.Context, f *finder) finding {
	branches, err := worktree.Branches(ctx, f.git, j.worktree)
	if err != nil {
		f.warn(ctx, "reading a worktree's branches", "agent", j.key, "err", err)
		return finding{key: j.key}
	}
	skip := worktree.DefaultBranches(ctx, f.git, j.worktree)
	branches = slices.DeleteFunc(branches, func(b string) bool { return slices.Contains(skip, b) })
	prs, err := pulls.FindByBranch(ctx, f.gh, j.worktree, branches)
	if err != nil {
		f.warn(ctx, "finding pull requests by branch", "agent", j.key, "err", err)
	}
	return finding{key: j.key, prs: prs}
}

// branchJob looks for a's pull requests in its worktree, if a is a live
// agent launched into one.
func (a sighting) branchJob() (branchJob, bool) {
	if !a.live() || !a.launched || a.record.Worktree == "" {
		return branchJob{}, false
	}
	return branchJob{key: a.key, worktree: a.record.Worktree}, true
}

// captureJob reads the pull request links on an agent's screen.
type captureJob struct {
	key       string
	sessionID string
	blockID   string
}

func (j captureJob) id() string { return "capture " + j.key }

func (j captureJob) run(ctx context.Context, f *finder) finding {
	text, err := f.rex.Capture(ctx, j.sessionID, j.blockID)
	if err != nil {
		f.warn(ctx, "capturing a block", "agent", j.key, "err", err)
		return finding{key: j.key}
	}
	return finding{key: j.key, prs: pulls.FindInText(text)}
}

// refreshJob asks gh about the remembered pull requests that are due.
type refreshJob struct {
	prs []state.PullRequest
	now time.Time
}

func (refreshJob) id() string { return "refresh" }

func (j refreshJob) run(ctx context.Context, f *finder) finding {
	prs, err := f.refresher.Refresh(ctx, j.prs, j.now)
	if err != nil {
		f.warn(ctx, "refreshing pull requests", "err", err)
	}
	return finding{prs: prs}
}
