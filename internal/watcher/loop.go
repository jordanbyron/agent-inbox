package watcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/reap"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// watcher is one run of the watcher. The goroutine in run owns every field;
// the finder's goroutine shares nothing with it and talks only over the
// jobs and findings channels.
type watcher struct {
	rex     Rex
	store   *state.Store
	clock   Clock
	cfg     config.Config
	version string
	home    string
	log     *slog.Logger
	finder  *finder

	world  *world
	st     *state.State
	agents []sighting
	rec    recorder
	// statuses are the live agents' statuses at the last observation, to
	// tell when one finishes a turn.
	statuses map[string]triage.Status
	// found waits to be merged into the state at the next observation.
	found []finding
	// queue waits for the finder, which takes one job at a time.
	queue          []job
	refreshing     bool
	lastScan       time.Time
	lastTitleScan  time.Time
	lastStatusScan time.Time
	// unclosable are the blocks of families Rex refused to close, not
	// asked again.
	unclosable map[string]bool
	// held gives, for each family closeTabs would close but for an app
	// it hasn't heard from, the apps last logged as holding it.
	held map[string]string

	lastBody []byte
	wroteAt  time.Time

	reaper   *reap.Reaper
	lastReap time.Time

	reopener Reopener
	// reopenFailed gives, for each shelved agent a reopen failed for, when
	// it failed, so it is tried again only after reopenRetryAfter.
	reopenFailed map[string]time.Time

	releases Releases
	latest   string

	asker harness.Asker
	usage map[string][]harness.Window

	// ghMissing is whether the last job to run gh couldn't find it.
	ghMissing bool

	failedProbes int
}

func newWatcher(opts Options, store *state.Store) (*watcher, error) {
	st, err := store.Read()
	if err != nil {
		return nil, err
	}
	gh := &ghProbe{gh: opts.GH}
	w := &watcher{
		rex:     opts.Rex,
		store:   store,
		clock:   opts.Clock,
		cfg:     opts.Config,
		version: opts.Version,
		home:    opts.Home,
		log:     opts.Log,
		finder: &finder{
			rex:       opts.Rex,
			gh:        gh,
			git:       opts.Git,
			refresher: pulls.NewRefresher(gh),
			log:       opts.Log,
		},
		world:      newWorld(),
		st:         st,
		statuses:   map[string]triage.Status{},
		unclosable: map[string]bool{},
		releases:   opts.Releases,
		asker:      opts.Asker,
		reopener:   opts.Reopener,

		reopenFailed: map[string]time.Time{},
	}
	if opts.Config.Reap && opts.Deleter != nil {
		w.reaper = &reap.Reaper{Deleter: opts.Deleter}
	}
	return w, nil
}

// run is the loop. It returns once ctx ends or the Rex server goes away,
// after the goroutines it started have stopped.
func (w *watcher) run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	jobs := make(chan job)
	findings := make(chan finding)
	var wg sync.WaitGroup
	wg.Go(func() { w.finder.work(ctx, jobs, findings) })
	latest := make(chan string)
	if w.releases != nil {
		wg.Go(func() { w.watchReleases(ctx, latest) })
	}
	usage := make(chan map[string][]harness.Window)
	if w.asker != nil {
		wg.Go(func() { w.watchUsage(ctx, usage) })
	}

	events, ended := w.rex.Events(ctx)
	defer func() {
		cancel()
		wg.Wait()
		drain(events)
	}()

	if err := w.scan(ctx); err != nil {
		return err
	}
	var fsEvents <-chan fsnotify.Event
	var fsErrors <-chan error
	if fs := w.watchState(); fs != nil {
		defer func() { _ = fs.Close() }()
		fsEvents, fsErrors = fs.Events, fs.Errors
	}
	ticker := w.clock.NewTicker(tickEvery)
	defer ticker.Stop()

	w.reconcile(ctx)
	for {
		var send chan<- job
		var next job
		if len(w.queue) > 0 {
			send, next = jobs, w.queue[0]
		}
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-events:
			if !ok {
				events = nil
				if !w.serverUp(ctx, <-ended) {
					return nil
				}
				continue
			}
			if !w.handle(ctx, event) {
				continue
			}
		case event, ok := <-fsEvents:
			if !ok {
				fsEvents = nil
			}
			if !ok || !state.IsStateFile(event.Name) {
				continue
			}
		case err, ok := <-fsErrors:
			if !ok {
				fsErrors = nil
			} else {
				w.log.Warn("watching the state directory", "err", err)
			}
			continue
		case now := <-ticker.C():
			if events == nil {
				events, ended = w.reconnect(ctx)
			}
			w.onTick(now)
		case w.latest = <-latest:
		case w.usage = <-usage:
		case found := <-findings:
			if found.hasStatus {
				w.world.setInferred(found.key, found.status)
			}
			w.found = append(w.found, found)
			if found.gh != ghUntried {
				w.ghMissing = found.gh == ghMissing
			}
			if found.key == "" {
				w.refreshing = false
			}
		case send <- next:
			w.queue = w.queue[1:]
			if _, ok := next.(refreshJob); ok {
				w.refreshing = true
			}
			continue
		}
		w.reconcile(ctx)
	}
}

