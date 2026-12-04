package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ReplyFinder reads the last thing an agent said in a conversation, from
// the files its harness keeps. A terminal shows only one screen of it.
type ReplyFinder interface {
	// FindReply returns the agent's reply to the latest turn, and false
	// when it has not finished one.
	FindReply(ctx context.Context, q ReplyQuery) (string, bool, error)
}

// ReplyQuery names the conversation to read, and the home directory that
// holds the harness's files.
type ReplyQuery struct {
	Home      string
	SessionID string
}

// ClaudeReplies reads the reply from a Claude Code transcript, under
// ~/.claude/projects/<the directory, encoded>/<session id>.jsonl.
type ClaudeReplies struct{}

type claudeLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		StopReason string `json:"stop_reason"`
		// Content is a string on the line for a typed prompt.
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// FindReply returns the text Claude wrote since the last user or tool
// line, once it has ended its turn. Claude Code writes each block of a
// reply as an assistant line of its own, the last with stop_reason
// end_turn. Seen with Claude Code 2.1.336 on 2026-12-03.
func (ClaudeReplies) FindReply(_ context.Context, q ReplyQuery) (string, bool, error) {
	if q.SessionID == "" {
		return "", false, nil
	}
	paths, err := filepath.Glob(filepath.Join(q.Home, ".claude", "projects", "*", q.SessionID+".jsonl"))
	if err != nil || len(paths) == 0 {
		return "", false, err
	}
	var texts []string
	ended := false
	err = eachLine(paths[0], func(raw []byte) {
		if !bytes.Contains(raw, []byte(`"type":"assistant"`)) && !bytes.Contains(raw, []byte(`"type":"user"`)) {
			return
		}
		var line claudeLine
		if json.Unmarshal(raw, &line) != nil || line.IsSidechain {
			return
		}
		switch line.Type {
		case "user":
			texts, ended = nil, false
		case "assistant":
			var blocks []claudeBlock
			_ = json.Unmarshal(line.Message.Content, &blocks)
			for _, block := range blocks {
				if block.Type == "text" {
					texts = append(texts, block.Text)
				}
			}
			ended = line.Message.StopReason == "end_turn"
		}
	})
	if err != nil {
		return "", false, fmt.Errorf("reading the Claude transcript: %w", err)
	}
	reply := strings.TrimSpace(strings.Join(texts, "\n\n"))
	return reply, ended && reply != "", nil
}

// CodexReplies reads the reply from a Codex rollout, under
// ~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<session id>.jsonl.
type CodexReplies struct{}

type rolloutEvent struct {
	Type    string `json:"type"`
	Payload struct {
		Type             string `json:"type"`
		LastAgentMessage string `json:"last_agent_message"`
	} `json:"payload"`
}

// FindReply returns the last_agent_message of the rollout's latest
// task_complete event. Seen with Codex 0.165.0 on 2026-12-03.
func (CodexReplies) FindReply(_ context.Context, q ReplyQuery) (string, bool, error) {
	if q.SessionID == "" {
		return "", false, nil
	}
	paths, err := filepath.Glob(filepath.Join(q.Home, ".codex", "sessions", "*", "*", "*", "rollout-*-"+q.SessionID+".jsonl"))
	if err != nil || len(paths) == 0 {
		return "", false, err
	}
	reply := ""
	err = eachLine(paths[0], func(raw []byte) {
		if !bytes.Contains(raw, []byte(`"task_complete"`)) {
			return
		}
		var event rolloutEvent
		if json.Unmarshal(raw, &event) == nil && event.Type == "event_msg" && event.Payload.Type == "task_complete" {
			reply = strings.TrimSpace(event.Payload.LastAgentMessage)
		}
	})
	if err != nil {
		return "", false, fmt.Errorf("reading the Codex rollout: %w", err)
	}
	return reply, reply != "", nil
}

func eachLine(path string, fn func(line []byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			fn(line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
