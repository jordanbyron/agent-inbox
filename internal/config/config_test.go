package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cases := []struct {
		name string
		xdg  string
		want string
	}{
		{name: "under XDG_CONFIG_HOME", xdg: "/xdg", want: "/xdg/agent-inbox/config.toml"},
		{name: "under ~/.config without it", xdg: "", want: filepath.Join(home, ".config", "agent-inbox", "config.toml")},
		{name: "under ~/.config when it is relative", xdg: "conf", want: filepath.Join(home, ".config", "agent-inbox", "config.toml")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", c.xdg)

			path, err := config.Path()

			require.NoError(t, err)
			require.Equal(t, c.want, path)
		})
	}
}

func TestLoadMissingFileIsTheDefaults(t *testing.T) {
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.toml"))

	require.NoError(t, err)
	require.Equal(t, "default", cfg.Sort)
	require.Equal(t, "step", cfg.GroupBy)
	require.False(t, cfg.FoldWorking)
	require.False(t, cfg.Reap)
	require.True(t, cfg.RexActions)
	require.Equal(t, config.Worktree{
		Default: true,
		Path:    "{repo}/.worktrees/{name}",
		Branch:  "{name}",
		Base:    "fresh",
	}, cfg.Worktree)
	require.Equal(t, []string{"claude", "codex", "agy", "cursor"}, names(cfg.Harnesses))
}

func TestLoadOverrides(t *testing.T) {
	path := write(t, `
sort = "activity"
group_by = "repo"
fold_working = true
reap = true
rex_actions = false

[worktree]
default = false
path = "~/worktrees/{name}"
base = "head"
`)

	cfg, err := config.Load(path)

	require.NoError(t, err)
	require.Equal(t, "activity", cfg.Sort)
	require.Equal(t, "repo", cfg.GroupBy)
	require.True(t, cfg.FoldWorking)
	require.True(t, cfg.Reap)
	require.False(t, cfg.RexActions)
	require.Equal(t, config.Worktree{
		Default: false,
		Path:    "~/worktrees/{name}",
		Branch:  "{name}",
		Base:    "head",
	}, cfg.Worktree)
}

func TestLoadHarnesses(t *testing.T) {
	path := write(t, `
[harnesses.codex]
app = "codex"
start = ["codex", "{prompt}"]
resume = ["codex", "resume", "{session_id}"]

[harnesses.aider]
app = "aider"
start = ["aider", "--model", "{model}"]
resume = ["aider", "--restore-chat-history"]
mention = "/add {path}"
commands = ["~/.aider/commands"]
default_model = "sonnet"
default_effort = "high"
worktree = false

[harnesses.aider.choices]
model = ["default", "sonnet"]
permissions = ["default", "yolo"]

[harnesses.aider.permission_args]
yolo = ["--yes-always", "--no-git"]
`)

	cfg, err := config.Load(path)

	require.NoError(t, err)
	require.Equal(t, []string{"claude", "codex", "agy", "cursor", "aider"}, names(cfg.Harnesses))
	codex, ok := cfg.Harnesses.Named("codex")
	require.True(t, ok)
	require.Equal(t, []string{"codex", "{prompt}"}, codex.Start)
	require.Nil(t, codex.Sessions)
	require.Nil(t, codex.Defaults, "a replaced built-in no longer reads Codex's settings")
	require.Nil(t, codex.ResumeLatest)
	require.Nil(t, codex.PermissionArgs, "a replaced built-in keeps none of its own")
	require.True(t, codex.TakesWorktree(), "a harness that doesn't say takes a worktree")
	aider, ok := cfg.Harnesses.Named("aider")
	require.True(t, ok)
	require.False(t, aider.TakesWorktree())
	no := false
	require.Equal(t, harness.Harness{
		Name:           "aider",
		App:            "aider",
		Start:          []string{"aider", "--model", "{model}"},
		Resume:         []string{"aider", "--restore-chat-history"},
		Mention:        "/add {path}",
		Commands:       []string{"~/.aider/commands"},
		DefaultModel:   "sonnet",
		DefaultEffort:  "high",
		Choices:        harness.Choices{Model: []string{"default", "sonnet"}, Permissions: []string{"default", "yolo"}},
		PermissionArgs: map[string][]string{"yolo": {"--yes-always", "--no-git"}},
		Worktree:       &no,
	}, aider)
}

func TestLoadErrors(t *testing.T) {
	cases := []struct {
		name string
		toml string
		want string
	}{
		{name: "unknown key", toml: `color = true`, want: "unknown key color"},
		{name: "unknown worktree key", toml: "[worktree]\nroot = \"x\"", want: "unknown key worktree.root"},
		{name: "unknown harness key", toml: "[harnesses.x]\napp = \"x\"\nstart = [\"x\"]\nresume = [\"x\"]\nbegin = []", want: "unknown key harnesses.x.begin"},
		{name: "bad sort", toml: `sort = "newest"`, want: `sort: "newest" is not one of`},
		{name: "bad group_by", toml: `group_by = "branch"`, want: `group_by: "branch" is not one of`},
		{name: "bad base", toml: "[worktree]\nbase = \"main\"", want: `worktree.base: "main" is not one of`},
		{name: "wrong type", toml: `reap = "yes"`, want: "reap"},
		{name: "bad path placeholder", toml: "[worktree]\npath = \"{root}/{name}\"", want: "worktree.path: unknown placeholder {root}"},
		{name: "empty branch", toml: "[worktree]\nbranch = \"\"", want: "worktree.branch: is empty"},
		{name: "bad harness placeholder", toml: "[harnesses.x]\napp = \"x\"\nstart = [\"x\", \"{sesion_id}\"]\nresume = [\"x\"]", want: "harnesses.x.start: unknown placeholder {sesion_id}"},
		{name: "harness without app", toml: "[harnesses.x]\nstart = [\"x\"]\nresume = [\"x\"]", want: "harnesses.x.app: is empty"},
		{name: "not TOML", toml: `sort = `, want: "toml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := write(t, c.toml)

			_, err := config.Load(path)

			require.ErrorContains(t, err, path)
			require.ErrorContains(t, err, c.want)
		})
	}
}

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func names(set harness.Set) []string {
	var out []string
	for _, r := range set {
		out = append(out, r.Name)
	}
	return out
}
