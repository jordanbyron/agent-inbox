package harness_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestAgyTrusts(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		initial string
		want    bool
	}{
		{name: "no settings file"},
		{name: "no trustedWorkspaces", initial: `{"agentMode": "auto"}`},
		{name: "null trustedWorkspaces", initial: `{"trustedWorkspaces": null}`},
		{name: "another folder listed", initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{"/elsewhere"}})},
		{name: "the folder listed", initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{dir}}), want: true},
		{name: "the folder listed with symlinks resolved", initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{resolved(t, dir)}}), want: true},
		{name: "a UTF-8 BOM", initial: "\xef\xbb\xbf" + mustJSON(t, map[string]any{"trustedWorkspaces": []string{dir}}), want: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := agyHome(t, c.initial)

			got, err := harness.AgyTrust{}.Trusts(home, dir)

			require.NoError(t, err)
			require.Equal(t, c.want, got)
		})
	}
}

func TestAgyTrust(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		initial string
		want    map[string]any
	}{
		{
			name: "creates the settings file",
			want: map[string]any{"trustedWorkspaces": []any{dir}},
		},
		{
			name:    "keeps every other setting",
			initial: `{"agentMode": "auto", "unknownKey": 42}`,
			want:    map[string]any{"agentMode": "auto", "unknownKey": float64(42), "trustedWorkspaces": []any{dir}},
		},
		{
			name:    "appends to the trusted folders",
			initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{"/elsewhere"}}),
			want:    map[string]any{"trustedWorkspaces": []any{"/elsewhere", dir}},
		},
		{
			name:    "leaves a listed folder alone",
			initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{dir}}),
			want:    map[string]any{"trustedWorkspaces": []any{dir}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := agyHome(t, c.initial)

			require.NoError(t, harness.AgyTrust{}.Trust(home, dir))

			require.Equal(t, c.want, readAgySettings(t, home))
			info, err := os.Stat(agySettingsPath(home))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		})
	}
}

func TestAgyUntrust(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		initial string
		want    map[string]any
	}{
		{
			name:    "removes only the folder",
			initial: mustJSON(t, map[string]any{"agentMode": "auto", "trustedWorkspaces": []string{"/elsewhere", dir}}),
			want:    map[string]any{"agentMode": "auto", "trustedWorkspaces": []any{"/elsewhere"}},
		},
		{
			name:    "drops the key with the last folder",
			initial: mustJSON(t, map[string]any{"agentMode": "auto", "trustedWorkspaces": []string{dir}}),
			want:    map[string]any{"agentMode": "auto"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := agyHome(t, c.initial)

			require.NoError(t, harness.AgyTrust{}.Untrust(home, dir))

			require.Equal(t, c.want, readAgySettings(t, home))
		})
	}
}

func TestAgyUntrustLeavesTheFileAlone(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		initial string
	}{
		{name: "no settings file"},
		{name: "folder not listed", initial: mustJSON(t, map[string]any{"trustedWorkspaces": []string{"/elsewhere"}})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := agyHome(t, c.initial)

			require.NoError(t, harness.AgyTrust{}.Untrust(home, dir))

			if c.initial == "" {
				require.NoFileExists(t, agySettingsPath(home))
				return
			}
			got, err := os.ReadFile(agySettingsPath(home))
			require.NoError(t, err)
			require.Equal(t, c.initial, string(got))
		})
	}
}

func TestAgyTrustErrorsOnMalformedSettings(t *testing.T) {
	cases := []struct {
		name    string
		initial string
	}{
		{name: "invalid JSON", initial: "{bad"},
		{name: "non-array trustedWorkspaces", initial: `{"trustedWorkspaces": "/repo"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := agyHome(t, c.initial)

			_, err := harness.AgyTrust{}.Trusts(home, "/repo")
			require.Error(t, err)
			require.Error(t, harness.AgyTrust{}.Trust(home, "/repo"))
			require.Error(t, harness.AgyTrust{}.Untrust(home, "/repo"))

			got, err := os.ReadFile(agySettingsPath(home))
			require.NoError(t, err)
			require.Equal(t, c.initial, string(got))
		})
	}
}

func agySettingsPath(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

// agyHome is a home directory whose agy settings hold content, or that has
// none when content is empty.
func agyHome(t *testing.T, content string) string {
	t.Helper()
	home := t.TempDir()
	if content != "" {
		path := agySettingsPath(home)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return home
}

func readAgySettings(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(agySettingsPath(home))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	return doc
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return string(data)
}
