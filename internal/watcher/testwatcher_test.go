package watcher_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/reap"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rex/rextest"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

var t0 = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

const waitFor = 5 * time.Second

// manualClock moves only when a test advances it, and fires every ticker
// once each time it does.
type manualClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*manualTicker
}

type manualTicker struct {
	c chan time.Time
}

func (t *manualTicker) C() <-chan time.Time { return t.c }
func (t *manualTicker) Stop()               {}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) NewTicker(time.Duration) watcher.Ticker {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &manualTicker{c: make(chan time.Time, 1)}
	c.tickers = append(c.tickers, t)
	return t
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for _, t := range c.tickers {
		select {
		case t.c <- c.now:
		default:
		}
	}
}

// ghPR is a pull request as the fake gh describes it.
type ghPR struct {
	state            string
	reviewDecision   string
	mergeStateStatus string
	unresolved       int
	commentAt        time.Time
	closedAt         time.Time
}

// fakeGH answers the two graphql queries pulls sends, from pull requests a
// test sets, all in repository o/r.
type fakeGH struct {
	mu       sync.Mutex
	branches map[string]int
	prs      map[int]ghPR
	// hangs is how many calls, from the next, hang until their context ends.
	hangs int
	// missing makes every call fail as exec does when gh is not on PATH.
	missing bool
}

func (g *fakeGH) setMissing(missing bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.missing = missing
}

func newFakeGH() *fakeGH {
	return &fakeGH{branches: map[string]int{}, prs: map[int]ghPR{}}
}

func (g *fakeGH) set(number int, pr ghPR, branch string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prs[number] = pr
	if branch != "" {
		g.branches[branch] = number
	}
}

var (
	branchArg   = regexp.MustCompile(`^b(\d+)=(.*)$`)
	numberField = regexp.MustCompile(`pr(\d+): pullRequest\(number: \d+\)`)
)

