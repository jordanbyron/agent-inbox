package cli_test

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

func TestFlagsPrefillTheForm(t *testing.T) {
	f := newFixture(t)
	f.inbox.Config.Harnesses = harness.Builtins()
	f.path.programs = []string{"claude", "codex", "agy", "cursor-agent"}
	other := f.rex.AddSession("other")
	dir := t.TempDir()

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{
		Harness: "codex", Model: "gpt-5.6-terra", Permissions: "danger-full-access",
		Dir: dir, Session: "other", Worktree: false,
	}, io.Discard)

	require.NoError(t, err)
	require.Equal(t, []newagent.Session{{ID: f.session, Label: "work"}, {ID: other, Label: "other"}}, opts.Sessions)
	require.Equal(t, other, opts.CurrentSession, "a session given by label starts chosen")
	require.Equal(t, dir, opts.Dir)
	require.False(t, opts.WorktreeDefault)
	require.Equal(t, filepath.Join(f.store.Dir(), "images"), opts.ImageDir)
	codex := opts.Harnesses[0]
	require.Equal(t, "codex", codex.Name, "the harness given comes first, where the form starts")
	require.Equal(t, "gpt-5.6-terra", codex.Choices.Model[0])
	require.Equal(t, "default", codex.Choices.Effort[0])
	require.Equal(t, "danger-full-access", codex.Choices.Permissions[0])
	require.Equal(t, "default", harness.Builtins()[1].Choices.Model[0], "the built-ins are left as they were")
	require.Len(t, opts.Harnesses, len(harness.Builtins()))
}

func TestTheFormOffersTheHarnessesInstalled(t *testing.T) {
	cases := []struct {
		name      string
		installed []string
		harness   string
		want      []string
	}{
		{name: "only those on PATH are offered", installed: []string{"agy", "cursor-agent"}, want: []string{"agy", "cursor"}},
		{name: "one named on the command line stays", installed: []string{"agy"}, harness: "claude", want: []string{"claude", "agy"}},
		{name: "with none installed all are offered", want: []string{"claude", "codex", "agy", "cursor"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.inbox.Config.Harnesses = harness.Builtins()
			f.path.programs = c.installed

			opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: ".", Harness: c.harness}, io.Discard)

			require.NoError(t, err)
			var names []string
			for _, r := range opts.Harnesses {
				names = append(names, r.Name)
			}
			require.Equal(t, c.want, names)
		})
	}
}

func TestTheFormStartsInThePanesSession(t *testing.T) {
	f := newFixture(t)

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: ".", Session: f.session}, io.Discard)

	require.NoError(t, err)
	require.Equal(t, f.session, opts.CurrentSession)
	require.Equal(t, "fake", opts.Harnesses[0].Name)
}

func TestTheFormStartsInTheLastDirectoryChosen(t *testing.T) {
	cwd, err := os.Getwd()
	require.NoError(t, err)
	last, given := t.TempDir(), t.TempDir()
	cases := []struct {
		name     string
		remember string
		dir      string
		want     string
	}{
		{"the current directory before any is chosen", "", "", cwd},
		{"the last directory chosen", last, "", last},
		{"the current directory once the last is gone", filepath.Join(last, "gone"), "", cwd},
		{"the directory given over the last chosen", last, given, given},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.remember != "" {
				require.NoError(t, cli.Remember(f.inbox, newagent.Result{Dir: tc.remember}))
			}

			opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: tc.dir}, io.Discard)

			require.NoError(t, err)
			require.Equal(t, tc.want, opts.Dir)
		})
	}
}

