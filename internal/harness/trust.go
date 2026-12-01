package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// WorktreeTrust carries folder trust from a repository root to worktrees made
// from it across harnesses that store per-directory trust (currently agy's
// ~/.gemini/antigravity-cli/settings.json).
type WorktreeTrust struct {
	Home string
}

// Trust adds wt to each harness's trusted folders whose settings already trust
// root. Missing settings files, untrusted roots and already-trusted worktrees
// are left untouched.
func (t WorktreeTrust) Trust(_ context.Context, root, wt string) error {
	if t.Home == "" || root == "" || wt == "" {
		return nil
	}
	return trustAgyWorktree(agySettingsPath(t.Home), root, wt)
}

// Untrust removes wt from each harness's trusted folders. Missing settings
// files and unlisted worktrees are left untouched.
func (t WorktreeTrust) Untrust(_ context.Context, wt string) error {
	if t.Home == "" || wt == "" {
		return nil
	}
	return untrustAgyWorktree(agySettingsPath(t.Home), wt)
}

// agy matches trustedWorkspaces by exact path, so a worktree under a trusted
// repository would otherwise stop on a trust prompt at startup.
func agySettingsPath(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

func trustAgyWorktree(path, root, wt string) error {
	raw, workspaces, ok, err := readAgyTrusted(path)
	if err != nil || !ok {
		return err
	}
	if !containsDir(workspaces, root) || containsDir(workspaces, wt) {
		return nil
	}
	workspaces = append(workspaces, filepath.Clean(wt))
	return writeAgyTrusted(path, raw, workspaces)
}

func untrustAgyWorktree(path, wt string) error {
	raw, workspaces, ok, err := readAgyTrusted(path)
	if err != nil || !ok {
		return err
	}
	kept := make([]string, 0, len(workspaces))
	for _, dir := range workspaces {
		if !sameDir(dir, wt) {
			kept = append(kept, dir)
		}
	}
	if len(kept) == len(workspaces) {
		return nil
	}
	return writeAgyTrusted(path, raw, kept)
}

func readAgyTrusted(path string) (raw map[string]json.RawMessage, workspaces []string, ok bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("reading %s: %w", path, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, false, fmt.Errorf("reading %s: %w", path, err)
	}
	entry, exists := raw["trustedWorkspaces"]
	if !exists || bytes.Equal(bytes.TrimSpace(entry), []byte("null")) {
		return nil, nil, false, nil
	}
	if err := json.Unmarshal(entry, &workspaces); err != nil {
		return nil, nil, false, fmt.Errorf("reading trustedWorkspaces in %s: %w", path, err)
	}
	return raw, workspaces, true, nil
}

func writeAgyTrusted(path string, raw map[string]json.RawMessage, workspaces []string) error {
	if len(workspaces) == 0 {
		delete(raw, "trustedWorkspaces")
	} else {
		encoded, err := json.Marshal(workspaces)
		if err != nil {
			return fmt.Errorf("encoding trustedWorkspaces for %s: %w", path, err)
		}
		raw["trustedWorkspaces"] = encoded
	}
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding %s: %w", path, err)
	}
	data = append(data, '\n')
	return writeFileAtomically(path, data)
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
