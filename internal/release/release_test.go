package release_test

import (
	"bytes"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/release"
)

type fakeShell struct {
	replies map[string]string
	fails   map[string]bool
	ran     []string
	tap     func(name string, args []string) (string, bool)
}

func (f *fakeShell) Run(name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.ran = append(f.ran, line)
	if f.fails[line] {
		return "", errors.New("failed")
	}
	if f.tap != nil {
		if reply, ok := f.tap(name, args); ok {
			return reply, nil
		}
	}
	return f.replies[line], nil
}

func releasable(t *testing.T, lastTag, log string) *fakeShell {
	t.Helper()
	sh := &fakeShell{
		replies: map[string]string{
			"git branch --show-current":                       "main",
			"git rev-parse HEAD":                              "abc",
			"git rev-parse origin/main":                       "abc",
			signoffQuery:                                      "success",
			"git tag --list v* --sort=-v:refname":             lastTag,
			"gh pr view 7 --json number,title,labels,commits": `{"number":7,"title":"feat: a"}`,
			"gh release create v0.2.0 --generate-notes --verify-tag --notes-start-tag v0.1.0": "https://example/releases/v0.2.0",
		},
		fails: map[string]bool{},
	}
	sh.tap = (&fakeTap{t: t}).run
	rangeSpec := "abc"
	if lastTag != "" {
		rangeSpec = lastTag + "..abc"
	}
	sh.replies["git log "+rangeSpec+" --format=%B%x00"] = log
	return sh
}

const signoffQuery = `gh api repos/{owner}/{repo}/commits/abc/status --jq [.statuses[] | select(.context == "signoff")][0].state // ""`

const featLog = "Merge pull request #7 from x/y\n\nfeat: a\x00\nfeat: a\n\x00"

func TestCutReleasesTheNextTag(t *testing.T) {
	sh := releasable(t, "v0.1.0", featLog)
	var out bytes.Buffer

	require.NoError(t, release.Cut(sh, &fakeCI{}, &out, release.Options{}))

	require.Contains(t, sh.ran, "gh pr edit 7 --add-label enhancement")
	require.Contains(t, sh.ran, "git tag --annotate v0.2.0 --message v0.2.0 abc")
	require.Contains(t, sh.ran, "git push --quiet origin v0.2.0")
	require.Equal(t, "https://example/releases/v0.2.0\njordanbyron/homebrew-tap now installs v0.2.0\n", out.String())
}

func TestCutDryRunChangesNothing(t *testing.T) {
	sh := releasable(t, "v0.1.0", featLog)
	sh.replies["git branch --show-current"] = "some-branch"
	var out bytes.Buffer

	require.NoError(t, release.Cut(sh, &fakeCI{}, &out, release.Options{DryRun: true}))

	require.Equal(t, "would label #7 enhancement\nwould release v0.2.0: minor bump over v0.1.0, and move jordanbyron/homebrew-tap to it\n", out.String())
	for _, line := range sh.ran {
		require.NotRegexp(t, `^(git tag --annotate|git push|gh pr edit|gh release)`, line)
	}
}

func TestCutFirstRelease(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, release.Cut(releasable(t, "", "docs: a\x00"), &fakeCI{}, &out, release.Options{DryRun: true}))
	require.Equal(t, "would release v0.1.0: the first release, and move jordanbyron/homebrew-tap to it\n", out.String())
}

func TestCutWithNothingToRelease(t *testing.T) {
	sh := releasable(t, "v0.1.0", "docs: a\x00\nrefactor: b\x00")
	var out bytes.Buffer

	require.NoError(t, release.Cut(sh, &fakeCI{}, &out, release.Options{}))

	require.Equal(t, "nothing to release since v0.1.0\n", out.String())
	require.NotContains(t, sh.ran, "git tag --annotate v0.1.1 --message v0.1.1")
}

func TestCutRefuses(t *testing.T) {
	cases := []struct {
		name  string
		reply map[string]string
		want  string
	}{
		{name: "off main", reply: map[string]string{"git branch --show-current": "topic"}, want: "release from main, not topic"},
		{name: "dirty", reply: map[string]string{"git status --porcelain": " M go.mod"}, want: "working tree is dirty"},
		{name: "behind", reply: map[string]string{"git rev-parse origin/main": "def"}, want: "HEAD is not origin/main"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sh := releasable(t, "v0.1.0", featLog)
			maps.Copy(sh.replies, c.reply)
			require.ErrorContains(t, release.Cut(sh, &fakeCI{}, &bytes.Buffer{}, release.Options{}), c.want)
			require.NotContains(t, sh.ran, "git tag --annotate v0.2.0 --message v0.2.0 abc")
		})
	}
}

// fakeCI stands in for bin/ci: unless it fails, it signs off main the way
// gh signoff would.
type fakeCI struct {
	sh      *fakeShell
	fail    bool
	noSign  bool
	checked []string
}

func (c *fakeCI) SignOff(commit string) error {
	c.checked = append(c.checked, commit)
	if c.fail {
		return errors.New("exit status 1")
	}
	if !c.noSign {
		c.sh.replies[signoffQuery] = "success"
	}
	return nil
}

func TestCutLeavesASignedOffMainAlone(t *testing.T) {
	sh := releasable(t, "v0.1.0", featLog)
	ci := &fakeCI{sh: sh}

	require.NoError(t, release.Cut(sh, ci, &bytes.Buffer{}, release.Options{}))

	require.Empty(t, ci.checked)
}

func TestCutRunsCIOnAnUnsignedMain(t *testing.T) {
	cases := []struct {
		name string
		ci   fakeCI
		want string
	}{
		{name: "passes", ci: fakeCI{}},
		{name: "fails", ci: fakeCI{fail: true}, want: "fix main before releasing: abc did not pass"},
		{name: "passes without signing off", ci: fakeCI{noSign: true}, want: "left no green signoff status"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sh := releasable(t, "v0.1.0", featLog)
			sh.replies[signoffQuery] = ""
			ci := c.ci
			ci.sh = sh

			err := release.Cut(sh, &ci, &bytes.Buffer{}, release.Options{})

			require.Equal(t, []string{"abc"}, ci.checked)
			if c.want == "" {
				require.NoError(t, err)
				require.Contains(t, sh.ran, "git push --quiet origin v0.2.0")
				return
			}
			require.ErrorContains(t, err, c.want)
			require.NotContains(t, sh.ran, "git tag --annotate v0.2.0 --message v0.2.0 abc")
		})
	}
}

func TestCutLeavesAnUnsignedMainAloneWithNothingToRelease(t *testing.T) {
	sh := releasable(t, "v0.1.0", "docs: a\x00")
	sh.replies[signoffQuery] = ""
	ci := &fakeCI{sh: sh, fail: true}
	var out bytes.Buffer

	require.NoError(t, release.Cut(sh, ci, &out, release.Options{}))

	require.Equal(t, "nothing to release since v0.1.0\n", out.String())
	require.Empty(t, ci.checked)
}

func TestCutDeletesTheTagWhenThePushFails(t *testing.T) {
	sh := releasable(t, "v0.1.0", featLog)
	sh.fails["git push --quiet origin v0.2.0"] = true

	require.Error(t, release.Cut(sh, &fakeCI{}, &bytes.Buffer{}, release.Options{}))

	require.Contains(t, sh.ran, "git tag --delete v0.2.0")
	require.NotContains(t, sh.ran, "gh release create v0.2.0 --generate-notes --verify-tag --notes-start-tag v0.1.0")
}