func TestTheFormsChoicesAreWhatStarts(t *testing.T) {
	result := newagent.Result{
		Prompt: "fix it", Harness: "codex", Dir: "/r/app", Session: "session:1",
		Model: "gpt-6-luna", Effort: "high", Permissions: "danger-full-access", Worktree: true,
	}

	req := cli.FromForm(result, verbs.StartRequest{Name: "from-flag", Show: true, Harness: "claude"})

	require.Equal(t, verbs.StartRequest{
		Prompt: "fix it", Harness: "codex", Name: "from-flag", Dir: "/r/app", Session: "session:1",
		Model: "gpt-6-luna", Effort: "high", Permissions: "danger-full-access", Worktree: true, Show: true,
	}, req)

	result.Name, result.ShowTab = "typed", true
	req = cli.FromForm(result, verbs.StartRequest{})
	require.Equal(t, "typed", req.Name)
	require.True(t, req.Show)
}

func TestPanesInRexKeepTheListsConfigAndState(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/scratch/config")
	t.Setenv("XDG_STATE_HOME", "/scratch/state")
	env := []string{"env", "XDG_CONFIG_HOME=/scratch/config", "XDG_STATE_HOME=/scratch/state"}

	require.Equal(t, slices.Concat(env, []string{"/bin/agent-inbox", "new"}), cli.InRexEnv("/bin/agent-inbox", "new"))
	require.Equal(t, slices.Concat(env, []string{"/bin/agent-inbox"}), cli.InRexEnv("/bin/agent-inbox"))
}

func TestPanesInRexRunTheBinaryAloneWithoutTheVariables(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	require.NoError(t, os.Unsetenv("XDG_CONFIG_HOME"))
	require.NoError(t, os.Unsetenv("XDG_STATE_HOME"))

	require.Equal(t, []string{"/bin/agent-inbox"}, cli.InRexEnv("/bin/agent-inbox"))
}

func TestTheFormOffersToTrustTheRepositoryRootInAgy(t *testing.T) {
	f := newFixture(t)
	f.inbox.Home = t.TempDir()
	f.inbox.Config.Harnesses = harness.Builtins()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	_, err = worktree.ExecGit{}.Run(t.Context(), repo, "init", "--quiet")
	require.NoError(t, err)
	sub := filepath.Join(repo, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))
	agy, _ := f.inbox.Config.Harnesses.Named("agy")
	claude, _ := f.inbox.Config.Harnesses.Named("claude")

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: sub}, io.Discard)
	require.NoError(t, err)

	require.Equal(t, repo, opts.UntrustedRoot(agy, sub))
	require.Empty(t, opts.UntrustedRoot(claude, sub), "only agy keeps folder trust")
	require.Empty(t, opts.UntrustedRoot(agy, t.TempDir()), "outside a repository there is no root")

	require.NoError(t, cli.TrustRoot(f.inbox, newagent.Result{Harness: "agy", TrustRoot: repo}))

	require.Empty(t, opts.UntrustedRoot(agy, sub), "a trusted root is not asked about again")
}

func TestTheFormStartsOnTheLastHarnessAndPicks(t *testing.T) {
	cases := []struct {
		name            string
		last            newagent.Result
		flags           verbs.StartRequest
		wantHarness     string
		wantModel       string
		wantPermissions string
	}{
		{
			name:        "the harness and its picks",
			last:        newagent.Result{Harness: "codex", Model: "gpt-6-luna", Effort: "high", Permissions: "read-only"},
			wantHarness: "codex", wantModel: "gpt-6-luna", wantPermissions: "read-only",
		},
		{
			name:        "but never a permission mode that bypasses asking",
			last:        newagent.Result{Harness: "claude", Model: "opus", Permissions: "bypassPermissions"},
			wantHarness: "claude", wantModel: "opus", wantPermissions: "default",
		},
		{
			name:        "and none of it for another harness named on the command line",
			last:        newagent.Result{Harness: "claude", Model: "opus", Permissions: "plan"},
			flags:       verbs.StartRequest{Harness: "codex"},
			wantHarness: "codex", wantModel: "default", wantPermissions: "default",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.inbox.Config.Harnesses = harness.Builtins()
			tc.last.Dir = t.TempDir()
			require.NoError(t, cli.Remember(f.inbox, tc.last))

			opts, err := cli.FormOptions(t.Context(), f.inbox, tc.flags, io.Discard)

			require.NoError(t, err)
			chosen := opts.Harnesses[0]
			require.Equal(t, tc.wantHarness, chosen.Name)
			require.Equal(t, tc.wantModel, chosen.Choices.Model[0])
			require.Equal(t, tc.wantPermissions, chosen.Choices.Permissions[0])
		})
	}
}