// drain waits for the event stream's goroutine to finish. A nil stream is
// one that already ended.
func drain(events <-chan rex.Event) {
	if events == nil {
		return
	}
	for range events {
	}
}

// serverUp reports whether the server may still be there after its event
// stream ended. If it may, the next tick reconnects.
func (w *watcher) serverUp(ctx context.Context, reason error) bool {
	if ctx.Err() != nil {
		return false
	}
	if _, err := w.rex.Server(ctx); err != nil {
		w.failedProbes++
		if w.failedProbes >= serverProbes {
			w.log.Info("the Rex server is gone", "reason", reason, "err", err)
			return false
		}
		w.log.Warn("the Rex server didn't answer; trying again", "err", err)
		return true
	}
	w.log.Warn("the Rex event stream ended; reconnecting", "reason", reason)
	return true
}

// reconnect follows the events again, and scans everything, since what
// happened while the stream was down is lost.
func (w *watcher) reconnect(ctx context.Context) (<-chan rex.Event, <-chan error) {
	events, ended := w.rex.Events(ctx)
	if err := w.scan(ctx); err != nil {
		w.log.Warn("scanning Rex after reconnecting", "err", err)
		return events, ended
	}
	w.failedProbes = 0
	w.log.Info("reconnected to the Rex event stream")
	return events, ended
}

// onTick queues the work the clock brings due. The observation that
// follows every tick is what wakes snoozes and writes the heartbeat.
func (w *watcher) onTick(now time.Time) {
	if now.Sub(w.lastScan) >= branchScanEvery {
		w.lastScan = now
		for _, a := range w.agents {
			if a.live() && a.launched && a.record.Worktree != "" {
				w.enqueue(branchJob{key: a.key, worktree: a.record.Worktree})
			}
		}
	}
	if now.Sub(w.lastTitleScan) >= titleScanEvery {
		w.lastTitleScan = now
		for _, a := range w.agents {
			if j, ok := w.titleJob(a); ok {
				w.enqueue(j)
			}
		}
	}
	if now.Sub(w.lastStatusScan) >= statusScanEvery {
		w.lastStatusScan = now
		for _, a := range w.agents {
			if j, ok := w.statusJob(a); ok {
				w.enqueue(j)
			}
		}
	}
	if prs := unresolved(w.st); !w.refreshing && len(prs) > 0 {
		w.enqueue(refreshJob{prs: prs, now: now})
	}
}

// unresolved is every remembered pull request gh may yet have news of.
func unresolved(st *state.State) []state.PullRequest {
	var out []state.PullRequest
	seen := map[string]bool{}
	for _, key := range sortedKeys(st.PullRequests) {
		for _, pr := range st.PullRequests[key] {
			if pr.ResolvedAt.IsZero() && !seen[pr.URL] {
				seen[pr.URL] = true
				out = append(out, pr)
			}
		}
	}
	return out
}

