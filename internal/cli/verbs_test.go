package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rex/rextest"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

var now = time.Date(2026, 11, 23, 10, 0, 0, 0, time.Local)

type fixture struct {
	inbox   *verbs.Inbox
	rex     *rextest.Fake
	store   *state.Store
	session string
	env     map[string]string
	path    *path
}

// path is a System whose PATH holds the programs it lists.
type path struct{ programs []string }

func (p *path) Run(context.Context, string, string, ...string) error { return nil }

func (p *path) Has(name string) bool { return slices.Contains(p.programs, name) }

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	fake := rextest.New(rex.Server{HostID: "host"})
	f := &fixture{
		rex:     fake,
		store:   state.New(t.TempDir()),
		session: fake.AddSession("work"),
		env:     map[string]string{},
		path:    &path{programs: []string{"fake"}},
	}
	cfg := config.Default()
	cfg.Harnesses = harness.Set{{
		Name:   "fake",
		App:    "fake",
		Start:  []string{"fake", "--session-id", "{session_id}", "--", "{prompt}"},
		Resume: []string{"fake", "--resume", "{session_id}"},
	}}
	f.inbox = &verbs.Inbox{
		Store:  f.store,
		Rex:    fake,
		Config: cfg,
		Git:    worktree.ExecGit{},
		Now:    func() time.Time { return now },
		Getenv: func(key string) string { return f.env[key] },
		System: f.path,
	}
	return f
}

func (f *fixture) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := cli.NewWithInbox(f.inbox)
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs(args)
	err := cmd.Execute()
	return strings.TrimSpace(out.String()), err
}

func (f *fixture) must(t *testing.T, args ...string) string {
	t.Helper()
	out, err := f.run(t, args...)
	require.NoError(t, err)
	return out
}

func (f *fixture) windows(t *testing.T) []rex.Window {
	t.Helper()
	view, err := f.rex.View(t.Context(), f.session)
	require.NoError(t, err)
	return view.Windows
}

func TestTheVerbsEndToEnd(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()

	out := f.must(t, "new", "--prompt", "fix the login", "--cwd", dir, "--session", "work")

	st, err := f.store.Read()
	require.NoError(t, err)
	require.Len(t, st.Records, 1)
	var id string
	for key := range st.Records {
		id = key
	}
	require.Equal(t, "started Fix the login ("+id+")", out)
	require.Len(t, f.windows(t), 1)
	require.Equal(t, "Fix the login", f.windows(t)[0].Label)
	require.Equal(t, rex.AgentLabel(id), f.windows(t)[0].Blocks[0].Label)

	require.Equal(t, "settled Fix the login", f.must(t, "settle", id))
	require.Empty(t, f.windows(t))

	require.Equal(t, "restored Fix the login", f.must(t, "restore", id))
	require.Len(t, f.windows(t), 1)
	require.Equal(t, []string{"fake", "--resume", st.Records[id].SessionID}, f.rex.Started()[1].Command)

	require.Equal(t, "snoozed Fix the login until Mon Nov 23 11:00", f.must(t, "snooze", id, "1h"))
	require.Equal(t, "woke Fix the login", f.must(t, "wake", id))
	require.Equal(t, "pinned Fix the login", f.must(t, "pin", id))
	require.Equal(t, "aliased "+id+" to login", f.must(t, "alias", id, "login"))
	require.Equal(t, "linked login to https://github.com/o/r/pull/4", f.must(t, "link", id, "o/r#4"))
	require.NoError(t, f.store.Update(func(st *state.State) error {
		st.PullRequests[id] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/4", Number: 4, State: state.PRStateOpen, Source: state.SourceLinked},
		}
		return nil
	}))
	require.Equal(t, "snoozed login until PR #4 changes", f.must(t, "snooze", id, "until-pr"))
	require.Equal(t, "woke login", f.must(t, "wake", id))
	require.Equal(t, "cleared the link of login", f.must(t, "link", id, ""))

	st, err = f.store.Read()
	require.NoError(t, err)
	e := st.Entries[id]
	require.False(t, e.Snoozed(now))
	require.True(t, e.Pinned())
	require.Equal(t, "login", e.Alias)

	require.Equal(t, "deleted login", f.must(t, "delete", id, "--yes"))
	require.Empty(t, f.windows(t))
	st, err = f.store.Read()
	require.NoError(t, err)
	require.Empty(t, st.Records)
	require.Empty(t, st.Entries)
}

