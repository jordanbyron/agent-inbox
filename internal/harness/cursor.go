package harness

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CursorSessions finds a Cursor CLI chat in ~/.cursor/chats/<md5(cwd)>/<id>/meta.json.
type CursorSessions struct{}

type cursorChatMeta struct {
	CreatedAtMs int64  `json:"createdAtMs"`
	Title       string `json:"title"`
	Cwd         string `json:"cwd"`
	IsSubagent  bool   `json:"isSubagent"`
}

// FindSessionID returns the id of the newest non-subagent chat in q.Dir
// created at or after q.Began.
func (CursorSessions) FindSessionID(_ context.Context, q SessionQuery) (string, bool, error) {
	if q.Home == "" || q.Dir == "" {
		return "", false, nil
	}
	// Record.Began holds whole seconds; a chat created in that same second
	// may carry milliseconds slightly before a sub-second Began.
	since := q.Began.Truncate(time.Second)

	if id := findCursorChat(cursorHashMetaPaths(q.Home, q.Dir), q.Dir, since); id != "" {
		return id, true, nil
	}

	// Fall back to scanning every workspace hash when meta.json recorded a
	// differently spelled path (for instance through a symlink).
	all, err := filepath.Glob(cursorMetaPath(q.Home, "*", "*"))
	if err != nil {
		return "", false, fmt.Errorf("listing Cursor sessions: %w", err)
	}
	id := findCursorChat(all, q.Dir, since)
	return id, id != "", nil
}

func cursorHashMetaPaths(home, dir string) []string {
	hashes := []string{md5Hex(filepath.Clean(dir))}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		if h := md5Hex(filepath.Clean(resolved)); !slices.Contains(hashes, h) {
			hashes = append(hashes, h)
		}
	}
	var paths []string
	for _, h := range hashes {
		matches, err := filepath.Glob(cursorMetaPath(home, h, "*"))
		if err == nil {
			paths = append(paths, matches...)
		}
	}
	return paths
}

func findCursorChat(paths []string, dir string, since time.Time) string {
	var newestID string
	var newestAt time.Time
	for _, path := range paths {
		meta, ok := readCursorMeta(path)
		if !ok || meta.IsSubagent || meta.Cwd == "" || !sameDir(meta.Cwd, dir) {
			continue
		}
		created := time.UnixMilli(meta.CreatedAtMs)
		if created.Before(since) {
			continue
		}
		if newestID == "" || created.After(newestAt) {
			newestID = filepath.Base(filepath.Dir(path))
			newestAt = created
		}
	}
	return newestID
}

func readCursorMeta(path string) (cursorChatMeta, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cursorChatMeta{}, false
	}
	var meta cursorChatMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return cursorChatMeta{}, false
	}
	return meta, meta.CreatedAtMs > 0
}

// cursorMetaPath is where Cursor keeps a chat's meta.json, under the md5Hex
// of its workspace cwd and then the chat id. Either may be "*" to glob.
func cursorMetaPath(home, cwdHash, chatID string) string {
	return filepath.Join(home, ".cursor", "chats", cwdHash, chatID, "meta.json")
}

// Cursor keys ~/.cursor/chats directories by the hex MD5 of the workspace cwd.
func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// CursorTitles reads a Cursor chat's title from its meta.json under
// ~/.cursor/chats/*/<session id>/meta.json.
type CursorTitles struct{}

// FindTitle returns the title Cursor gave the chat, and false when it has none.
func (CursorTitles) FindTitle(_ context.Context, q TitleQuery) (string, bool, error) {
	if !safeSessionID(q.SessionID) || q.Home == "" {
		return "", false, nil
	}
	paths, err := filepath.Glob(cursorMetaPath(q.Home, "*", q.SessionID))
	if err != nil {
		return "", false, fmt.Errorf("finding Cursor chat metadata: %w", err)
	}
	for _, path := range paths {
		if meta, ok := readCursorMeta(path); ok && meta.Title != "" {
			return meta.Title, true, nil
		}
	}
	return "", false, nil
}

// CursorStatus infers OSC 7501 status records from Cursor's on-disk JSONL
// transcripts under ~/.cursor/projects/*/agent-transcripts/<id>/<id>.jsonl.
type CursorStatus struct{}

type cursorTranscriptLine struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Error   string `json:"error"`
	Role    string `json:"role"`
	Message struct {
		Content []cursorContent `json:"content"`
	} `json:"message"`
}

