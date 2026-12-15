package release

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/upgrade"
)

// FormulaPath is the stable formula in upgrade.TapRepo: brew install jordanbyron/tap/agent-inbox.
const FormulaPath = "Formula/agent-inbox.rb"

// repoURL is the program's repository on GitHub, whose tarballs the formulas build.
const repoURL = "https://github.com/jordanbyron/agent-inbox"

// ArchiveURL is the source tarball GitHub serves for tag, which the formula builds.
func ArchiveURL(tag string) string {
	return repoURL + "/archive/refs/tags/" + tag + ".tar.gz"
}

var (
	formulaURL    = regexp.MustCompile(`(?m)^(\s*url )"[^"]*"$`)
	formulaSHA256 = regexp.MustCompile(`(?m)^(\s*sha256 )"[^"]*"$`)
)

// BumpFormula points the formula's url and sha256 at a new release.
func BumpFormula(formula, url, sha256 string) (string, error) {
	if len(formulaURL.FindAllString(formula, -1)) != 1 || len(formulaSHA256.FindAllString(formula, -1)) != 1 {
		return "", fmt.Errorf("%s needs exactly one url and one sha256 line", FormulaPath)
	}
	formula = formulaURL.ReplaceAllString(formula, `${1}"`+url+`"`)
	return formulaSHA256.ReplaceAllString(formula, `${1}"`+sha256+`"`), nil
}

// UpdateTap pushes a commit to the tap that moves the formula to tag.
func UpdateTap(sh Shell, out io.Writer, tag string) error {
	sha256, err := ArchiveSHA256(sh, ArchiveURL(tag))
	if err != nil {
		return err
	}
	tap := NewShellTap(sh)
	defer tap.Close()
	formula, err := tap.Read(FormulaPath)
	if err != nil {
		return err
	}
	bumped, err := BumpFormula(formula, ArchiveURL(tag), sha256)
	if err != nil {
		return err
	}
	if err := tap.Publish(map[string]string{FormulaPath: bumped}, "agent-inbox "+tag); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s now installs %s\n", upgrade.TapRepo, tag)
	return err
}

// ArchiveSHA256 downloads the tarball at url and returns its sha256, as a formula declares it.
func ArchiveSHA256(sh Shell, url string) (string, error) {
	dir, err := os.MkdirTemp("", "agent-inbox-archive")
	if err != nil {
		return "", fmt.Errorf("making a directory for the tarball: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	tarball := filepath.Join(dir, "source.tar.gz")
	if _, err := sh.Run("curl", "--fail", "--silent", "--show-error", "--location", "--output", tarball, url); err != nil {
		return "", err
	}
	sum, err := sh.Run("shasum", "--algorithm", "256", tarball)
	if err != nil {
		return "", err
	}
	sha256, _, _ := strings.Cut(sum, " ")
	return sha256, nil
}

// ShellTap is a clone of the tap made with gh, so it pushes with the maintainer's own GitHub login.
type ShellTap struct {
	sh  Shell
	dir string
}

// NewShellTap clones the tap on first use; Close removes the clone.
func NewShellTap(sh Shell) *ShellTap {
	return &ShellTap{sh: sh}
}

func (t *ShellTap) clone() (string, error) {
	if t.dir != "" {
		return filepath.Join(t.dir, "tap"), nil
	}
	dir, err := os.MkdirTemp("", "agent-inbox-tap")
	if err != nil {
		return "", fmt.Errorf("making a directory for the tap: %w", err)
	}
	t.dir = dir
	tap := filepath.Join(dir, "tap")
	if _, err := t.sh.Run("gh", "repo", "clone", upgrade.TapRepo, tap, "--", "--quiet", "--depth=1"); err != nil {
		return "", err
	}
	return tap, nil
}

// Read returns the file at path in the tap, or "" when the tap has none.
func (t *ShellTap) Read(path string) (string, error) {
	tap, err := t.clone()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(tap, path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s from the tap: %w", path, err)
	}
	return string(data), nil
}

// Publish writes files, keyed by path, into the tap and pushes them as one commit.
func (t *ShellTap) Publish(files map[string]string, message string) error {
	tap, err := t.clone()
	if err != nil {
		return err
	}
	for path, text := range files {
		if err := os.WriteFile(filepath.Join(tap, path), []byte(text), 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
	}
	for _, args := range [][]string{
		{"-C", tap, "add", "--all"},
		{"-C", tap, "commit", "--quiet", "--message", message},
		{"-C", tap, "push", "--quiet"},
	} {
		if _, err := t.sh.Run("git", args...); err != nil {
			return err
		}
	}
	return nil
}

// Close removes the clone.
func (t *ShellTap) Close() {
	if t.dir != "" {
		_ = os.RemoveAll(t.dir)
	}
}
