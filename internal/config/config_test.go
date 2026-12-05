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
	require.False(t, cfg.FoldWorking)
	require.False(t, cfg.Reap)
	require.Equal(t, config.Worktree{
		Default: true,
		Path:    "{repo}/.worktrees/{name}",
		Branch:  "{name}",
		Base:    "fresh",
	}, cfg.Worktree)
	require.Equal(t, config.PreReview{MaxRounds: 2}, cfg.PreReview)
	require.Equal(t, []string{"claude", "codex", "agy", "cursor"}, names(cfg.Harnesses))
}

func TestLoadOverrides(t *testing.T) {
	path := write(t, `
sort = "activity"
fold_working = true
reap = true

[worktree]
default = false
path = "~/worktrees/{name}"
base = "head"

[pre_review]
harness = "codex"
model = "gpt-6-luna"
effort = "high"
auto = true
max_rounds = 3
hold = true
`)

	cfg, err := config.Load(path)

	require.NoError(t, err)
	require.Equal(t, "activity", cfg.Sort)
	require.True(t, cfg.FoldWorking)
	require.True(t, cfg.Reap)
	require.Equal(t, config.Worktree{
		Default: false,
		Path:    "~/worktrees/{name}",
		Branch:  "{name}",
		Base:    "head",
	}, cfg.Worktree)
	require.Equal(t, config.PreReview{
		Harness: "codex", Model: "gpt-6-luna", Effort: "high", Auto: true, MaxRounds: 3, Hold: true,
	}, cfg.PreReview)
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
	aider, ok := cfg.Harnesses.Named("aider")
	require.True(t, ok)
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
		{name: "bad base", toml: "[worktree]\nbase = \"main\"", want: `worktree.base: "main" is not one of`},
		{name: "wrong type", toml: `reap = "yes"`, want: "reap"},
		{name: "bad path placeholder", toml: "[worktree]\npath = \"{root}/{name}\"", want: "worktree.path: unknown placeholder {root}"},
		{name: "empty branch", toml: "[worktree]\nbranch = \"\"", want: "worktree.branch: is empty"},
		{name: "bad harness placeholder", toml: "[harnesses.x]\napp = \"x\"\nstart = [\"x\", \"{sesion_id}\"]\nresume = [\"x\"]", want: "harnesses.x.start: unknown placeholder {sesion_id}"},
		{name: "harness without app", toml: "[harnesses.x]\nstart = [\"x\"]\nresume = [\"x\"]", want: "harnesses.x.app: is empty"},
		{name: "unknown pre-review harness", toml: "[pre_review]\nharness = \"gemini\"", want: `pre_review.harness: no harness "gemini"`},
		{name: "no pre-review rounds", toml: "[pre_review]\nmax_rounds = 0", want: "pre_review.max_rounds: 0 is less than 1"},
		{name: "review permissions the harness does not list", toml: "[harnesses.x]\napp = \"x\"\nstart = [\"x\"]\nresume = [\"x\"]\nreview_permissions = \"plan\"\n[harnesses.x.choices]\npermissions = [\"default\", \"ask\"]", want: `harnesses.x.review_permissions: "plan" is not one of`},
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
