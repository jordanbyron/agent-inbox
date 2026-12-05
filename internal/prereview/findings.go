package prereview

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

const (
	findingsDir  = ".agent-inbox"
	findingsFile = "pre-review.md"
)

// FindingsPath is where the findings of the latest pre-review of the
// agent working in dir are kept. It is inside dir because a harness asks
// before it reads a file anywhere else: Claude Code 2.1.336 stopped on
// "approve Read" for one in the state directory, on 2026-12-03.
func FindingsPath(dir string) string {
	return filepath.Join(dir, findingsDir, findingsFile)
}

// WriteFindings keeps the reviewer's reply as the findings for the agent
// working in dir. The file is excluded from git status, so it leaves the
// worktree clean.
func WriteFindings(ctx context.Context, git worktree.Git, dir, reply string) error {
	path := FindingsPath(dir)
	if err := worktree.Exclude(ctx, git, dir, findingsDir+"/"); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(reply+"\n"), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// ReadFindings returns the findings for the agent working in dir, and
// false when it has none.
func ReadFindings(dir string) (string, bool, error) {
	data, err := os.ReadFile(FindingsPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading the findings: %w", err)
	}
	return string(data), true, nil
}

// RemoveFindings deletes the findings for the agent working in dir, if it
// has any.
func RemoveFindings(dir string) error {
	err := os.Remove(FindingsPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
