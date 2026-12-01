package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// AgyTrust is agy's list of trusted folders, trustedWorkspaces in
// ~/.gemini/antigravity-cli/settings.json. agy matches it by exact path, so
// a worktree under a trusted repository still stops on its trust prompt.
type AgyTrust struct{}

// Trusts reports whether agy's settings list dir. A missing settings file
// trusts nothing.
func (AgyTrust) Trusts(home, dir string) (bool, error) {
	settings, err := readAgySettings(home)
	if err != nil {
		return false, err
	}
	return containsDir(settings.workspaces, dir), nil
}

// Trust adds dir to agy's trusted folders, creating the settings file when
// agy has not written one yet.
func (AgyTrust) Trust(home, dir string) error {
	settings, err := readAgySettings(home)
	if err != nil {
		return err
	}
	if containsDir(settings.workspaces, dir) {
		return nil
	}
	settings.workspaces = append(settings.workspaces, filepath.Clean(dir))
	return settings.write()
}

// Untrust removes dir from agy's trusted folders. A missing settings file
// or an unlisted dir is left alone.
func (AgyTrust) Untrust(home, dir string) error {
	settings, err := readAgySettings(home)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(settings.workspaces), func(listed string) bool {
		return sameDir(listed, dir)
	})
	if len(kept) == len(settings.workspaces) {
		return nil
	}
	settings.workspaces = kept
	return settings.write()
}

// agySettings is agy's settings.json, kept whole so that writing back the
// trusted folders leaves every other setting as agy wrote it.
type agySettings struct {
	path       string
	raw        map[string]json.RawMessage
	workspaces []string
}

func readAgySettings(home string) (agySettings, error) {
	s := agySettings{
		path: filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"),
		raw:  map[string]json.RawMessage{},
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("reading %s: %w", s.path, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(data, &s.raw); err != nil {
		return s, fmt.Errorf("reading %s: %w", s.path, err)
	}
	if s.raw == nil {
		s.raw = map[string]json.RawMessage{}
	}
	entry, ok := s.raw["trustedWorkspaces"]
	if !ok || bytes.Equal(bytes.TrimSpace(entry), []byte("null")) {
		return s, nil
	}
	if err := json.Unmarshal(entry, &s.workspaces); err != nil {
		return s, fmt.Errorf("reading trustedWorkspaces in %s: %w", s.path, err)
	}
	return s, nil
}

func (s agySettings) write() error {
	if len(s.workspaces) == 0 {
		delete(s.raw, "trustedWorkspaces")
	} else {
		encoded, err := json.Marshal(s.workspaces)
		if err != nil {
			return fmt.Errorf("encoding trustedWorkspaces for %s: %w", s.path, err)
		}
		s.raw["trustedWorkspaces"] = encoded
	}
	data, err := json.MarshalIndent(s.raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding %s: %w", s.path, err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("writing %s: %w", s.path, err)
	}
	return writeFileAtomically(s.path, append(data, '\n'))
}

// writeFileAtomically replaces path in one step with mode 0600, matching how
// agy writes settings.json.
func writeFileAtomically(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

func containsDir(dirs []string, target string) bool {
	return slices.ContainsFunc(dirs, func(dir string) bool {
		return sameDir(dir, target)
	})
}
