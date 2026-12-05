package upgrade_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/upgrade"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, running string
		newer           bool
	}{
		{"v0.3.0", "v0.2.0", true},
		{"v0.2.1", "v0.2.0", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.10.0", "v0.9.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.2.0", "v0.3.0", false},
		{"", "v0.2.0", false},
		{"v0.3.0", "(devel)", false},
		{"v0.3.0", "v0.2.1-0.20261128000000-abcdef123456", false},
		{"v0.3.0-rc1", "v0.2.0", false},
	}
	for _, tc := range cases {
		t.Run(tc.latest+" over "+tc.running, func(t *testing.T) {
			require.Equal(t, tc.newer, upgrade.Newer(tc.latest, tc.running))
		})
	}
}

func TestGitHubLatest(t *testing.T) {
	t.Run("reads the tag", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"tag_name": "v0.3.0", "name": "v0.3.0"}`))
		}))
		defer server.Close()
		tag, err := upgrade.GitHub{URL: server.URL}.Latest(context.Background())
		require.NoError(t, err)
		require.Equal(t, "v0.3.0", tag)
	})

	t.Run("a refusal is an error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		_, err := upgrade.GitHub{URL: server.URL}.Latest(context.Background())
		require.ErrorContains(t, err, "403")
	})
}

// keg links name/version's binary into a fresh prefix's bin, as brew
// does, and returns the prefix and the link.
func keg(t *testing.T, name, version string) (prefix, link string) {
	t.Helper()
	prefix = t.TempDir()
	bin := filepath.Join(prefix, "Cellar", name, version, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "agent-inbox"), nil, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(prefix, "bin"), 0o755))
	link = filepath.Join(prefix, "bin", "agent-inbox")
	require.NoError(t, os.Symlink(filepath.Join(bin, "agent-inbox"), link))
	return prefix, link
}

func TestHomebrew(t *testing.T) {
	cases := []struct {
		name, version, formula string
	}{
		{"agent-inbox", "0.2.0", "jordanbyron/tap/agent-inbox"},
		{"agent-inbox-nightly", "0.14.0-nightly.20261205.0331.e166b77", "jordanbyron/tap/agent-inbox-nightly"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" names its formula and its prefix's brew", func(t *testing.T) {
			prefix, link := keg(t, tc.name, tc.version)
			brew, formula, ok := upgrade.Homebrew(link)
			require.True(t, ok)
			resolved, err := filepath.EvalSymlinks(prefix)
			require.NoError(t, err)
			require.Equal(t, filepath.Join(resolved, "bin", "brew"), brew)
			require.Equal(t, tc.formula, formula)
		})
	}

	t.Run("another formula's keg has none", func(t *testing.T) {
		_, link := keg(t, "agent-inbox-fork", "0.2.0")
		_, _, ok := upgrade.Homebrew(link)
		require.False(t, ok)
	})

	t.Run("one from go install has none", func(t *testing.T) {
		gobin := filepath.Join(t.TempDir(), "agent-inbox")
		require.NoError(t, os.WriteFile(gobin, nil, 0o755))
		_, _, ok := upgrade.Homebrew(gobin)
		require.False(t, ok)
	})
}
