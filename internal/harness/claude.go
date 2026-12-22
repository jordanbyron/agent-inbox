package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ClaudeSessions finds a Claude Code session in the active session files
// under ~/.claude/sessions/<pid>.json, falling back to the transcripts
// under ~/.claude/projects/<encoded-dir>/*.jsonl for an exited session.
type ClaudeSessions struct{}

type claudeSessionFile struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	StartedAt int64  `json:"startedAt"`
}

// FindSessionID returns the session id for the running process q.PID when
// Claude recorded it, else the newest session in q.Dir at or after q.Began.
func (ClaudeSessions) FindSessionID(_ context.Context, q SessionQuery) (string, bool, error) {
	config := filepath.Join(q.Home, ".claude")
	if q.PID > 0 {
		path := filepath.Join(config, "sessions", strconv.Itoa(q.PID)+".json")
		if s, ok := readClaudeSession(path); ok && (q.Dir == "" || s.Cwd == "" || sameDir(s.Cwd, q.Dir)) {
			return s.SessionID, true, nil
		}
	}
	if q.Dir == "" {
		return "", false, nil
	}
	if id, ok, err := newestClaudeActive(config, q.Dir, q.Began); err != nil || ok {
		return id, ok, err
	}
	return newestClaudeTranscript(config, q.Dir, q.Began)
}

func newestClaudeActive(config, dir string, began time.Time) (string, bool, error) {
	paths, err := filepath.Glob(filepath.Join(config, "sessions", "*.json"))
	if err != nil {
		return "", false, fmt.Errorf("listing Claude sessions: %w", err)
	}
	var newest claudeSessionFile
	var newestTime time.Time
	for _, path := range paths {
		s, ok := readClaudeSession(path)
		if !ok || !sameDir(s.Cwd, dir) {
			continue
		}
		started := time.UnixMilli(s.StartedAt)
		if !began.IsZero() && started.Before(began) {
			continue
		}
		if newest.SessionID == "" || started.After(newestTime) {
			newest, newestTime = s, started
		}
	}
	return newest.SessionID, newest.SessionID != "", nil
}

func newestClaudeTranscript(config, dir string, began time.Time) (string, bool, error) {
	var dirs []string
	clean := filepath.Clean(dir)
	dirs = append(dirs, encodeClaudeDir(clean))
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != clean {
		dirs = append(dirs, encodeClaudeDir(resolved))
	}
	var bestID string
	var bestMod time.Time
	for _, encoded := range dirs {
		entries, err := os.ReadDir(filepath.Join(config, "projects", encoded))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			mod := info.ModTime()
			if !began.IsZero() && mod.Before(began) {
				continue
			}
			id := strings.TrimSuffix(entry.Name(), ".jsonl")
			if id != "" && (bestID == "" || mod.After(bestMod)) {
				bestID, bestMod = id, mod
			}
		}
	}
	return bestID, bestID != "", nil
}

// encodeClaudeDir matches Claude Code's project directory naming, turning
// every character outside [a-zA-Z0-9-] into '-'.
func encodeClaudeDir(dir string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return '-'
	}, dir)
}

func readClaudeSession(path string) (claudeSessionFile, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return claudeSessionFile{}, false
	}
	var s claudeSessionFile
	if err := json.Unmarshal(data, &s); err != nil {
		return claudeSessionFile{}, false
	}
	return s, s.SessionID != ""
}
