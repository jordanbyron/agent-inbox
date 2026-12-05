package release

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// NightlyLabel marks the open pull requests the nightly channel builds.
const NightlyLabel = "nightly"

// SignoffContext is the commit status bin/ci sets on a pushed head it passed.
const SignoffContext = "signoff"

// NightlyBranch is rebuilt from main and the labeled pull requests on every run, and force-pushed.
const NightlyBranch = "next"

// Candidate is an open pull request labeled for nightly.
type Candidate struct {
	Number int
	Title  string
	Branch string
	Author string
	// Head is the commit the pull request pointed at when it was listed,
	// and the only one the nightly merges.
	Head string
	// SignedOff is whether Head has the green signoff status, which takes
	// write access to set. The label alone says nothing about a commit
	// pushed after it.
	SignedOff bool
}

func (c Candidate) shortHead() string {
	if len(c.Head) > 7 {
		return c.Head[:7]
	}
	return c.Head
}

// Candidates lists the open pull requests labeled for nightly, lowest number first.
type Candidates interface {
	Labeled() ([]Candidate, error)
}

// Workspace is a scratch checkout of origin/main that the nightly branch is built in.
type Workspace interface {
	// LatestTag is the newest stable vX.Y.Z tag, or "" before the first release.
	LatestTag() (string, error)
	Head() (string, error)
	// Merge merges the candidate's Head with a merge commit. On a conflict it aborts
	// the merge and returns the conflicting files.
	Merge(c Candidate) (conflicts []string, err error)
	Reset(commit string) error
	// Tree is the commit's tree, or "" when the commit isn't known here.
	Tree(commit string) (string, error)
	Push(commit string) error
}

// Checker runs bin/ci's checks on the workspace and names the failing steps, or "" when they pass.
type Checker interface {
	Check() (failed string, err error)
}

// Tap reads and publishes formula files in the Homebrew tap.
type Tap interface {
	Read(path string) (string, error)
	Publish(files map[string]string, message string) error
}

// NightlyEnv is everything the nightly channel reaches outside itself for.
type NightlyEnv struct {
	Candidates    Candidates
	Workspace     Workspace
	Checker       Checker
	Tap           Tap
	Releases      Releases
	Now           func() time.Time
	ArchiveSHA256 func(url string) (string, error)
}

// Skipped is a labeled pull request left out of the nightly build, and why.
type Skipped struct {
	Candidate
	Reason string
}

type build struct {
	included []Candidate
	skipped  []Skipped
}

// Nightly rebuilds the nightly branch and moves the nightly formula to it, or with dryRun says what it would do.
func Nightly(env NightlyEnv, out io.Writer, dryRun bool) error {
	labeled, err := env.Candidates.Labeled()
	if err != nil {
		return err
	}
	candidates, unsigned := signedOff(labeled)
	base, err := env.Workspace.Head()
	if err != nil {
		return err
	}
	published, err := env.Tap.Read(NightlyFormulaPath)
	if err != nil {
		return err
	}
	publishedTree, err := treeOf(env.Workspace, PublishedCommit(published))
	if err != nil {
		return err
	}

	b, err := mergeAll(env.Workspace, base, candidates, nil)
	if err != nil {
		return err
	}
	unchanged, err := sameTree(env.Workspace, publishedTree)
	if err != nil {
		return err
	}
	if !unchanged {
		failed, err := env.Checker.Check()
		if err != nil {
			return err
		}
		if failed != "" && len(b.included) == 0 {
			return mainFails(failed)
		}
		if failed != "" {
			if b, err = blame(env, base, candidates); err != nil {
				return err
			}
			if unchanged, err = sameTree(env.Workspace, publishedTree); err != nil {
				return err
			}
		}
	}
	b.skipped = append(unsigned, b.skipped...)
	if unchanged {
		w := &reportWriter{w: out}
		w.build(b)
		w.printf("nothing new for nightly: the formula already builds this tree\n")
		return w.err
	}

	commit, err := env.Workspace.Head()
	if err != nil {
		return err
	}
	tag, err := env.Workspace.LatestTag()
	if err != nil {
		return err
	}
	version := NightlyVersion(tag, env.Now(), commit)
	return publishNightly(env, out, b, nightlyNotes(b, base, tag), commit, version, dryRun)
}

// signedOff splits the labeled pull requests into the ones whose head is
// signed off and the rest, which no nightly merges or runs.
func signedOff(labeled []Candidate) (signed []Candidate, unsigned []Skipped) {
	for _, c := range labeled {
		if c.SignedOff {
			signed = append(signed, c)
			continue
		}
		unsigned = append(unsigned, Skipped{c, "no signoff on " + c.shortHead()})
	}
	return signed, unsigned
}

func treeOf(ws Workspace, commit string) (string, error) {
	if commit == "" {
		return "", nil
	}
	return ws.Tree(commit)
}