func TestTheFormOffersTheRunnersStartedBefore(t *testing.T) {
	f := newFixture(t)
	f.inbox.Config.Harnesses = harness.Builtins()
	f.path.programs = []string{"claude", "codex", "cursor-agent"}

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: "."}, io.Discard)
	require.NoError(t, err)
	seeds := []newagent.Runner{
		{Harness: "claude", Model: "default", Effort: "default"},
		{Harness: "codex", Model: "default", Effort: "default"},
		{Harness: "cursor", Model: "default"},
	}
	require.Equal(t, seeds, opts.Runners, "each harness installed starts at its default")

	for _, r := range []newagent.Result{
		{Harness: "codex", Model: "gpt-6-luna", Effort: "high", Permissions: "danger-full-access"},
		{Harness: "claude", Model: "opus", Effort: "max", Permissions: "bypassPermissions"},
		{Harness: "codex", Model: "gpt-6-luna", Effort: "high"},
	} {
		r.Dir = t.TempDir()
		require.NoError(t, cli.Remember(f.inbox, r))
	}

	opts, err = cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: "."}, io.Discard)
	require.NoError(t, err)
	require.Equal(t, append([]newagent.Runner{
		{Harness: "codex", Model: "gpt-6-luna", Effort: "high"},
		{Harness: "claude", Model: "opus", Effort: "max"},
	}, seeds...), opts.Runners, "most recent first, each once, then the defaults")
	require.Equal(t, "default", opts.Harnesses[0].Choices.Permissions[0], "a mode that bypasses asking is never kept")
}

type fakeFiles map[string]string

func (f fakeFiles) ReadFile(path string, limit int64) ([]byte, error) {
	body, ok := f[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(body[:min(int64(len(body)), limit)]), nil
}

func (f fakeFiles) Glob(pattern string) ([]string, error) {
	var out []string
	for path := range f {
		if ok, _ := filepath.Match(pattern, path); ok {
			out = append(out, path)
		}
	}
	return out, nil
}

func TestTheFormNamesWhatTheHarnessStartsOn(t *testing.T) {
	f := newFixture(t)
	f.inbox.Config.Harnesses = harness.Builtins()
	f.inbox.Home = "/home"
	f.inbox.Files = fakeFiles{
		"/home/.claude/settings.json":            `{"model":"opus","modelSettings":{"claude-opus-5-5":{"effortLevel":"medium"}}}`,
		"/home/.claude/projects/-src/new.jsonl":  `{"type":"assistant","message":{"model":"claude-opus-5-5"}}` + "\n",
		"/home/.claude/projects/-src/old.jsonl":  `{"type":"assistant","message":{"model":"claude-opus-5"}}` + "\n",
		"/home/.claude/projects/-src/dflt.jsonl": `{"type":"assistant","message":{"model":"claude-haiku-5-5"}}` + "\n",
		"/home/.codex/config.toml":               `model = "gpt-6-luna"`,
		"/home/.cursor/cli-config.json":          `{"selectedModel":{"modelId":"gemini-4-neon","parameters":[{"id":"reasoning_effort","value":"high"}]}}`,
	}
	require.NoError(t, f.store.Update(func(st *state.State) error {
		st.Records["a1"] = state.Record{Harness: "claude", Model: "opus", SessionID: "old", Began: unixtime.At(now.Add(-time.Hour))}
		st.Records["a2"] = state.Record{Harness: "claude", Model: "opus", SessionID: "new", Began: unixtime.At(now)}
		st.Records["a3"] = state.Record{Harness: "claude", Model: "default", SessionID: "dflt", Began: unixtime.At(now)}
		return nil
	}))

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: "."}, io.Discard)

	require.NoError(t, err)
	claude, _ := opts.Harnesses.Named("claude")
	require.Equal(t, harness.Default{Model: "opus", Effort: "medium", ModelIDs: map[string]string{"opus": "claude-opus-5-5"}}, opts.Defaults(claude, "/src"))
	codex, _ := opts.Harnesses.Named("codex")
	require.Equal(t, harness.Default{Model: "gpt-6-luna"}, opts.Defaults(codex, "/src"))
	cursor, _ := opts.Harnesses.Named("cursor")
	require.Equal(t, harness.Default{Model: "gemini-4-neon", Effort: "high"}, opts.Defaults(cursor, "/src"))
}

