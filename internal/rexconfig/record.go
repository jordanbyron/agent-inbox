package rexconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Notice is an install agent-inbox made unasked, for the user to be told
// of once.
type Notice struct {
	// Migrated is whether it replaced a pasted snippet.
	Migrated bool `json:"migrated,omitempty"`
	// Backup is the copy kept of the init.lua it changed, if there was one.
	Backup string `json:"backup,omitempty"`
}

// record is what agent-inbox remembers about Rex's config between runs.
type record struct {
	// Declined is set by an uninstall, so that nothing installs unasked
	// again until the user installs.
	Declined bool    `json:"declined,omitempty"`
	Notice   *Notice `json:"notice,omitempty"`
}

func (i Installer) remembered() record {
	var r record
	if data, err := os.ReadFile(i.Record); err == nil {
		// A file that can't be read is one that remembers nothing.
		_ = json.Unmarshal(data, &r)
	}
	return r
}

func (i Installer) remember(r record) error {
	if i.Record == "" {
		return nil
	}
	if r == (record{}) {
		if err := os.Remove(i.Record); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("writing %s: %w", i.Record, err)
		}
		return nil
	}
	data, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("writing %s: %w", i.Record, err)
	}
	if err := os.MkdirAll(filepath.Dir(i.Record), 0o700); err != nil {
		return fmt.Errorf("writing %s: %w", i.Record, err)
	}
	return replaceFile(i.Record, string(data)+"\n")
}

// Notice is the unasked install the user has yet to be told of, if any.
func (i Installer) Notice() (Notice, bool) {
	r := i.remembered()
	if r.Notice == nil {
		return Notice{}, false
	}
	return *r.Notice, true
}

// Dismiss forgets the notice, once the user has seen it.
func (i Installer) Dismiss() error {
	r := i.remembered()
	r.Notice = nil
	return i.remember(r)
}