func (w *watcher) enqueue(j job) {
	for _, queued := range w.queue {
		if queued.id() == j.id() {
			return
		}
	}
	w.queue = append(w.queue, j)
}

// reconcile brings the state, the tabs and the snapshot up to date with what
// the watcher has just learned. It reads the clock once, so the state and
// the snapshot it writes agree about whether a snooze has run out.
func (w *watcher) reconcile(ctx context.Context) {
	now := w.clock.Now()
	w.fillDirs(ctx, now)
	w.recordAndAct(ctx, now)
	w.publish(now)
}

// recordAndAct records what the watcher sees, then types nudges and closes
// and deletes what the rules say to. It acts only after an observation was
// written: one that wasn't pairs the state with an older picture of Rex.
func (w *watcher) recordAndAct(ctx context.Context, now time.Time) {
	if !w.record(now) {
		return
	}
	w.typeNudges(ctx)
	if w.closeTabs(ctx, now) && !w.record(now) {
		return
	}
	if w.reopenShelved(ctx, now) && !w.record(now) {
		return
	}
	if w.reapDue(ctx, now) {
		w.record(now)
	}
}

// record writes one observation of every agent in a single update, and
// reports whether it could.
func (w *watcher) record(now time.Time) bool {
	found := w.found
	var agents []sighting
	var obs observation
	err := w.update(func(st *state.State) {
		agents = collectAgents(w.world, st, w.cfg.Harnesses)
		obs = w.rec.observe(st, agents, found, w.cfg.Harnesses, now)
	})
	if err != nil {
		w.log.Error("recording what Rex shows", "err", err)
		return false
	}
	w.found = nil
	w.rec.commit(obs)
	w.agents = agents
	w.world.pruneInferred(agents)
	w.queueTurnEnds()
	return true
}

var errUnchanged = errors.New("nothing changed")

