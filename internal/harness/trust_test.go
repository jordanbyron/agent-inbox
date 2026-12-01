package harness_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestWorktreeTrust(t *testing.T) {
	root := t.TempDir()
	wt := filepath.Join(root, ".worktrees", "feat")
	require.NoError(t, os.MkdirAll(wt, 0o755))
	other := t.TempDir()

	cases := []struct {
		name     string
		initial  string
		root     string
		wt       string
		wantDirs []string
		wantSame bool
	}{
		{
			name:     "no settings file",
			root:     root,
			wt:       wt,
			wantSame: true,
		},
		{
			name:     "no trustedWorkspaces key",
			initial:  `{"agentMode": "auto"}`,
			root:     root,
			wt:       wt,
			wantSame: true,
		},
		{
			name:     "null trustedWorkspaces",
			initial:  `{"trustedWorkspaces": null}`,
			root:     root,
			wt:       wt,
			wantSame: true,
		},
		{
			name:     "root is not trusted",
			initial:  mustJSON(t, map[string]any{"trustedWorkspaces": []string{other}}),
			root:     root,
			wt:       wt,
			wantSame: true,
		},
		{
			name:     "root is trusted",
			initial:  mustJSON(t, map[string]any{"agentMode": "auto", "trustedWorkspaces": []string{root}, "unknownKey": 42}),
			root:     root,
			wt:       wt,
			wantDirs: []string{root, wt},
		},
		{
			name:     "root matched with symlinks resolved",
			initial:  mustJSON(t, map[string]any{"trustedWorkspaces": []string{resolved(t, root)}}),
			root:     root,
			wt:       wt,
			wantDirs: []string{resolved(t, root), wt},
		},
		{
			name:     "utf8 BOM is accepted",
			initial:  "\xef\xbb\xbf" + mustJSON(t, map[string]any{"trustedWorkspaces": []string{root}}),
			root:     root,
			wt:       wt,
			wantDirs: []string{root, wt},
		},
		{
			name:     "worktree is already trusted",
			initial:  mustJSON(t, map[string]any{"trustedWorkspaces": []string{root, wt}}),
			root:     root,
			wt:       wt,
			wantSame: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
			if c.initial != "" {
				writeAgySettings(t, settingsPath, c.initial)
			}

			err := harness.WorktreeTrust{Home: home}.Trust(t.Context(), c.root, c.wt)

			require.NoError(t, err)
			if c.initial == "" {
				require.NoFileExists(t, settingsPath)
				return
			}
			gotBytes, err := os.ReadFile(settingsPath)
			require.NoError(t, err)
			if c.wantSame {
				require.Equal(t, c.initial, string(gotBytes))
				return
			}
			info, err := os.Stat(settingsPath)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
			var doc map[string]any
			require.NoError(t, json.Unmarshal(gotBytes, &doc))
			require.Equal(t, c.wantDirs, toStrings(t, doc["trustedWorkspaces"]))
			if strings.Contains(c.initial, "unknownKey") {
				require.Equal(t, "auto", doc["agentMode"])
				require.InDelta(t, float64(42), doc["unknownKey"], 0)
			}
		})
	}
}

func TestWorktreeTrustErrorsOnMalformedSettings(t *testing.T) {
	cases := []struct {
		name    string
		initial string
	}{
		{name: "invalid JSON", initial: "{bad"},
		{name: "non-array trustedWorkspaces", initial: `{"trustedWorkspaces": "/repo"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
			writeAgySettings(t, settingsPath, c.initial)

			err := harness.WorktreeTrust{Home: home}.Trust(t.Context(), "/repo", "/repo/.worktrees/a")

			require.Error(t, err)
			got, readErr := os.ReadFile(settingsPath)
			require.NoError(t, readErr)
			require.Equal(t, c.initial, string(got))
		})
	}
}

func TestWorktreeUntrust(t *testing.T) {
	root := t.TempDir()
	wt := filepath.Join(root, ".worktrees", "gone")

	cases := []struct {
		name     string
		initial  string
		wantSame bool
		wantDirs []string
		wantKey  bool
	}{
		{
			name:     "no settings file",
			wantSame: true,
		},
		{
			name:     "worktree not listed",
			initial:  mustJSON(t, map[string]any{"trustedWorkspaces": []string{root}}),
			wantSame: true,
		},
		{
			name:     "removes only the worktree",
			initial:  mustJSON(t, map[string]any{"agentMode": "auto", "trustedWorkspaces": []string{root, wt}}),
			wantDirs: []string{root},
			wantKey:  true,
		},
		{
			name:    "drops key when last entry is removed",
			initial: mustJSON(t, map[string]any{"agentMode": "auto", "trustedWorkspaces": []string{wt}}),
			wantKey: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
			if c.initial != "" {
				writeAgySettings(t, settingsPath, c.initial)
			}

			err := harness.WorktreeTrust{Home: home}.Untrust(t.Context(), wt)

			require.NoError(t, err)
			if c.initial == "" {
				require.NoFileExists(t, settingsPath)
				return
			}
			gotBytes, err := os.ReadFile(settingsPath)
			require.NoError(t, err)
			if c.wantSame {
				require.Equal(t, c.initial, string(gotBytes))
				return
			}
			var doc map[string]any
			require.NoError(t, json.Unmarshal(gotBytes, &doc))
			require.Equal(t, "auto", doc["agentMode"])
			raw, hasKey := doc["trustedWorkspaces"]
			require.Equal(t, c.wantKey, hasKey)
			if c.wantKey {
				require.Equal(t, c.wantDirs, toStrings(t, raw))
			}
		})
	}
}

func writeAgySettings(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return string(data)
}

func toStrings(t *testing.T, v any) []string {
	t.Helper()
	list, ok := v.([]any)
	require.True(t, ok)
	out := make([]string, len(list))
	for i, item := range list {
		s, ok := item.(string)
		require.True(t, ok)
		out[i] = s
	}
	return out
}
