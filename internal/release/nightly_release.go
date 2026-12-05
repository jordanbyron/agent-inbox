package release

import (
	"fmt"
	"slices"
	"strings"
)

// NightlyTag names the one GitHub release that says what the latest nightly holds.
// It has no v, so neither the stable channel nor Go reads it as a version.
const NightlyTag = "nightly"

// Releases publishes the GitHub release that records what a nightly holds.
type Releases interface {
	Replace(tag, commit, title, notes string) (url string, err error)
}

// GitHubReleases publishes nightly releases with gh.
type GitHubReleases struct {
	Shell Shell
}

// Replace deletes the release at tag and the tag itself, if there is one, and makes
// a new one at commit: a prerelease that never becomes the repository's latest.
func (g GitHubReleases) Replace(tag, commit, title, notes string) (string, error) {
	tags, err := g.Shell.Run("gh", "release", "list", "--limit", "1000", "--json", "tagName", "--jq", ".[].tagName")
	if err != nil {
		return "", err
	}
	if slices.Contains(strings.Split(tags, "\n"), tag) {
		if _, err := g.Shell.Run("gh", "release", "delete", tag, "--cleanup-tag", "--yes"); err != nil {
			return "", err
		}
	}
	return g.Shell.Run("gh", "release", "create", tag,
		"--target", commit, "--title", title, "--notes", notes, "--prerelease", "--latest=false")
}

func nightlyNotes(b build, base, stableTag string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "`main` at %s", base)
	if stableTag != "" {
		fmt.Fprintf(&s, " ([merged since %s](https://github.com/jordanbyron/agent-inbox/compare/%s...%s))", stableTag, stableTag, base)
	}
	s.WriteString(", plus the pull requests below. Install it with `brew install jordanbyron/tap/agent-inbox-nightly`.\n\n")
	s.WriteString("## In this nightly\n\n")
	if len(b.included) == 0 {
		s.WriteString("No pull requests: this is `main` alone.\n")
	}
	for _, c := range b.included {
		fmt.Fprintf(&s, "- #%d %s by @%s at %s\n", c.Number, c.Title, c.Author, c.Head)
	}
	if len(b.skipped) > 0 {
		s.WriteString("\n## Left out\n\n")
	}
	for _, sk := range b.skipped {
		fmt.Fprintf(&s, "- #%d %s: %s\n", sk.Number, sk.Title, sk.Reason)
	}
	return s.String()
}
