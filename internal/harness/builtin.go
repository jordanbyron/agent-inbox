package harness

var efforts = []string{"default", "low", "medium", "high", "xhigh", "max"}

// Builtins returns the harnesses agent-inbox ships, each checked against its
// harness's --help.
func Builtins() Set {
	return Set{
		{
			Name: "claude",
			App:  "claude-code",
			Start: []string{
				"claude", "--session-id", "{session_id}", "--name", "{name}",
				"--model", "{model}", "--effort", "{effort}",
				"--permission-mode", "{permissions}", "--", "{prompt}",
			},
			Resume:   []string{"claude", "--resume", "{session_id}"},
			Mention:  "@{path}",
			Commands: []string{"~/.claude/skills", "~/.claude/commands"},
			Choices: Choices{
				Model:       []string{"default", "fable", "opus", "sonnet", "haiku"},
				Effort:      efforts,
				Permissions: []string{"default", "acceptEdits", "auto", "plan", "bypassPermissions"},
			},
			ReviewPermissions: "plan",
			Titles:            ClaudeTitles{},
			Replies:           ClaudeReplies{},
			Defaults:          ClaudeDefaults{},
			Models:            ClaudeModels{},
		},
		{
			Name: "codex",
			App:  "codex",
			// Codex has no effort flag, so effort goes in as a config
			// override. Each permissions choice sets both the sandbox and
			// the approval policy, as claude-inbox did.
			Start: []string{
				"codex", "--model", "{model}", "-c", "model_reasoning_effort={effort}",
				"--sandbox", "{permissions}", "--", "{prompt}",
			},
			PermissionArgs: map[string][]string{
				"read-only":          {"--sandbox", "read-only", "--ask-for-approval", "on-request"},
				"workspace-write":    {"--sandbox", "workspace-write", "--ask-for-approval", "on-request"},
				"danger-full-access": {"--sandbox", "danger-full-access", "--ask-for-approval", "never"},
			},
			Resume:       []string{"codex", "resume", "{session_id}"},
			ResumeLatest: []string{"codex", "resume", "--last"},
			Mention:      "{path}",
			Commands:     []string{"~/.codex/skills", "~/.codex/prompts"},
			Choices: Choices{
				Model:       []string{"default", "gpt-6-luna", "gpt-5.6-terra", "gpt-5.6-luna"},
				Effort:      efforts,
				Permissions: []string{"default", "read-only", "workspace-write", "danger-full-access"},
			},
			ReviewPermissions: "read-only",
			Sessions:          CodexSessions{},
			Replies:           CodexReplies{},
			Defaults:          CodexDefaults{},
		},
		{
			Name: "agy",
			App:  "antigravity",
			Start: []string{
				"agy", "--model", "{model}", "--effort", "{effort}",
				"--mode", "{permissions}", "--prompt-interactive", "{prompt}",
			},
			Resume:       []string{"agy", "--conversation", "{session_id}"},
			ResumeLatest: []string{"agy", "--continue"},
			Mention:      "{path}",
			Commands:     []string{"~/.gemini/config/skills"},
			Choices: Choices{
				Model:       []string{"default"},
				Effort:      efforts,
				Permissions: []string{"default", "accept-edits", "auto", "plan"},
			},
			ReviewPermissions: "plan",
			Sessions:          AgySessions{},
			Trust:             AgyTrust{},
		},
		{
			Name: "cursor",
			App:  "cursor",
			// Taken from Cursor's CLI docs, not its --help: it wasn't
			// installed when this was written. Cursor has no effort flag,
			// and its --mode and --force each stand for a permissions choice.
			Start: []string{
				"cursor-agent", "--model", "{model}", "--mode", "{permissions}", "--", "{prompt}",
			},
			PermissionArgs: map[string][]string{
				"plan":  {"--mode", "plan"},
				"ask":   {"--mode", "ask"},
				"force": {"--force"},
			},
			Resume:       []string{"cursor-agent", "--resume", "{session_id}"},
			ResumeLatest: []string{"cursor-agent", "--continue"},
			Mention:      "@{path}",
			Commands:     []string{"~/.cursor/commands"},
			Choices: Choices{
				Model:       []string{"default"},
				Permissions: []string{"default", "plan", "ask", "force"},
			},
			ReviewPermissions: "ask",
		},
	}
}
