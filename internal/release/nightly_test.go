package release_test

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/release"
	"github.com/jordanbyron/agent-inbox/internal/upgrade"
)

type fakeWorkspace struct {
	stacks    map[int][]int
	conflicts map[int][]string
	head      []int
	commits   map[string][]int
	pushed    []string
}

func newFakeWorkspace() *fakeWorkspace {
	return &fakeWorkspace{stacks: map[int][]int{}, conflicts: map[int][]string{}, commits: map[string][]int{}}
}

func (w *fakeWorkspace) commit(prs []int) string {
	sum := sha1.Sum([]byte(mainPlus(prs)))
	id := hex.EncodeToString(sum[:])
	w.commits[id] = slices.Clone(prs)
	return id
}

func (w *fakeWorkspace) LatestTag() (string, error) { return "v0.13.2", nil }

func (w *fakeWorkspace) Head() (string, error) { return w.commit(w.head), nil }

func (w *fakeWorkspace) Merge(c release.Candidate) ([]string, error) {
	if files := w.conflicts[c.Number]; files != nil {
		return files, nil
	}
	brings := append(slices.Clone(w.stacks[c.Number]), c.Number)
	for _, n := range brings {
		if !slices.Contains(w.head, n) {
			w.head = append(w.head, n)
		}
	}
	return nil, nil
}

func (w *fakeWorkspace) Reset(commit string) error {
	prs, ok := w.commits[commit]
	if !ok {
		return errors.New("unknown commit " + commit)
	}
	w.head = slices.Clone(prs)
	return nil
}

func (w *fakeWorkspace) Tree(commit string) string {
	prs, ok := w.commits[commit]
	if !ok {
		return ""
	}
	return "tree of " + mainPlus(prs)
}

func (w *fakeWorkspace) Push(commit string) error {
	w.pushed = append(w.pushed, commit)
	return nil
}

type fakeChecker struct {
	ws         *fakeWorkspace
	breaks     []int
	mainBroken bool
	ran        []string
}

func (c *fakeChecker) Check() (string, error) {
	c.ran = append(c.ran, mainPlus(c.ws.head))
	if c.mainBroken {
		return "Style: lint", nil
	}
	for _, n := range c.breaks {
		if slices.Contains(c.ws.head, n) {
			return "Tests", nil
		}
	}
	return "", nil
}

func mainPlus(prs []int) string {
	s := "main"
	for _, n := range prs {
		s += "+" + strconv.Itoa(n)
	}
	return s
}

type fakeFormulaTap struct {
	files     map[string]string
	published map[string]string
}

func (t *fakeFormulaTap) Read(path string) (string, error) { return t.files[path], nil }

func (t *fakeFormulaTap) Publish(files map[string]string, _ string) error {
	t.published = files
	return nil
}

type createdRelease struct{ tag, commit, title, notes string }

type fakeReleases struct{ created []createdRelease }

func (f *fakeReleases) Replace(tag, commit, title, notes string) (string, error) {
	f.created = append(f.created, createdRelease{tag, commit, title, notes})
	return "https://example/releases/" + tag, nil
}

type fakeCandidates []release.Candidate

func (c fakeCandidates) Labeled() ([]release.Candidate, error) { return c, nil }

func candidates(numbers ...int) fakeCandidates {
	var cs fakeCandidates
	for _, n := range numbers {
		cs = append(cs, release.Candidate{
			Number: n, Title: "feat: pr " + strconv.Itoa(n), Branch: "b" + strconv.Itoa(n),
			Author: "ada", Head: strconv.Itoa(n) + "abcdef0123", SignedOff: true,
		})
	}
	return cs
}

type nightlyRun struct {
	ws       *fakeWorkspace
	checker  *fakeChecker
	tap      *fakeFormulaTap
	releases *fakeReleases
	hashed   []string
	out      bytes.Buffer
	env      release.NightlyEnv
	commitOf func(prs ...int) string
}

func newNightlyRun(cs fakeCandidates) *nightlyRun {
	ws := newFakeWorkspace()
	r := &nightlyRun{
		ws:       ws,
		checker:  &fakeChecker{ws: ws},
		tap:      &fakeFormulaTap{files: map[string]string{release.FormulaPath: formula}},
		releases: &fakeReleases{},
	}
	r.commitOf = func(prs ...int) string { return ws.commit(prs) }
	r.env = release.NightlyEnv{
		Candidates: cs,
		Workspace:  ws,
		Checker:    r.checker,
		Tap:        r.tap,
		Releases:   r.releases,
		Now:        func() time.Time { return time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC) },
		ArchiveSHA256: func(url string) (string, error) {
			r.hashed = append(r.hashed, url)
			return "fff", nil
		},
	}
	return r
}