func TestNewInAWorktree(t *testing.T) {
	f := newFixture(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git := worktree.ExecGit{}
	_, err = git.Run(t.Context(), repo, "init", "--quiet", "--initial-branch=main")
	require.NoError(t, err)
	_, err = git.Run(t.Context(), repo, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "first")
	require.NoError(t, err)

	f.must(t, "new", "--prompt", "hello", "--cwd", repo, "--session", "work")
	f.must(t, "new", "--prompt", "hello again", "--cwd", repo, "--session", "work", "--worktree=false")

	started := f.rex.Started()
	require.Equal(t, filepath.Join(repo, ".worktrees", "hello"), started[0].Dir)
	require.Equal(t, repo, started[1].Dir)
}

func TestTheVerbsFindTheAgentByBlock(t *testing.T) {
	f := newFixture(t)
	f.must(t, "new", "--prompt", "hi", "--cwd", t.TempDir(), "--session", "work")
	block := f.windows(t)[0].Blocks[0].ID
	id := strings.TrimPrefix(f.windows(t)[0].Blocks[0].Label, rex.AgentLabelPrefix)

	require.Equal(t, "pinned Hi", f.must(t, "pin", "--block", block))

	f.env["REX_SESSION"], f.env["REX_BLOCK"] = f.session, block
	require.Equal(t, "snoozed Hi until woken", f.must(t, "snooze", "until-woken"))
	require.Equal(t, "aliased "+id+" to me", f.must(t, "alias", "me"))
	require.Equal(t, "showing me", f.must(t, "open", id))
	require.Equal(t, "detached me", f.must(t, "detach"))
}

func TestOpen(t *testing.T) {
	f := newFixture(t)
	f.must(t, "new", "--prompt", "hi", "--cwd", t.TempDir(), "--session", "work")
	block := f.windows(t)[0].Blocks[0].ID
	id := strings.TrimPrefix(f.windows(t)[0].Blocks[0].Label, rex.AgentLabelPrefix)

	require.Equal(t, "showing Hi", f.must(t, "open", id))
	require.Equal(t, "showing Hi", f.must(t, "open", "--block", block))
	f.env["REX_SESSION"], f.env["REX_BLOCK"] = f.session, block
	require.Equal(t, "showing Hi", f.must(t, "open"))
	require.Equal(t, []string{block, block, block}, f.rex.Shown())

	f.must(t, "settle", id)
	require.Equal(t, "showing Hi", f.must(t, "open", id), "a settled agent is restored to be shown")
	require.Len(t, f.windows(t), 1)
	require.Len(t, f.rex.Shown(), 4)

	_, err := f.run(t, "open", "nope")
	require.ErrorContains(t, err, `no agent "nope"`)
}

func TestPullRequest(t *testing.T) {
	f := newFixture(t)
	f.must(t, "new", "--prompt", "hi", "--cwd", t.TempDir(), "--session", "work")
	block := f.windows(t)[0].Blocks[0].ID
	id := strings.TrimPrefix(f.windows(t)[0].Blocks[0].Label, rex.AgentLabelPrefix)

	_, err := f.run(t, "pr", id)
	require.ErrorContains(t, err, "Hi has no pull request")

	require.NoError(t, f.store.Update(func(st *state.State) error {
		st.PullRequests[id] = []state.PullRequest{
			{URL: "https://github.com/o/r/pull/4", Number: 4, Title: "Fix login", Source: state.SourceBranch},
		}
		return nil
	}))
	require.Equal(t, "https://github.com/o/r/pull/4\tFix login", f.must(t, "pr", "--block", block, "--list"))
	require.Equal(t, "opening https://github.com/o/r/pull/4", f.must(t, "pr", "--block", block))

	require.NoError(t, f.store.Update(func(st *state.State) error {
		st.PullRequests[id] = append(st.PullRequests[id], state.PullRequest{URL: "https://github.com/o/s/pull/5", Number: 5, Source: state.SourceCapture})
		return nil
	}))
	require.Equal(t, "https://github.com/o/r/pull/4\tFix login\nhttps://github.com/o/s/pull/5", f.must(t, "pr", id, "--list"))
	_, err = f.run(t, "pr", id)
	require.ErrorContains(t, err, "Hi has 2 pull requests")
	require.Equal(t, "opening https://github.com/o/s/pull/5", f.must(t, "pr", id, "--url", "https://github.com/o/s/pull/5"))
}

func TestNewStartsInThePanesSession(t *testing.T) {
	f := newFixture(t)
	f.env["REX_SESSION"], f.env["REX_BLOCK"] = f.session, "block:elsewhere"

	f.must(t, "new", "--prompt", "hi", "--cwd", t.TempDir())

	require.Equal(t, f.session, f.rex.Started()[0].SessionID)
}

func TestNewFindsThePanesSessionFromItsBlock(t *testing.T) {
	f := newFixture(t)
	window, err := f.rex.AddWindow(f.session, "shell")
	require.NoError(t, err)
	pane, err := f.rex.AddBlock(f.session, window, "")
	require.NoError(t, err)
	f.env["REX_BLOCK"] = pane

	f.must(t, "new", "--prompt", "hi", "--cwd", t.TempDir())

	require.Equal(t, f.session, f.rex.Started()[0].SessionID)
}

func TestAdoptInPlaceAndExternal(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()

	win, err := f.rex.AddWindow(f.session, "")
	require.NoError(t, err)
	block, err := f.rex.AddBlock(f.session, win, "")
	require.NoError(t, err)
	require.NoError(t, f.rex.SetStatus(f.session, block, rex.StatusRecord{App: "fake", State: "idle"}))
	require.NoError(t, f.rex.SetProcess(f.session, block, rex.Process{PID: 42, Name: "fake", Dir: dir}))

	f.env["REX_BLOCK"] = block
	out := f.must(t, "adopt", "--name", "Adopted agent", "--session-id", "sess-1")

	st, err := f.store.Read()
	require.NoError(t, err)
	require.Len(t, st.Records, 1)
	var id string
	for k := range st.Records {
		id = k
	}
	require.Equal(t, "adopted Adopted agent ("+id+")", out)
	require.Equal(t, rex.AgentLabel(id), f.windows(t)[0].Blocks[0].Label)

	// Once adopted, the agent settles and restores through the normal verbs.
	require.Equal(t, "settled Adopted agent", f.must(t, "settle", id))
	require.Equal(t, "restored Adopted agent", f.must(t, "restore", id))
	require.Equal(t, []string{"fake", "--resume", "sess-1"}, f.rex.Started()[0].Command)

	// External resume from a non-agent Rex pane opens in that pane's session.
	shellWin, err := f.rex.AddWindow(f.session, "shell")
	require.NoError(t, err)
	shellPane, err := f.rex.AddBlock(f.session, shellWin, "")
	require.NoError(t, err)
	f.env["REX_BLOCK"] = shellPane

	extOut := f.must(t, "adopt", "--resume", "--harness", "fake", "--session-id", "sess-2", "--cwd", dir, "--name", "From outside")
	require.Contains(t, extOut, "adopted From outside (")
	require.Equal(t, f.session, f.rex.Started()[1].SessionID)
	require.Equal(t, []string{"fake", "--resume", "sess-2"}, f.rex.Started()[1].Command)

	// Positional BLOCK argument promotes that block directly.
	posWin, err := f.rex.AddWindow(f.session, "")
	require.NoError(t, err)
	posBlock, err := f.rex.AddBlock(f.session, posWin, "")
	require.NoError(t, err)
	require.NoError(t, f.rex.SetStatus(f.session, posBlock, rex.StatusRecord{App: "fake", State: "idle"}))
	require.NoError(t, f.rex.SetProcess(f.session, posBlock, rex.Process{PID: 43, Name: "fake", Dir: dir}))

	posOut := f.must(t, "adopt", posBlock, "--name", "Positional")
	require.Contains(t, posOut, "adopted Positional (")
}

func TestTheVerbsFail(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "new without a prompt", args: []string{"new"}, want: "new needs --prompt"},
		{name: "adopt outside Rex with no flags", args: []string{"adopt"}, want: "no agent given"},
		{name: "adopt with both arg and --block", args: []string{"adopt", "block:1", "--block", "block:2"}, want: "cannot give both a block argument and --block"},
		{name: "adopt with --block and --resume", args: []string{"adopt", "--block", "block:1", "--resume"}, want: "cannot use --block with --resume"},
		{name: "a block that is not an agent", args: []string{"settle", "--block", "block:nope"}, want: "block block:nope is not an agent"},
		{name: "an unknown agent", args: []string{"wake", "nope"}, want: `no agent "nope"`},
		{name: "no agent outside Rex", args: []string{"pin"}, want: "no agent given"},
		{name: "a snooze it can't read", args: []string{"snooze", "nope", "someday"}, want: `can't read "someday"`},
		{name: "delete off a terminal", args: []string{"delete", "nope"}, want: "pass --yes"},
		{name: "too many arguments", args: []string{"alias", "a", "b", "c"}, want: "accepts between 1 and 2 arg(s)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			out, err := f.run(t, c.args...)
			require.ErrorContains(t, err, c.want)
			require.Empty(t, out)
		})
	}
}
