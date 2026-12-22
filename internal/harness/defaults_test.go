package harness_test

import (
	"io/fs"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

type files map[string]string

func (f files) ReadFile(path string, limit int64) ([]byte, error) {
	body, ok := f[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(body[:min(int64(len(body)), limit)]), nil
}

func (f files) Glob(pattern string) ([]string, error) {
	var out []string
	for path := range f {
		if ok, _ := filepath.Match(pattern, path); ok {
			out = append(out, path)
		}
	}
	return out, nil
}

func where(f files, env map[string]string) harness.Where {
	return harness.Where{Files: f, Getenv: func(k string) string { return env[k] }, Home: "/home", Dir: "/src/app"}
}

func claude(t *testing.T) harness.Harness {
	t.Helper()
	r, ok := harness.Builtins().Named("claude")
	require.True(t, ok)
	return r
}

func TestClaudeDefaults(t *testing.T) {
	ids := map[string]string{"opus": "claude-opus-5-5", "sonnet": "claude-sonnet-5-5"}
	user := "/home/.claude/settings.json"
	project := "/src/app/.claude/settings.json"
	local := "/src/app/.claude/settings.local.json"
	managed := "/etc/claude-code/managed-settings.json"
	cases := []struct {
		name  string
		files files
		env   map[string]string
		want  harness.Default
	}{
		{"nothing set tells nothing", files{}, nil, harness.Default{}},
		{
			"the user's model, and its saved effort keyed by the id the alias ran as",
			files{user: `{"model":"opus","modelSettings":{"claude-opus-5-5":{"effortLevel":"medium"},"claude-opus-5":{"effortLevel":"low"}}}`},
			nil,
			harness.Default{Model: "opus", Effort: "medium"},
		},
		{
			"an alias whose id isn't known has no saved effort",
			files{user: `{"model":"haiku","modelSettings":{"claude-haiku-5-5":{"effortLevel":"low"}}}`},
			nil,
			harness.Default{Model: "haiku"},
		},
		{
			"a full id finds its saved effort without its date or [1m]",
			files{user: `{"model":"claude-opus-5-5-20261001[1m]","modelSettings":{"claude-opus-5-5":{"effortLevel":"xhigh"}}}`},
			nil,
			harness.Default{Model: "claude-opus-5-5-20261001[1m]", Effort: "xhigh"},
		},
		{
			"the project's file over the user's, and the local file over both",
			files{user: `{"model":"opus"}`, project: `{"model":"sonnet","effortLevel":"low"}`, local: `{"effortLevel":"high"}`},
			nil,
			harness.Default{Model: "sonnet", Effort: "high"},
		},
		{
			"managed settings over every file",
			files{user: `{"model":"opus"}`, local: `{"model":"sonnet"}`, managed: `{"model":"haiku"}`},
			nil,
			harness.Default{Model: "haiku"},
		},
		{
			"ANTHROPIC_MODEL over the files, and CLAUDE_CODE_EFFORT_LEVEL over saved effort",
			files{user: `{"model":"opus","modelSettings":{"claude-opus-5-5":{"effortLevel":"medium"}}}`},
			map[string]string{"ANTHROPIC_MODEL": "sonnet", "CLAUDE_CODE_EFFORT_LEVEL": "max"},
			harness.Default{Model: "sonnet", Effort: "max"},
		},
		{
			"a settings file's env block counts as the environment",
			files{user: `{"model":"opus"}`, project: `{"env":{"ANTHROPIC_MODEL":"sonnet"}}`},
			nil,
			harness.Default{Model: "sonnet"},
		},
		{
			"ANTHROPIC_DEFAULT_MODEL only when no file names a model",
			files{},
			map[string]string{"ANTHROPIC_DEFAULT_MODEL": "sonnet"},
			harness.Default{Model: "sonnet"},
		},
		{
			"a top-level effort in the user file may not apply, so it tells nothing",
			files{user: `{"model":"opus","effortLevel":"high"}`},
			nil,
			harness.Default{Model: "opus"},
		},
		{
			"a model's own saved effort over the file's top-level one",
			files{project: `{"model":"opus","effortLevel":"low","modelSettings":{"claude-opus-5-5":{"effortLevel":"high"}}}`},
			nil,
			harness.Default{Model: "opus", Effort: "high"},
		},
		{
			"CLAUDE_CONFIG_DIR moves the user file",
			files{"/cfg/settings.json": `{"model":"sonnet"}`, user: `{"model":"opus"}`},
			map[string]string{"CLAUDE_CONFIG_DIR": "/cfg"},
			harness.Default{Model: "sonnet"},
		},
		{
			"managed drop-in files merge in an order not guessed at",
			files{user: `{"model":"opus"}`, "/etc/claude-code/managed-settings.d/10-model.json": `{"model":"haiku"}`},
			nil,
			harness.Default{},
		},
		{"a broken file is passed over", files{user: `{"model":`, project: `{"model":"sonnet"}`}, nil, harness.Default{Model: "sonnet"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := claude(t).DefaultIn(where(tc.files, tc.env), ids)
			require.Equal(t, tc.want.Model, got.Model)
			require.Equal(t, tc.want.Effort, got.Effort)
		})
	}
}

func TestTheConfigFillsInWhatSettingsLeaveUnsaid(t *testing.T) {
	r := claude(t)
	r.DefaultModel, r.DefaultEffort = "fable", "high"
	got := r.DefaultIn(where(files{"/home/.claude/settings.json": `{"model":"opus"}`}, nil), nil)
	require.Equal(t, harness.Default{Model: "opus", Effort: "high"}, got, "the settings are what the harness runs on")

	custom := harness.Harness{Name: "mine", DefaultModel: "big", DefaultEffort: "low"}
	require.Equal(t, harness.Default{Model: "big", Effort: "low"}, custom.DefaultIn(where(files{}, nil), nil))
}

func TestCodexDefaults(t *testing.T) {
	codex, ok := harness.Builtins().Named("codex")
	require.True(t, ok)
	user := "/home/.codex/config.toml"
	cases := []struct {
		name  string
		files files
		env   map[string]string
		want  harness.Default
	}{
		{"nothing set tells nothing", files{}, nil, harness.Default{}},
		{
			"the user's config",
			files{user: "model = \"gpt-6-luna\"\nmodel_reasoning_effort = \"medium\"\n[projects.\"/src\"]\ntrust_level = \"trusted\"\n"},
			nil,
			harness.Default{Model: "gpt-6-luna", Effort: "medium"},
		},
		{
			"the system config under it",
			files{"/etc/codex/config.toml": "model = \"gpt-5.6-terra\"\nmodel_reasoning_effort = \"low\"", user: `model = "gpt-6-luna"`},
			nil,
			harness.Default{Model: "gpt-6-luna", Effort: "low"},
		},
		{
			"CODEX_HOME moves the user config",
			files{"/codex/config.toml": `model = "gpt-5.6-luna"`, user: `model = "gpt-6-luna"`},
			map[string]string{"CODEX_HOME": "/codex"},
			harness.Default{Model: "gpt-5.6-luna"},
		},
		{
			"a key the project sets is unknown, since it holds only in a trusted project",
			files{user: "model = \"gpt-6-luna\"\nmodel_reasoning_effort = \"medium\"", "/src/app/.codex/config.toml": `model = "gpt-5.6-terra"`},
			nil,
			harness.Default{Effort: "medium"},
		},
		{"a profile table is no longer read", files{user: "[profiles.deep]\nmodel = \"gpt-5.6-terra\""}, nil, harness.Default{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, codex.DefaultIn(where(tc.files, tc.env), nil))
		})
	}
}

func TestCursorDefaults(t *testing.T) {
	cursor, ok := harness.Builtins().Named("cursor")
	require.True(t, ok)
	user := "/home/.cursor/cli-config.json"
	cases := []struct {
		name  string
		files files
		env   map[string]string
		want  harness.Default
	}{
		{"nothing set tells nothing", files{}, nil, harness.Default{}},
		{
			"selectedModel with reasoning_effort",
			files{user: `{"selectedModel":{"modelId":"gemini-4-neon","parameters":[{"id":"context","value":"300k"},{"id":"reasoning_effort","value":"high"}]}}`},
			nil,
			harness.Default{Model: "gemini-4-neon", Effort: "high"},
		},
		{
			"selectedModel without reasoning_effort",
			files{user: `{"selectedModel":{"modelId":"composer-2.5","parameters":[{"id":"fast","value":"true"}]}}`},
			nil,
			harness.Default{Model: "composer-2.5"},
		},
		{
			"falls back to model when selectedModel is absent",
			files{user: `{"model":{"modelId":"gpt-5.2"}}`},
			nil,
			harness.Default{Model: "gpt-5.2"},
		},
		{
			"selectedModel over model",
			files{user: `{"model":{"modelId":"gpt-5.2"},"selectedModel":{"modelId":"gemini-4-neon","parameters":[{"id":"reasoning_effort","value":"xhigh"}]}}`},
			nil,
			harness.Default{Model: "gemini-4-neon", Effort: "xhigh"},
		},
		{
			"XDG_CONFIG_HOME moves the config file",
			files{"/xdg/cursor/cli-config.json": `{"selectedModel":{"modelId":"composer-2.5"}}`, user: `{"selectedModel":{"modelId":"gemini-4-neon"}}`},
			map[string]string{"XDG_CONFIG_HOME": "/xdg"},
			harness.Default{Model: "composer-2.5"},
		},
		{
			"CURSOR_CONFIG_DIR over XDG_CONFIG_HOME and home",
			files{
				"/cfg/cli-config.json":        `{"selectedModel":{"modelId":"auto"}}`,
				"/xdg/cursor/cli-config.json": `{"selectedModel":{"modelId":"composer-2.5"}}`,
				user:                          `{"selectedModel":{"modelId":"gemini-4-neon"}}`,
			},
			map[string]string{"CURSOR_CONFIG_DIR": "/cfg", "XDG_CONFIG_HOME": "/xdg"},
			harness.Default{Model: "auto"},
		},
		{"a broken file tells nothing", files{user: `{"selectedModel":`}, nil, harness.Default{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, cursor.DefaultIn(where(tc.files, tc.env), nil))
		})
	}
}

