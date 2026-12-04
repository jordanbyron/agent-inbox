package release

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// NightlyFormulaPath is the nightly formula: brew install jordanbyron/tap/agent-inbox-nightly.
const NightlyFormulaPath = "Formula/agent-inbox-nightly.rb"

// CommitArchiveURL is the source tarball GitHub serves for a commit.
func CommitArchiveURL(commit string) string {
	return "https://github.com/jordanbyron/agent-inbox/archive/" + commit + ".tar.gz"
}

// NightlyVersion is the version a nightly build of commit stamps, after the latest stable tag.
// The time of day keeps two nightlies of one day in order, which brew upgrade needs and the
// short sha alone would not give.
func NightlyVersion(stableTag string, built time.Time, commit string) string {
	stable := strings.TrimPrefix(stableTag, "v")
	if stable == "" {
		stable = "0.0.0"
	}
	return fmt.Sprintf("%s-nightly.%s.%s", stable, built.UTC().Format("20060102.1504"), commit[:min(7, len(commit))])
}

// NightlyFormula is the whole formula for a nightly build of commit.
func NightlyFormula(commit, version, sha256 string) string {
	return fmt.Sprintf(`class AgentInboxNightly < Formula
  desc "Triage inbox for coding agents running in Rex, built from open pull requests"
  homepage "https://github.com/jordanbyron/agent-inbox"
  url "%s"
  version "%s"
  sha256 "%s"
  license "MIT"

  depends_on "go" => :build
  depends_on "gh"
  depends_on :macos

  conflicts_with "agent-inbox", because: "both install the agent-inbox binary"

  def install
    ldflags = "-s -w -X github.com/jordanbyron/agent-inbox/internal/cli.stampedVersion=v#{version}"
    system "go", "build", *std_go_args(ldflags:, output: bin/"agent-inbox"), "./cmd/agent-inbox"
  end

  def caveats
    <<~EOS
      This is the nightly channel: main plus the open pull requests labeled nightly.
      Back to stable with:
        brew unlink agent-inbox-nightly && brew link agent-inbox
    EOS
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/agent-inbox version")
  end
end
`, CommitArchiveURL(commit), version, sha256)
}

var nightlyURL = regexp.MustCompile(`(?m)^\s*url "https://github\.com/jordanbyron/agent-inbox/archive/([0-9a-f]{40})\.tar\.gz"$`)

// PublishedCommit is the commit a nightly formula builds, or "" for no formula.
func PublishedCommit(formula string) string {
	if m := nightlyURL.FindStringSubmatch(formula); m != nil {
		return m[1]
	}
	return ""
}

const stableConflict = `  conflicts_with "agent-inbox-nightly", because: "both install the agent-inbox binary"`

var lastDependsOn = regexp.MustCompile(`(?s)\A.*\n  depends_on [^\n]*\n`)

// WithNightlyConflict adds the stable formula's side of the conflict, which brew audit wants
// declared both ways, after its dependencies as brew style orders them.
func WithNightlyConflict(stable string) (string, error) {
	if strings.Contains(stable, `conflicts_with "agent-inbox-nightly"`) {
		return stable, nil
	}
	loc := lastDependsOn.FindStringIndex(stable)
	if loc == nil {
		return "", fmt.Errorf("%s has no depends_on line to put conflicts_with after", FormulaPath)
	}
	return stable[:loc[1]] + "\n" + stableConflict + "\n" + stable[loc[1]:], nil
}
