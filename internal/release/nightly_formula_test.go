package release_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/release"
)

const nightlyCommit = "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39"

func TestNightlyVersion(t *testing.T) {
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
			require.Equal(t, c.want, release.NightlyVersion(c.tag, c.built, nightlyCommit))
		})
	}
}

func TestNightlyFormula(t *testing.T) {
	got := release.NightlyFormula(nightlyCommit, "0.13.2-nightly.20261204.2105.4f2a9c1", "fff")
	golden.Require(t, "nightly_formula", got)
	require.Equal(t, nightlyCommit, release.PublishedCommit(got))
}

func TestPublishedCommitOfNoFormula(t *testing.T) {
	require.Empty(t, release.PublishedCommit(""))
	require.Empty(t, release.PublishedCommit(formula))
}

func TestWithNightlyConflict(t *testing.T) {
	stable := `class AgentInbox < Formula
  url "https://github.com/jordanbyron/agent-inbox/archive/refs/tags/v0.13.2.tar.gz"

  depends_on "go" => :build
  depends_on :macos

  def install
  end
end
`
	want := strings.Replace(stable, "  depends_on :macos\n", "  depends_on :macos\n\n"+
		`  conflicts_with "agent-inbox-nightly", because: "both install the agent-inbox binary"`+"\n", 1)

	got, err := release.WithNightlyConflict(stable)
	require.NoError(t, err)
	require.Equal(t, want, got)

	again, err := release.WithNightlyConflict(got)
	require.NoError(t, err)
	require.Equal(t, got, again)

	noDependencies, _, _ := strings.Cut(formula, "  depends_on")
	_, err = release.WithNightlyConflict(noDependencies)
	require.Error(t, err)
}