func (g *fakeGH) Run(ctx context.Context, _ string, args ...string) ([]byte, error) {
	g.mu.Lock()
	if g.hangs > 0 {
		g.hangs--
		g.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer g.mu.Unlock()
	if g.missing {
		return nil, fmt.Errorf("running gh: %w", &exec.Error{Name: "gh", Err: exec.ErrNotFound})
	}
	fields := map[string]any{}
	for _, arg := range args {
		if m := branchArg.FindStringSubmatch(arg); m != nil {
			var nodes []any
			if n, ok := g.branches[m[2]]; ok {
				nodes = append(nodes, g.node(n))
			}
			fields["b"+m[1]] = map[string]any{"nodes": nodes}
		}
		if strings.HasPrefix(arg, "query=") {
			for _, m := range numberField.FindAllStringSubmatch(arg, -1) {
				n, _ := strconv.Atoi(m[1])
				if _, ok := g.prs[n]; ok {
					fields["pr"+m[1]] = g.node(n)
				}
			}
		}
	}
	return json.Marshal(map[string]any{"data": map[string]any{"repository": fields}})
}

func (g *fakeGH) node(n int) map[string]any {
	pr := g.prs[n]
	node := map[string]any{
		"number": n, "url": prURL(n), "title": "PR " + strconv.Itoa(n),
		"state": pr.state, "mergeable": "MERGEABLE",
	}
	if pr.reviewDecision != "" {
		node["reviewDecision"] = pr.reviewDecision
	}
	if pr.mergeStateStatus != "" {
		node["mergeStateStatus"] = pr.mergeStateStatus
	}
	if pr.unresolved > 0 {
		threads := make([]map[string]any, pr.unresolved)
		for i := range threads {
			thread := map[string]any{"isResolved": false, "isOutdated": false}
			if !pr.commentAt.IsZero() {
				thread["comments"] = map[string]any{
					"nodes": []map[string]any{{
						"createdAt": pr.commentAt.Format(time.RFC3339),
						"author":    map[string]any{"__typename": "User"},
					}},
				}
			}
			threads[i] = thread
		}
		node["reviewThreads"] = map[string]any{"nodes": threads}
	} else if !pr.commentAt.IsZero() {
		node["comments"] = map[string]any{
			"nodes": []map[string]any{{
				"createdAt": pr.commentAt.Format(time.RFC3339),
				"author":    map[string]any{"__typename": "User"},
			}},
		}
	}
	if !pr.closedAt.IsZero() {
		node["closedAt"] = pr.closedAt.Format(time.RFC3339)
	}
	return node
}

func prURL(n int) string {
	return fmt.Sprintf("https://github.com/o/r/pull/%d", n)
}

// syncBuffer is a log a test can read while the watcher writes it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// testWatcher is one watcher running against a fake Rex server, a fake gh, a
// manual clock and a temporary state directory.
type testWatcher struct {
	t       *testing.T
	rex     *rextest.Fake
	gh      *fakeGH
	clock   *manualClock
	dir     string
	home    string
	store   *state.Store
	log     *syncBuffer
	done    chan error
	cfg     config.Config
	deleter reap.Deleter
	// reopener answers the watcher's reopens, as verbs.Inbox would.
	reopener *fakeReopener
	// beforeClose, when set, runs as the watcher asks Rex to close a tab,
	// before it closes.
	beforeClose func()
	// releases, when set, answers the watcher's asks for the latest release.
	releases watcher.Releases
	// asker, when set, answers the watcher's asks for the harnesses' usage.
	asker harness.Asker
}

func newTestWatcher(t *testing.T) *testWatcher {
	t.Helper()
	dir := t.TempDir()
	tw := &testWatcher{
		t:     t,
		rex:   rextest.New(rex.Server{HostID: "host"}),
		gh:    newFakeGH(),
		clock: &manualClock{now: t0},
		dir:   dir,
		home:  t.TempDir(),
		store: state.New(dir),
		log:   &syncBuffer{},
		cfg:   config.Default(),
	}
	tw.reopener = &fakeReopener{tw: tw}
	return tw
}

// hookedRex is the fake Rex with testWatcher.beforeClose run on each close.
type hookedRex struct {
	*rextest.Fake
	tw *testWatcher
}

func (h hookedRex) CloseWindow(ctx context.Context, sessionID, windowID string) error {
	if h.tw.beforeClose != nil {
		h.tw.beforeClose()
	}
	return h.Fake.CloseWindow(ctx, sessionID, windowID)
}

func (h hookedRex) DetachBlock(ctx context.Context, sessionID, blockID string) error {
	if h.tw.beforeClose != nil {
		h.tw.beforeClose()
	}
	return h.Fake.DetachBlock(ctx, sessionID, blockID)
}

// fakeReopener re-attaches a detached shelved agent, or resumes one whose
// block exited in a new tab carrying its label, with its entry unshelved.
type fakeReopener struct {
	tw *testWatcher
	mu sync.Mutex
	// failures is how many reopens fail before one succeeds.
	failures int
	asked    []string
	// blocks are the reopened tabs' blocks, by agent.
	blocks map[string]string
}

func (r *fakeReopener) Reopen(ctx context.Context, key string) error {
	r.mu.Lock()
	fail := r.failures > 0
	r.failures--
	r.mu.Unlock()
	if fail {
		return errors.New("rex refused")
	}
	st, err := r.tw.store.Read()
	if err != nil {
		return err
	}
	rec, launched := st.Records[key]
	block, err := r.attachOrStart(ctx, key, rec, launched)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.asked = append(r.asked, key)
	if r.blocks == nil {
		r.blocks = map[string]string{}
	}
	r.blocks[key] = block
	r.mu.Unlock()
	return r.tw.store.Update(func(st *state.State) error {
		st.EditEntry(key, func(e *triage.Entry) { e.Unshelve() })
		return nil
	})
}

func (r *fakeReopener) attachOrStart(ctx context.Context, key string, rec state.Record, launched bool) (string, error) {
	sessions, err := r.tw.rex.Sessions(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range sessions {
		view, err := r.tw.rex.View(ctx, s.ID)
		if err != nil {
			continue
		}
		for _, b := range view.Detached {
			if (launched && b.Label == rex.AgentLabel(key)) || (!launched && b.ID == key) {
				started, err := r.tw.rex.Attach(ctx, rex.AttachOptions{
					SessionID:   s.ID,
					BlockID:     b.ID,
					WindowLabel: rec.Label(),
				})
				if err != nil {
					return "", err
				}
				return started.BlockID, nil
			}
		}
	}
	session := rec.RexSession
	window, err := r.tw.rex.AddWindow(session, rec.Label())
	if err != nil {
		return "", err
	}
	return r.tw.rex.AddBlock(session, window, rex.AgentLabel(key))
}

// reopened returns the agents reopened so far, in order, and the block
// each was reopened in.
func (r *fakeReopener) reopened() ([]string, map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked), maps.Clone(r.blocks)
}

// start runs the watcher and waits for its first snapshot.
func (tw *testWatcher) start() {
	tw.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	tw.done = make(chan error, 1)
	opts := watcher.Options{
		Rex:      hookedRex{Fake: tw.rex, tw: tw},
		GH:       tw.gh,
		Git:      worktree.ExecGit{},
		Clock:    tw.clock,
		StateDir: tw.dir,
		Home:     tw.home,
		Config:   tw.cfg,
		Version:  "v-test",
		Log:      slog.New(slog.NewTextHandler(tw.log, nil)),
		Deleter:  tw.deleter,
		Reopener: tw.reopener,
		Releases: tw.releases,
		Asker:    tw.asker,
	}
	go func() { tw.done <- watcher.Run(ctx, opts) }()
	tw.t.Cleanup(func() {
		cancel()
		select {
		case err := <-tw.done:
			require.NoError(tw.t, err)
		case <-time.After(waitFor):
			tw.t.Error("the watcher did not stop")
		}
	})
	tw.waitSnapshot(func(snapshot.Snapshot) bool { return true })
}

func (tw *testWatcher) readSnapshot() (snapshot.Snapshot, time.Time, bool) {
	var snap snapshot.Snapshot
	writtenAt, err := tw.store.ReadSnapshot(&snap)
	return snap, writtenAt, err == nil
}

// waitSnapshot waits for a snapshot that satisfies ok, and returns it.
func (tw *testWatcher) waitSnapshot(ok func(snapshot.Snapshot) bool) snapshot.Snapshot {
	tw.t.Helper()
	var last snapshot.Snapshot
	require.Eventually(tw.t, func() bool {
		snap, _, read := tw.readSnapshot()
		last = snap
		return read && ok(snap)
	}, waitFor, time.Millisecond, "the snapshot never got there; the last one:\n%s\nlog:\n%s", describe(last), tw.log)
	return last
}

// waitRow waits for the row with key to satisfy ok, and returns it with
// the section it is in.
func (tw *testWatcher) waitRow(key string, ok func(snapshot.Row) bool) (snapshot.Row, string) {
	tw.t.Helper()
	var row snapshot.Row
	var section string
	tw.waitSnapshot(func(snap snapshot.Snapshot) bool {
		for _, sec := range snap.Sections {
			for _, r := range sec.Rows {
				if r.Key == key && ok(r) {
					row, section = r, string(sec.Name)
					return true
				}
			}
		}
		return false
	})
	return row, section
}

// waitSection waits for the row with key to be listed in section.
func (tw *testWatcher) waitSection(key, section string) snapshot.Row {
	tw.t.Helper()
	var row snapshot.Row
	tw.waitSnapshot(func(snap snapshot.Snapshot) bool {
		for _, sec := range snap.Sections {
			if string(sec.Name) != section {
				continue
			}
			for _, r := range sec.Rows {
				if r.Key == key {
					row = r
					return true
				}
			}
		}
		return false
	})
	return row
}

func (tw *testWatcher) waitLog(text string) {
	tw.t.Helper()
	require.Eventually(tw.t, func() bool { return strings.Contains(tw.log.String(), text) },
		waitFor, time.Millisecond, "the log never said %q:\n%s", text, tw.log)
}

func (tw *testWatcher) state() *state.State {
	tw.t.Helper()
	st, err := tw.store.Read()
	require.NoError(tw.t, err)
	return st
}

// edit changes state.json as a verb would.
func (tw *testWatcher) edit(change func(*state.State)) {
	tw.t.Helper()
	require.NoError(tw.t, tw.store.Update(func(st *state.State) error {
		change(st)
		return nil
	}))
}

func (tw *testWatcher) entry(key string, change func(e *triage.Entry)) {
	tw.t.Helper()
	tw.edit(func(st *state.State) {
		e := st.Entries[key]
		change(&e)
		st.Entries[key] = e
	})
}

// tab adds a window holding one block with label, and returns both ids.
func (tw *testWatcher) tab(session, label string) (window, block string) {
	tw.t.Helper()
	window, err := tw.rex.AddWindow(session, label)
	require.NoError(tw.t, err)
	block, err = tw.rex.AddBlock(session, window, label)
	require.NoError(tw.t, err)
	return window, block
}

func (tw *testWatcher) status(session, block string, record rex.StatusRecord) {
	tw.t.Helper()
	require.NoError(tw.t, tw.rex.SetStatus(session, block, record))
}

func describe(snap snapshot.Snapshot) string {
	var b strings.Builder
	for _, sec := range snap.Sections {
		for _, r := range sec.Rows {
			fmt.Fprintf(&b, "  %s: %s %q %s prs=%d closed=%v\n", sec.Name, r.Key, r.Label, r.Status, len(r.PullRequests), r.Closed)
		}
	}
	return b.String()
}

// newRepo makes a git repository on main with one commit, then checks out
// branch, as an agent in a fresh worktree would.
func newRepo(t *testing.T, branch string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "first"},
		{"checkout", "--quiet", "-b", branch},
	} {
		_, err := worktree.ExecGit{}.Run(t.Context(), dir, args...)
		require.NoError(t, err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolved
}

func fileInfo(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info
}

// heardApp is what the watcher logs once it knows which tab an app shows.
const heardApp = "heard which tab a Rex app shows"

// heartbeat moves the clock to the next heartbeat and waits for its
// snapshot, which comes after everything the watcher had heard by then.
func (tw *testWatcher) heartbeat() {
	tw.t.Helper()
	tw.clock.Advance(watcher.HeartbeatEvery)
	now := tw.clock.Now()
	require.Eventually(tw.t, func() bool {
		_, at, ok := tw.readSnapshot()
		return ok && !at.Before(now)
	}, waitFor, time.Millisecond, "no heartbeat at %s", now)
}