func TestAHarnessWithoutAFinderTellsNothing(t *testing.T) {
	agy, ok := harness.Builtins().Named("agy")
	require.True(t, ok)
	require.Equal(t, harness.Default{}, agy.DefaultIn(where(files{"/home/.claude/settings.json": `{"model":"opus"}`}, nil), nil))
	require.Nil(t, agy.ModelIDs(where(files{}, nil), []harness.Started{{Model: "default", SessionID: "s"}}))
}

func transcript(models ...string) string {
	lines := []string{`{"type":"user","message":{"content":"hi"}}`}
	for i, m := range models {
		side := "false"
		if i == 0 && len(models) > 2 {
			side = "true"
		}
		lines = append(lines, `{"type":"assistant","isSidechain":`+side+`,"message":{"model":"`+m+`"}}`)
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestClaudeModelIDs(t *testing.T) {
	f := files{
		"/home/.claude/projects/-src-app/s3.jsonl": transcript("<synthetic>", "claude-opus-5-5", "claude-sonnet-5-5"),
		"/home/.claude/projects/-src-web/s2.jsonl": transcript("claude-opus-4-8"),
		"/home/.claude/projects/-src-web/s1.jsonl": transcript("claude-haiku-5-5"),
		"/home/.claude/projects/-src-web/s4.jsonl": transcript("claude-fable-5-2"),
	}
	started := []harness.Started{
		{Model: "opus", SessionID: "s3"},
		{Model: "opus", SessionID: "s2"},
		{Model: "haiku", SessionID: "s1"},
		{Model: "default", SessionID: "s4"},
		{Model: "sonnet", SessionID: "gone"},
		{Model: "fable"},
	}
	got := claude(t).ModelIDs(where(f, nil), started)
	require.Equal(t, map[string]string{"opus": "claude-opus-5-5", "haiku": "claude-haiku-5-5"}, got,
		"the newest start of each alias, its first reply past a sidechain and before a /model switch; default names no alias")
}

func TestModelName(t *testing.T) {
	ids := map[string]string{"opus": "claude-opus-5-5"}
	cases := map[string]string{
		"claude-opus-5-5":                  "opus 5.5",
		"claude-sonnet-5-5-20261001":       "sonnet 5.5",
		"claude-fable-5-2[1m]":             "fable 5.2",
		"claude-3-5-sonnet-20241022":       "sonnet 3.5",
		"claude-opus-5":                    "opus 5",
		"opus":                             "opus 5.5",
		"sonnet":                           "sonnet",
		"gpt-6-luna":                       "gpt-6-luna",
		"default":                          "default",
		"some-very-long-custom-model-id-x": "some-very-long-custom-model-id-x",
	}
	for model, want := range cases {
		require.Equal(t, want, harness.ModelName(model, ids), model)
	}
}

func TestClaudeCatalog(t *testing.T) {
	const catalog = `{"fetchedAt":20,"catalog":{"config":{"provider_alias_targets":{"opus":{"default":"claude-opus-5-6","per_provider":{"foundry":"claude-opus-4-6","gateway":"claude-opus-5-5"}}}}}}`
	const older = `{"fetchedAt":10,"catalog":{"config":{"provider_alias_targets":{"opus":{"default":"claude-opus-5"}}}}}`
	for _, tc := range []struct {
		name  string
		extra files
		env   map[string]string
		want  string
	}{
		{"first start", nil, nil, "claude-opus-5-6"},
		{"latest fetch wins", files{"b-cc.json": older}, nil, "claude-opus-5-6"},
		{"broken cache", files{"b-cc.json": `{"fetchedAt":30,`}, nil, "claude-opus-5-6"},
		{"invalid target", files{"b-cc.json": strings.ReplaceAll(strings.ReplaceAll(catalog, "20", "30"), "claude-opus-5-6", "invalid")}, nil, "claude-opus-5-6"},
		{"other surface", files{"b-ccd.json": strings.ReplaceAll(older, "10", "30")}, nil, "claude-opus-5-6"},
		{"gateway", nil, map[string]string{"ANTHROPIC_BASE_URL": "https://gateway.example"}, "claude-opus-5-5"},
		{"foundry", nil, map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1"}, "claude-opus-4-6"},
		{"pin beats provider", nil, map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1", "ANTHROPIC_DEFAULT_OPUS_MODEL": "deployment"}, "deployment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const dir = "/custom/cache/model-catalog/"
			f := files{dir + "a-cc.json": catalog}
			for name, body := range tc.extra {
				f[dir+name] = body
			}
			env := map[string]string{"CLAUDE_CONFIG_DIR": "/custom"}
			maps.Copy(env, tc.env)
			got := claude(t).DefaultIn(where(f, env), map[string]string{"haiku": "claude-haiku-5-5"})
			require.Equal(t, map[string]string{"opus": tc.want, "haiku": "claude-haiku-5-5"}, got.ModelIDs)
		})
	}
}