func TestTheFormRanksByHowOftenAndLatelyEachWasPicked(t *testing.T) {
	f := newFixture(t)
	f.inbox.Config.Harnesses = harness.Builtins()
	app, web := t.TempDir(), t.TempDir()
	for _, r := range []newagent.Result{
		{Dir: app, Harness: "claude", Model: "opus", Effort: "high"},
		{Dir: web, Harness: "claude", Model: "opus", Effort: "high"},
		{Dir: app, Harness: "codex", Model: "default", Effort: "default"},
	} {
		require.NoError(t, cli.Remember(f.inbox, r))
	}

	opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: "."}, io.Discard)

	require.NoError(t, err)
	require.Equal(t, 2, opts.DirUses[app].Uses)
	require.Equal(t, 1, opts.DirUses[web].Uses)
	require.Equal(t, now, opts.DirUses[app].Last)
	require.Equal(t, 2, opts.RunnerUses[newagent.Runner{Harness: "claude", Model: "opus", Effort: "high"}].Uses)
	require.Equal(t, 1, opts.RunnerUses[newagent.Runner{Harness: "codex", Model: "default", Effort: "default"}].Uses)
}

func TestFormResolvesAliasesInTheSelectedDirectory(t *testing.T) {
	for _, tc := range []struct {
		name       string
		unreadable bool
	}{
		{"older transcript", false},
		{"unreadable state", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.inbox.Config.Harnesses = harness.Builtins()
			f.inbox.Home = "/home"
			f.inbox.Files = fakeFiles{
				"/home/.claude/settings.json":                 `{"model":"opus","modelSettings":{"claude-opus-5-5":{"effortLevel":"medium"},"claude-opus-5-6":{"effortLevel":"high"}}}`,
				"/home/.claude/cache/model-catalog/a-cc.json": `{"fetchedAt":10,"catalog":{"config":{"provider_alias_targets":{"opus":{"default":"claude-opus-5-6"}}}}}`,
				"/home/.claude/projects/-src/old.jsonl":       `{"type":"assistant","message":{"model":"claude-opus-5-5"}}`,
				"/pinned/.claude/settings.json":               `{"env":{"ANTHROPIC_DEFAULT_OPUS_MODEL":"claude-opus-5-5"}}`,
			}
			if tc.unreadable {
				require.NoError(t, os.WriteFile(filepath.Join(f.store.Dir(), "state.json"), []byte("{"), 0o600))
			} else {
				require.NoError(t, f.store.Update(func(st *state.State) error {
					st.Records["a"] = state.Record{Harness: "claude", Model: "opus", SessionID: "old", Began: unixtime.At(now)}
					return nil
				}))
			}
			opts, err := cli.FormOptions(t.Context(), f.inbox, verbs.StartRequest{Dir: "."}, io.Discard)
			require.NoError(t, err)
			claude, ok := opts.Harnesses.Named("claude")
			require.True(t, ok)
			latest := harness.Default{Model: "opus", Effort: "high", ModelIDs: map[string]string{"opus": "claude-opus-5-6"}}
			require.Equal(t, latest, opts.Defaults(claude, "/src"))
			require.Equal(t, harness.Default{Model: "opus", Effort: "medium", ModelIDs: map[string]string{"opus": "claude-opus-5-5"}}, opts.Defaults(claude, "/pinned"))
			require.Equal(t, latest, opts.Defaults(claude, "/src"))
		})
	}
}