func TestNightly(t *testing.T) {
	cases := []struct {
		name      string
		prs       fakeCandidates
		setup     func(r *nightlyRun)
		wantHead  []int
		wantIn    []string
		wantSkip  []string
		wantCheck []string
		wantNotes []string
	}{
		{
			name:      "no labeled pull requests",
			wantHead:  nil,
			wantIn:    []string{"in:      main only"},
			wantCheck: []string{"main"},
			wantNotes: []string{"No pull requests: this is `main` alone."},
		},
		{
			name:      "several pull requests, one check",
			prs:       candidates(11, 12, 13),
			wantHead:  []int{11, 12, 13},
			wantIn:    []string{"in:      #11 feat: pr 11 (b11) by ada at 11abcde", "         #12 feat: pr 12 (b12) by ada at 12abcde", "         #13 feat: pr 13 (b13) by ada at 13abcde"},
			wantCheck: []string{"main+11+12+13"},
			wantNotes: []string{"- #11 feat: pr 11 by @ada at 11abcdef0123\n- #12 feat: pr 12 by @ada at 12abcdef0123\n- #13 feat: pr 13 by @ada at 13abcdef0123\n"},
		},
		{
			name:      "a conflicting pull request is skipped",
			prs:       candidates(11, 12, 13),
			setup:     func(r *nightlyRun) { r.ws.conflicts[12] = []string{"a.go", "b.go"} },
			wantHead:  []int{11, 13},
			wantSkip:  []string{"skipped: #12 feat: pr 12 (b12): conflicts in a.go, b.go"},
			wantCheck: []string{"main+11+13"},
			wantNotes: []string{"## Left out\n\n- #12 feat: pr 12: conflicts in a.go, b.go\n"},
		},
		{
			name:      "a pull request that fails the checks is skipped",
			prs:       candidates(11, 12, 13),
			setup:     func(r *nightlyRun) { r.checker.breaks = []int{12} },
			wantHead:  []int{11, 13},
			wantSkip:  []string{"skipped: #12 feat: pr 12 (b12): checks failed: Tests"},
			wantCheck: []string{"main+11+12+13", "main", "main+11", "main+11+12", "main+11+13"},
		},
		{
			name: "a pull request with no signoff on its head is never merged or checked",
			prs:  candidates(11, 12, 13),
			setup: func(r *nightlyRun) {
				r.env.Candidates.(fakeCandidates)[1].SignedOff = false
			},
			wantHead:  []int{11, 13},
			wantSkip:  []string{"skipped: #12 feat: pr 12 (b12): no signoff on 12abcde"},
			wantCheck: []string{"main+11+13"},
		},
		{
			name:      "stacked pull requests merge in order",
			prs:       candidates(11, 12),
			setup:     func(r *nightlyRun) { r.ws.stacks[12] = []int{11} },
			wantHead:  []int{11, 12},
			wantIn:    []string{"in:      #11 feat: pr 11 (b11) by ada at 11abcde", "         #12 feat: pr 12 (b12) by ada at 12abcde"},
			wantCheck: []string{"main+11+12"},
		},
		{
			name: "a pull request stacked on a failing one goes with it",
			prs:  candidates(11, 12, 13),
			setup: func(r *nightlyRun) {
				r.ws.stacks[12] = []int{11}
				r.checker.breaks = []int{11}
			},
			wantHead: []int{13},
			wantSkip: []string{
				"skipped: #11 feat: pr 11 (b11): checks failed: Tests",
				"skipped: #12 feat: pr 12 (b12): checks failed: Tests",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newNightlyRun(c.prs)
			if c.setup != nil {
				c.setup(r)
			}

			require.NoError(t, release.Nightly(r.env, &r.out, false))

			commit := r.commitOf(c.wantHead...)
			require.Equal(t, []string{commit}, r.ws.pushed)
			require.Equal(t, []string{release.CommitArchiveURL(commit)}, r.hashed)
			version := "0.13.2-nightly.20261204.0930." + commit[:7]
			require.Equal(t, release.NightlyFormula(commit, version, "fff"), r.tap.published[upgrade.NightlyFormulaPath])
			require.Contains(t, r.tap.published[release.FormulaPath], `conflicts_with "agent-inbox-nightly"`)
			for _, line := range append(append(c.wantIn, c.wantSkip...), "commit:  "+commit, "version: "+version, "brew install jordanbyron/tap/agent-inbox-nightly") {
				require.Contains(t, r.out.String(), line)
			}
			if c.wantCheck != nil {
				require.Equal(t, c.wantCheck, r.checker.ran)
			}
			require.Len(t, r.releases.created, 1)
			created := r.releases.created[0]
			require.Equal(t, "nightly", created.tag)
			require.Equal(t, commit, created.commit)
			require.Equal(t, "Nightly "+version, created.title)
			main := r.commitOf()
			require.Contains(t, created.notes, "`main` at "+main+" ([merged since v0.13.2](https://github.com/jordanbyron/agent-inbox/compare/v0.13.2..."+main+"))")
			for _, want := range c.wantNotes {
				require.Contains(t, created.notes, want)
			}
			require.Contains(t, r.out.String(), "https://example/releases/nightly")
		})
	}
}