// update applies change to the latest state, and writes it only if change
// changed something.
func (w *watcher) update(change func(*state.State)) error {
	err := w.store.Update(func(st *state.State) error {
		before, err := json.Marshal(st)
		if err != nil {
			return err
		}
		change(st)
		w.st = st
		after, err := json.Marshal(st)
		if err != nil {
			return err
		}
		if bytes.Equal(before, after) {
			return errUnchanged
		}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	return err
}

// queueTurnEnds looks for pull requests for each agent that has just
// finished a turn, or was first seen between turns.
func (w *watcher) queueTurnEnds() {
	statuses := map[string]triage.Status{}
	for _, a := range w.agents {
		if !a.live() {
			continue
		}
		now := a.status.status
		statuses[a.key] = now
		prev, had := w.statuses[a.key]
		between := now != triage.StatusWorking && now != triage.StatusStarting
		if between && (!had || prev == triage.StatusWorking || prev == triage.StatusStarting) {
			for _, j := range findJobs(a) {
				w.enqueue(j)
			}
		}
	}
	w.statuses = statuses
}

// findJobs reads every agent's screen, and also looks in a launched
// agent's worktree, which knows its branches exactly. The screen still
// matters there: an agent can open its pull request in another repository.
func findJobs(a sighting) []job {
	capture := captureJob{key: a.key, sessionID: a.sessionID, blockID: a.block.id}
	if a.launched && a.record.Worktree != "" {
		return []job{branchJob{key: a.key, worktree: a.record.Worktree}, capture}
	}
	return []job{capture}
}

// closeTabs closes the blocks of every family whose work has landed and
// detaches the tabs of every snoozed family out of sight, reporting whether
// it acted on any. The observation after it settles closed families.
func (w *watcher) closeTabs(ctx context.Context, now time.Time) bool {
	toClose := slices.Concat(toAutoSettle(w.agents, w.st, now), toShelve(w.agents, w.st, now))
	toClose = slices.DeleteFunc(toClose, func(fam closing) bool {
		return slices.ContainsFunc(fam.blocks, func(b string) bool { return w.unclosable[b] })
	})
	unheard := w.world.unheardApps()
	w.logHeld(toClose, unheard)
	if len(unheard) > 0 {
		return false
	}
	closed := false
	for _, fam := range toClose {
		if fam.fate == fateShelve {
			wholeTabs, err := w.world.detachAll(ctx, w.rex, fam.blocks)
			if err != nil {
				w.log.Error("detaching a snoozed tab", "agent", fam.root, "blocks", fam.blocks, "err", err)
				for _, b := range fam.blocks {
					w.unclosable[b] = true
				}
				continue
			}
			if err := w.update(func(st *state.State) {
				for _, key := range fam.keys {
					st.EditEntry(key, func(e *triage.Entry) {
						e.Shelve(now)
					})
				}
			}); err != nil {
				w.log.Error("recording a shelved tab", "agent", fam.root, "err", err)
			}
			w.log.Info("detached a snoozed tab", "agent", fam.root, "blocks", fam.blocks, "whole_tabs", wholeTabs, "reason", fam.reason)
			closed = true
			continue
		}
		wholeTabs, err := w.world.closeAll(ctx, w.rex, fam.blocks)
		if err != nil {
			w.log.Error("closing a tab", "agent", fam.root, "blocks", fam.blocks, "err", err)
			for _, b := range fam.blocks {
				w.unclosable[b] = true
			}
			continue
		}
		w.rec.closedFor(fam.fate, fam.keys)
		w.log.Info("closed a tab", "agent", fam.root, "blocks", fam.blocks, "whole_tabs", wholeTabs, "reason", fam.reason)
		closed = true
	}
	return closed
}

// reopenShelved resumes every shelved agent whose family's snooze has ended,
// and reports whether it reopened any. One that fails is logged and tried
// again after reopenRetryAfter, rather than at every observation.
func (w *watcher) reopenShelved(ctx context.Context, now time.Time) bool {
	if w.reopener == nil {
		return false
	}
	reopened := false
	for _, key := range toReopen(w.agents, w.st, now) {
		if failed, ok := w.reopenFailed[key]; ok && now.Sub(failed) < reopenRetryAfter {
			continue
		}
		if err := w.reopener.Reopen(ctx, key); err != nil {
			w.log.Error("reopening a snoozed tab; trying again later", "agent", key, "err", err)
			w.reopenFailed[key] = now
			continue
		}
		delete(w.reopenFailed, key)
		w.log.Info("reopened a snoozed tab", "agent", key)
		reopened = true
	}
	return reopened
}

// logHeld logs each family that waits on unheard apps, when it starts
// waiting and whenever the apps it waits on change, and forgets the rest.
// An app with no window open sizes nothing, so one unheard since the last
// scan holds every family until it opens one.
func (w *watcher) logHeld(toClose []closing, unheard []rex.App) {
	var names []string
	for _, app := range unheard {
		name := app.ClientID
		if app.Label != "" {
			name = app.Label + " (" + app.ClientID + ")"
		}
		names = append(names, name)
	}
	apps := strings.Join(names, ", ")
	held := map[string]string{}
	if apps != "" {
		for _, fam := range toClose {
			held[fam.root] = apps
			if w.held[fam.root] != apps {
				w.log.Info("holding a tab open until each Rex app shows a tab", "agent", fam.root, "apps", apps, "reason", fam.reason)
			}
		}
	}
	w.held = held
}

// publish writes the snapshot when it changed or the heartbeat is due.
func (w *watcher) publish(now time.Time) {
	snap := snapshot.New(w.version, rows(w.agents, w.st, now, w.cfg.FoldWorking), snapshot.Sort(w.cfg.Sort))
	snap.Latest = w.latest
	snap.Usage = w.usage
	snap.GHMissing = w.ghMissing
	body, err := json.Marshal(snap)
	if err != nil {
		w.log.Error("encoding the snapshot", "err", err)
		return
	}
	if bytes.Equal(body, w.lastBody) && now.Sub(w.wroteAt) < HeartbeatEvery {
		return
	}
	if err := w.store.WriteSnapshot(snap, now); err != nil {
		w.log.Error("writing the snapshot", "err", err)
		return
	}
	w.lastBody, w.wroteAt = body, now
}

// watchState watches the state directory, so the loop hears at once when
// another command replaces state.json. It watches the directory rather
// than the file because every writer renames a new file over the old one.
// With no watch, the tick's observation has to do.
func (w *watcher) watchState() *fsnotify.Watcher {
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		w.log.Warn("watching the state directory; relying on the tick", "err", err)
		return nil
	}
	if err := fs.Add(w.store.Dir()); err != nil {
		_ = fs.Close()
		w.log.Warn("watching the state directory; relying on the tick", "err", err)
		return nil
	}
	return fs
}

func (w *watcher) reapDue(ctx context.Context, now time.Time) bool {
	if w.reaper == nil || now.Sub(w.lastReap) < reapEvery {
		return false
	}
	w.lastReap = now
	ctx, cancel := context.WithTimeout(ctx, reapTimeout)
	defer cancel()
	reaped := false
	for _, r := range w.reaper.Sweep(ctx, w.st, now) {
		days := int(now.Sub(r.LastSettledAt).Hours() / 24)
		if r.Err != nil {
			w.log.Warn("kept a family reap is due to delete; trying again in a day",
				"agent", r.Key, "name", r.Name, "settled_days", days, "err", r.Err)
			continue
		}
		w.log.Info("reaped a family", "agent", r.Key, "name", r.Name, "members", r.Members, "settled_days", days)
		reaped = true
	}
	return reaped
}

// watchReleases asks for the newest release now and every releaseEvery
// after, until ctx ends. One it can't learn keeps the last it did.
func (w *watcher) watchReleases(ctx context.Context, latest chan<- string) {
	ticker := w.clock.NewTicker(tickEvery)
	defer ticker.Stop()
	var asked time.Time
	for {
		if now := w.clock.Now(); asked.IsZero() || now.Sub(asked) >= releaseEvery {
			asked = now
			if tag, ok := w.askRelease(ctx); ok {
				select {
				case latest <- tag:
				case <-ctx.Done():
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
		}
	}
}

func (w *watcher) askRelease(ctx context.Context) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	tag, err := w.releases.Latest(ctx)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			w.log.Warn("asking for the latest release", "err", err)
		}
		return "", false
	}
	return tag, true
}