func sameTree(ws Workspace, publishedTree string) (bool, error) {
	if publishedTree == "" {
		return false, nil
	}
	head, err := ws.Head()
	if err != nil {
		return false, err
	}
	tree, err := ws.Tree(head)
	return tree == publishedTree, err
}

func mergeAll(ws Workspace, base string, candidates []Candidate, checkEach Checker) (build, error) {
	var b build
	if err := ws.Reset(base); err != nil {
		return b, err
	}
	for _, c := range candidates {
		before, err := ws.Head()
		if err != nil {
			return b, err
		}
		conflicts, err := ws.Merge(c)
		if err != nil {
			return b, err
		}
		if len(conflicts) > 0 {
			b.skipped = append(b.skipped, Skipped{c, "conflicts in " + strings.Join(conflicts, ", ")})
			continue
		}
		if checkEach != nil {
			failed, err := checkEach.Check()
			if err != nil {
				return b, err
			}
			if failed != "" {
				if err := ws.Reset(before); err != nil {
					return b, err
				}
				b.skipped = append(b.skipped, Skipped{c, "checks failed: " + failed})
				continue
			}
		}
		b.included = append(b.included, c)
	}
	return b, nil
}

// blame runs when main with every candidate fails the checks: it checks main alone,
// then adds the candidates back one at a time, leaving out each that fails.
func blame(env NightlyEnv, base string, candidates []Candidate) (build, error) {
	if err := env.Workspace.Reset(base); err != nil {
		return build{}, err
	}
	failed, err := env.Checker.Check()
	if err != nil {
		return build{}, err
	}
	if failed != "" {
		return build{}, mainFails(failed)
	}
	return mergeAll(env.Workspace, base, candidates, env.Checker)
}

func mainFails(failed string) error {
	return fmt.Errorf("main fails the checks on its own (%s), so there is no nightly to build", failed)
}

func publishNightly(env NightlyEnv, out io.Writer, b build, notes, commit, version string, dryRun bool) error {
	url := CommitArchiveURL(commit)
	sha256 := "<sha256 of " + url + " once it is pushed>"
	stable, err := env.Tap.Read(FormulaPath)
	if err != nil {
		return err
	}
	stableWithConflict, err := WithNightlyConflict(stable)
	if err != nil {
		return err
	}

	if !dryRun {
		if err := env.Workspace.Push(commit); err != nil {
			return err
		}
		if sha256, err = env.ArchiveSHA256(url); err != nil {
			return fmt.Errorf("%s is pushed but the formula still installs the last nightly: %w", NightlyBranch, err)
		}
	}
	files := map[string]string{NightlyFormulaPath: NightlyFormula(commit, version, sha256)}
	if stableWithConflict != stable {
		files[FormulaPath] = stableWithConflict
	}

	w := &reportWriter{w: out}
	if dryRun {
		w.printf("would force-push %s to origin %s\n", commit, NightlyBranch)
		for _, path := range []string{NightlyFormulaPath, FormulaPath} {
			if text, ok := files[path]; ok {
				w.printf("would write %s in %s:\n\n%s\n", path, TapRepo, text)
			}
		}
		w.printf("would replace the GitHub release %s with %q:\n\n%s\n", NightlyTag, "Nightly "+version, notes)
	} else {
		if err := env.Tap.Publish(files, "agent-inbox-nightly "+version); err != nil {
			return fmt.Errorf("%s is pushed but the formula still installs the last nightly: %w", NightlyBranch, err)
		}
		w.printf("%s now installs %s\n", TapRepo, version)
		url, err := env.Releases.Replace(NightlyTag, commit, "Nightly "+version, notes)
		if err != nil {
			return fmt.Errorf("%s is out but has no GitHub release: %w", version, err)
		}
		w.printf("%s\n\n", url)
	}
	w.build(b)
	w.printf("commit:  %s\nversion: %s\n", commit, version)
	w.switching()
	return w.err
}

type reportWriter struct {
	w   io.Writer
	err error
}

func (r *reportWriter) printf(format string, args ...any) {
	if r.err == nil {
		_, r.err = fmt.Fprintf(r.w, format, args...)
	}
}

func (r *reportWriter) build(b build) {
	if len(b.included) == 0 {
		r.printf("in:      main only\n")
	}
	for i, c := range b.included {
		label := "in:      "
		if i > 0 {
			label = "         "
		}
		r.printf("%s#%d %s (%s) by %s at %s\n", label, c.Number, c.Title, c.Branch, c.Author, c.shortHead())
	}
	for _, s := range b.skipped {
		r.printf("skipped: #%d %s (%s): %s\n", s.Number, s.Title, s.Branch, s.Reason)
	}
}

func (r *reportWriter) switching() {
	r.printf("\nto nightly: brew unlink agent-inbox && brew install jordanbyron/tap/agent-inbox-nightly\n")
	r.printf("to stable:  brew unlink agent-inbox-nightly && brew link agent-inbox\n")
}
