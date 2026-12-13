package release_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/release"
)

const nightlyCommit = "4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39"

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