// watchUsage asks the harnesses for their usage now and every usageEvery
// after, until ctx ends. A harness that fails to answer keeps what it last
// said for up to usageKeptFor, and its error is logged when it changes.
func (w *watcher) watchUsage(ctx context.Context, out chan<- map[string][]harness.Window) {
	ticker := w.clock.NewTicker(tickEvery)
	defer ticker.Stop()
	var asked time.Time
	usage := map[string][]harness.Window{}
	answeredAt := map[string]time.Time{}
	lastErr := ""
	for {
		if now := w.clock.Now(); asked.IsZero() || now.Sub(asked) >= usageEvery {
			asked = now
			askCtx, cancel := context.WithTimeout(ctx, findTimeout)
			answered, err := w.cfg.Harnesses.AskUsage(askCtx, w.asker)
			cancel()
			if ctx.Err() != nil {
				return
			}
			if msg := fmt.Sprint(err); err != nil && msg != lastErr {
				w.log.Warn("asking the harnesses for their usage", "err", err)
			}
			lastErr = fmt.Sprint(err)
			usage = maps.Clone(usage)
			for name, windows := range answered {
				usage[name], answeredAt[name] = windows, now
			}
			for name, at := range answeredAt {
				if now.Sub(at) > usageKeptFor {
					delete(usage, name)
					delete(answeredAt, name)
				}
			}
			select {
			case out <- usage:
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
		}
	}
}
