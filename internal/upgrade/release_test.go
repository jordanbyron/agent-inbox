package upgrade_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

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
		{"v0.14.0-nightly.20261206.0331.0a1b2c3", "v0.14.0-nightly.20261205.0331.e166b77", true},
		{"v0.14.0-nightly.20261205.0400.0a1b2c3", "v0.14.0-nightly.20261205.0331.e166b77", true},
		{"v0.15.0-nightly.20261206.0331.0a1b2c3", "v0.14.0-nightly.20261205.0331.e166b77", true},
		{"v0.14.0-nightly.20261205.0331.0a1b2c3", "v0.14.0-nightly.20261205.0331.e166b77", false},
		{"v0.14.0-nightly.20261205.0330.fffffff", "v0.14.0-nightly.20261205.0331.e166b77", false},
		{"v0.14.0-nightly.20261204.2359.fffffff", "v0.14.0-nightly.20261205.0001.0000000", false},
		{"v0.15.0", "v0.14.0-nightly.20261205.0331.e166b77", false},
		{"v0.13.0", "v0.14.0-nightly.20261205.0331.e166b77", false},
		{"v0.14.0-nightly.20261205.0331.e166b77", "v0.13.0", false},
		{"v0.14.0-nightly.20261205.0331.e166b77", "(devel)", false},
		{"v0.14.0-nightly.20261205.0331.e166b77", "v0.14.0-nightly.garbage", false},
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

func TestName(t *testing.T) {
	cases := []struct{ version, name string }{
		{"v0.14.0-nightly.20261206.0331.0a1b2c3", "nightly Dec 6 03:31"},
		{"v0.14.0-nightly.20261231.2359.0a1b2c3", "nightly Dec 31 23:59"},
		{"v0.14.0-nightly.20261399.9999.0a1b2c3", "v0.14.0-nightly.20261399.9999.0a1b2c3"},
		{"v0.14.0", "v0.14.0"},
	}
	for _, tc := range cases {
		t.Run(tc.version, func(t *testing.T) {
			require.Equal(t, tc.name, upgrade.Name(tc.version))
		})
	}
}

func TestTapLatest(t *testing.T) {
	formula := func(body string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(server.Close)
		return server.URL
	}

	t.Run("reads the formula's version as the binary reports it", func(t *testing.T) {
		url := formula(`class AgentInboxNightly < Formula
  desc "Triage inbox for coding agents running in Rex"
  url "https://github.com/jordanbyron/agent-inbox/archive/e166b77a1883e0d29d158b882253a69b792e853d.tar.gz"
  version "0.14.0-nightly.20261205.0331.e166b77"
  sha256 "1087ae0a"
  def install
    ldflags = "-X github.com/jordanbyron/agent-inbox/internal/cli.stampedVersion=v#{version}"
  end
end
`)
		version, err := upgrade.Tap{URL: url}.Latest(context.Background())
		require.NoError(t, err)
		require.Equal(t, "v0.14.0-nightly.20261205.0331.e166b77", version)
	})

	t.Run("a formula with no version is an error", func(t *testing.T) {
		_, err := upgrade.Tap{URL: formula("class AgentInboxNightly < Formula\nend\n")}.Latest(context.Background())
		require.ErrorContains(t, err, "no version")
	})

	t.Run("a refusal is an error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()
		_, err := upgrade.Tap{URL: server.URL}.Latest(context.Background())
		require.ErrorContains(t, err, "404")
	})
}

func TestFor(t *testing.T) {
	cases := []struct {
		running string
		want    upgrade.Releases
	}{
		{"v0.14.0-nightly.20261205.0331.e166b77", upgrade.Tap{}},
		{"v0.14.0", upgrade.GitHub{}},
		{"(devel)", upgrade.GitHub{}},
		{"v0.2.1-0.20261128000000-abcdef123456", upgrade.GitHub{}},
	}
	for _, tc := range cases {
		t.Run(tc.running, func(t *testing.T) {
			require.Equal(t, tc.want, upgrade.For(tc.running))
		})
	}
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

// fakeBrew installs next on upgrade once update has run, or at once if
// fresh, and records what it was asked to do.
type fakeBrew struct {
	fresh, updated bool
	installed      string
	next           string
	fail           map[string]error
	ran            []string
	formulas       []string
}

func (b *fakeBrew) run(args ...string) error {
	b.ran = append(b.ran, args[0])
	if err := b.fail[args[0]]; err != nil {
		return err
	}
	switch args[0] {
	case "update":
		b.updated = true
	case "upgrade":
		b.formulas = append(b.formulas, args[1:]...)
		if b.fresh || b.updated {
			b.installed = b.next
		}
	}
	return nil
}

func (b *fakeBrew) version() (string, error) { return b.installed, nil }

func TestBrewUpgrade(t *testing.T) {
	cases := []struct {
		name string
		brew fakeBrew
		ran  []string
		err  string
	}{
		{
			name: "a fresh tap upgrades without updating",
			brew: fakeBrew{fresh: true, installed: "v0.1.0", next: "v0.2.0"},
			ran:  []string{"upgrade"},
		},
		{
			name: "a stale tap is updated and upgraded again",
			brew: fakeBrew{installed: "v0.1.0", next: "v0.2.0"},
			ran:  []string{"upgrade", "update", "upgrade"},
		},
		{
			name: "no change after updating fails",
			brew: fakeBrew{installed: "v0.1.0", next: "v0.1.0"},
			ran:  []string{"upgrade", "update", "upgrade"},
			err:  "failed to update",
		},
		{
			name: "brew's own failure stops it",
			brew: fakeBrew{installed: "v0.1.0", next: "v0.2.0", fail: map[string]error{"upgrade": errors.New("brew upgrade: no bottle")}},
			ran:  []string{"upgrade"},
			err:  "no bottle",
		},
		{
			name: "a failed update stops it",
			brew: fakeBrew{installed: "v0.1.0", next: "v0.2.0", fail: map[string]error{"update": errors.New("brew update: offline")}},
			ran:  []string{"upgrade", "update"},
			err:  "offline",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.brew
			err := upgrade.BrewUpgrade(b.run, "jordanbyron/tap/agent-inbox-nightly", b.version)
			if tc.err == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.err)
			}
			require.Equal(t, tc.ran, b.ran)
			for _, f := range b.formulas {
				require.Equal(t, "jordanbyron/tap/agent-inbox-nightly", f)
			}
		})
	}
}

func TestNightlyVersion(t *testing.T) {
	const commit = "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39"
	cases := []struct {
		name  string
		tag   string
		built time.Time
		want  string
	}{
		{name: "after a release", tag: "v0.13.2", built: time.Date(2026, 12, 4, 21, 5, 0, 0, time.UTC), want: "0.13.2-nightly.20261204.2105.4f2a9c1"},
		{name: "before the first release", tag: "", built: time.Date(2026, 12, 4, 21, 5, 0, 0, time.UTC), want: "0.0.0-nightly.20261204.2105.4f2a9c1"},
		{name: "in UTC", tag: "v1.0.0", built: time.Date(2026, 12, 4, 20, 0, 0, 0, time.FixedZone("EST", -5*3600)), want: "1.0.0-nightly.20261205.0100.4f2a9c1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, upgrade.NightlyVersion(c.tag, c.built, commit))
		})
	}
}

func TestNightlyVersionReadsBack(t *testing.T) {
	built := time.Date(2026, 12, 4, 21, 5, 0, 0, time.UTC)
	version := upgrade.NightlyVersion("v0.13.2", built, "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39")
	require.Equal(t, "nightly Dec 4 21:05", upgrade.Name("v"+version))
}