type cursorContent struct {
	Type  string          `json:"type"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type cursorAskQuestionInput struct {
	Title     string `json:"title"`
	Questions []struct {
		Prompt string `json:"prompt"`
	} `json:"questions"`
}

// FindStatus reads the tail of the chat's transcript (and any subagent
// transcripts beside it) to infer working, done, idle, blocked or error.
func (CursorStatus) FindStatus(ctx context.Context, q StatusQuery) ([]StatusRecord, error) {
	if q.Home == "" {
		return nil, nil
	}
	sessionID := q.SessionID
	if sessionID == "" {
		var ok bool
		var err error
		sessionID, ok, err = CursorSessions{}.FindSessionID(ctx, SessionQuery{
			Home:  q.Home,
			Dir:   q.Dir,
			Began: q.Began,
		})
		if err != nil || !ok {
			return nil, err
		}
	}
	if !safeSessionID(sessionID) {
		return nil, nil
	}
	paths, err := filepath.Glob(filepath.Join(q.Home, ".cursor", "projects", "*", "agent-transcripts", sessionID, sessionID+".jsonl"))
	if err != nil {
		return nil, fmt.Errorf("finding Cursor transcript: %w", err)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	transcriptPath := paths[0]
	raw, err := readLastLine(transcriptPath)
	if err != nil {
		return nil, fmt.Errorf("reading Cursor transcript: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	root, err := parseCursorStatusLine(raw)
	if err != nil {
		return nil, fmt.Errorf("parsing Cursor transcript: %w", err)
	}
	records := []StatusRecord{root}
	records = append(records, activeCursorSubagents(filepath.Dir(transcriptPath))...)
	return records, nil
}

func parseCursorStatusLine(raw []byte) (StatusRecord, error) {
	var line cursorTranscriptLine
	if err := json.Unmarshal(raw, &line); err != nil {
		return StatusRecord{}, err
	}
	if line.Type == "turn_ended" {
		switch line.Status {
		case "error":
			return StatusRecord{State: "error", Msg: line.Error}, nil
		case "success":
			return StatusRecord{State: "done"}, nil
		default:
			return StatusRecord{State: "idle"}, nil
		}
	}
	if line.Role == "assistant" {
		if msg, asking := trailingAskQuestion(line.Message.Content); asking {
			return StatusRecord{State: "blocked", Kind: "question", Msg: msg}, nil
		}
	}
	return StatusRecord{State: "working"}, nil
}

func trailingAskQuestion(content []cursorContent) (string, bool) {
	for _, c := range slices.Backward(content) {
		if c.Type != "tool_use" {
			continue
		}
		if c.Name != "AskQuestion" {
			return "", false
		}
		var input cursorAskQuestionInput
		if json.Unmarshal(c.Input, &input) == nil {
			prompt := ""
			if len(input.Questions) > 0 {
				prompt = input.Questions[0].Prompt
			}
			return strings.TrimSpace(cmp.Or(input.Title, prompt)), true
		}
		return "", true
	}
	return "", false
}

func activeCursorSubagents(transcriptDir string) []StatusRecord {
	paths, err := filepath.Glob(filepath.Join(transcriptDir, "subagents", "*.jsonl"))
	if err != nil || len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	var out []StatusRecord
	for _, path := range paths {
		raw, err := readLastLine(path)
		if err != nil || len(raw) == 0 {
			continue
		}
		var line cursorTranscriptLine
		if json.Unmarshal(raw, &line) != nil || line.Type == "turn_ended" {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		out = append(out, StatusRecord{ID: id, State: "working"})
	}
	return out
}

func safeSessionID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\*?[]`)
}

// readLastLine returns the last non-empty line of path without reading the
// whole file when it is large.
func readLastLine(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}

	const startChunk int64 = 8 << 10
	for chunk := startChunk; ; chunk *= 2 {
		offset := max(size-chunk, 0)
		buf := make([]byte, size-offset)
		if _, err := io.ReadFull(io.NewSectionReader(f, offset, int64(len(buf))), buf); err != nil {
			return nil, err
		}
		trimmed := bytes.TrimRight(buf, " \t\r\n")
		if len(trimmed) == 0 {
			if offset == 0 {
				return nil, nil
			}
			continue
		}
		if _, after, ok := bytes.CutLast(trimmed, []byte{'\n'}); ok {
			return bytes.TrimSpace(after), nil
		}
		if offset == 0 {
			return bytes.TrimSpace(trimmed), nil
		}
	}
}
