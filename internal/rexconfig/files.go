package rexconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// lock holds a lock on dir until unlock, so two agent-inbox processes take
// turns at the files in it. With no dir there is nothing to take turns at,
// unless makeDir has it made.
func lock(dir string, makeDir bool) (unlock func(), err error) {
	if makeDir {
		if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: a config directory, as Rex makes it
			return nil, fmt.Errorf("making %s: %w", dir, err)
		}
	}
	handle, err := os.Open(dir) //nolint:gosec // G304: the directory Rex names
	if errors.Is(err, fs.ErrNotExist) {
		return func() {}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", dir, err)
	}
	if err := unix.Flock(int(handle.Fd()), unix.LOCK_EX); err != nil { //nolint:gosec // G115: a file descriptor fits an int
		_ = handle.Close()
		return nil, fmt.Errorf("locking %s: %w", dir, err)
	}
	return func() { _ = handle.Close() }, nil
}

// replaceFile swaps in text as the whole of the file at path, which keeps
// its mode. A symlink stays one: the file it names is the one replaced, as
// an init.lua kept in a dotfiles repository needs.
func replaceFile(path, text string) error {
	target, mode := path, fs.FileMode(0o644)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("writing %s: %w", path, err)
	} else if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("writing %s: it is a symlink to a file that isn't there", path)
	}
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".agent-inbox-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	_, err = tmp.WriteString(text)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