func TestNightlyStopsWhenMainFails(t *testing.T) {
	for _, prs := range []fakeCandidates{nil, candidates(11)} {
		r := newNightlyRun(prs)
		r.checker.mainBroken = true

		err := release.Nightly(r.env, &r.out, false)

		require.ErrorContains(t, err, "main fails the checks on its own (Style: lint)")
		require.Empty(t, r.ws.pushed)
		require.Nil(t, r.tap.published)
		require.Empty(t, r.releases.created)
	}
}

func TestNightlyWithAnUnchangedTreeDoesNothing(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(r *nightlyRun)
		wantCheck []string
	}{
		{name: "same merges", wantCheck: nil},
		{
			name:      "same after leaving out a failing pull request",
			setup:     func(r *nightlyRun) { r.checker.breaks = []int{13} },
			wantCheck: []string{"main+11+12+13", "main", "main+11", "main+11+12", "main+11+12+13"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newNightlyRun(candidates(11, 12, 13))
			published := r.commitOf(11, 12)
			if c.name == "same merges" {
				published = r.commitOf(11, 12, 13)
			}
			r.tap.files[upgrade.NightlyFormulaPath] = release.NightlyFormula(published, "0.13.2-nightly.20261203.1200."+published[:7], "eee")
			if c.setup != nil {
				c.setup(r)
			}

			require.NoError(t, release.Nightly(r.env, &r.out, false))

			require.Contains(t, r.out.String(), "nothing new for nightly")
			require.Empty(t, r.ws.pushed)
			require.Empty(t, r.hashed)
			require.Nil(t, r.tap.published)
			require.Empty(t, r.releases.created)
			require.Equal(t, c.wantCheck, r.checker.ran)
		})
	}
}

func TestNightlyDryRunChangesNothingRemote(t *testing.T) {
	r := newNightlyRun(candidates(11))

	require.NoError(t, release.Nightly(r.env, &r.out, true))

	require.Empty(t, r.ws.pushed)
	require.Empty(t, r.hashed)
	require.Nil(t, r.tap.published)
	require.Empty(t, r.releases.created)
	commit := r.commitOf(11)
	for _, want := range []string{
		"in:      #11 feat: pr 11 (b11) by ada at 11abcde",
		"would force-push " + commit + " to origin next",
		"would write Formula/agent-inbox-nightly.rb in jordanbyron/homebrew-tap:",
		`url "` + release.CommitArchiveURL(commit) + `"`,
		`version "0.13.2-nightly.20261204.0930.` + commit[:7] + `"`,
		"would write Formula/agent-inbox.rb in jordanbyron/homebrew-tap:",
		`would replace the GitHub release nightly with "Nightly 0.13.2-nightly.20261204.0930.` + commit[:7] + `":`,
		"- #11 feat: pr 11 by @ada at 11abcdef0123",
		"to nightly: brew unlink agent-inbox && brew install jordanbyron/tap/agent-inbox-nightly",
	} {
		require.Contains(t, r.out.String(), want)
	}
}

func TestGitHubReleasesReplace(t *testing.T) {
	const (
		list   = "gh release list --limit 1000 --json tagName --jq .[].tagName"
		del    = "gh release delete nightly --cleanup-tag --yes"
		create = "gh release create nightly --target abc --title Nightly 1 --notes notes --prerelease --latest=false"
	)
	cases := []struct {
		name   string
		listed string
		want   []string
	}{
		{name: "the first nightly release", listed: "v0.13.2\nv0.13.1", want: []string{list, create}},
		{name: "the last nightly's release goes first", listed: "nightly\nv0.13.2", want: []string{list, del, create}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sh := &fakeShell{replies: map[string]string{list: c.listed, create: "https://example/releases/nightly"}}

			url, err := release.GitHubReleases{Shell: sh}.Replace("nightly", "abc", "Nightly 1", "notes")

			require.NoError(t, err)
			require.Equal(t, "https://example/releases/nightly", url)
			require.Equal(t, c.want, sh.ran)
		})
	}
}
