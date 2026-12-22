package harness

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Reader reads a harness's own files, never writing them.
type Reader interface {
	// ReadFile reads at most limit bytes from the start of the file.
	ReadFile(path string, limit int64) ([]byte, error)
	Glob(pattern string) ([]string, error)
}

// OSReader reads the real filesystem.
type OSReader struct{}

// ReadFile reads at most limit bytes from the start of path.
func (OSReader) ReadFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, limit))
}

// Glob lists the paths that match pattern.
func (OSReader) Glob(pattern string) ([]string, error) {
	return filepath.Glob(pattern)
}

// Where is where a harness keeps what decides its defaults.
type Where struct {
	Files  Reader
	Getenv func(string) string
	Home   string
	Dir    string
}

// Default is what a harness starts on when it is given no model or effort:
// a model as its settings name it, and an effort, each "" when it can't be
// told.
type Default struct {
	// ModelIDs resolves aliases in this directory, including explicit choices.
	ModelIDs map[string]string
	Model    string
	Effort   string
}

// Started is an agent agent-inbox started: the model it was asked for and
// the harness's id for the conversation.
type Started struct {
	Model     string
	SessionID string
}

// DefaultFinder reads a harness's settings for its Default. ids maps a
// model alias to the full id it stood for, where that is known.
type DefaultFinder interface {
	Default(w Where, ids map[string]string) Default
}

// ModelFinder resolves model aliases for display.
type ModelFinder interface {
	ModelIDs(w Where, started []Started) map[string]string
}

// DefaultIn is what the harness starts on in w.Dir with no model or effort
// given. Its own settings decide; the config's default_model and
// default_effort fill in only what they leave unsaid, since the settings are
// what the harness runs on.
func (r Harness) DefaultIn(w Where, ids map[string]string) Default {
	var d Default
	if r.Defaults != nil && w.Files != nil {
		d = r.Defaults.Default(w, ids)
	}
	d.Model = cmp.Or(d.Model, r.DefaultModel)
	d.Effort = cmp.Or(d.Effort, r.DefaultEffort)
	return d
}

// ModelIDs learns fallback versions from past starts, newest first.
func (r Harness) ModelIDs(w Where, started []Started) map[string]string {
	if r.Models == nil || w.Files == nil {
		return nil
	}
	return r.Models.ModelIDs(w, started)
}

var claudeID = regexp.MustCompile(`^claude-([a-z0-9-]+?)(?:-\d{8})?(?:\[[^\]]*\])?$`)

// ModelName names a model as a person reads it: a Claude id as its family
// and version, "opus 5.5", and an alias as the id it stood for when ids
// knows it. Anything else is left as written.
func ModelName(model string, ids map[string]string) string {
	model = cmp.Or(ids[model], model)
	m := claudeID.FindStringSubmatch(model)
	if m == nil {
		return model
	}
	var family, version []string
	for part := range strings.SplitSeq(m[1], "-") {
		if strings.Trim(part, "0123456789") == "" {
			version = append(version, part)
		} else {
			family = append(family, part)
		}
	}
	if len(family) == 0 {
		return model
	}
	return strings.TrimSpace(strings.Join(family, "-") + " " + strings.Join(version, "."))
}

// canonical is the name Claude Code keys modelSettings by: the full id
// without its date or [1m], or "" for an alias whose id isn't known.
func canonical(model string, ids map[string]string) string {
	id := cmp.Or(ids[model], model)
	if !claudeID.MatchString(id) {
		return ""
	}
	id, _, _ = strings.Cut(id, "[")
	return regexp.MustCompile(`-\d{8}$`).ReplaceAllString(id, "")
}

const settingsLimit = 1 << 20

// ClaudeDefaults reads Claude Code's settings files and environment, in
// the precedence its settings docs give.
type ClaudeDefaults struct{}

type claudeSettings struct {
	Model         string `json:"model"`
	EffortLevel   string `json:"effortLevel"`
	ModelSettings map[string]struct {
		EffortLevel string `json:"effortLevel"`
	} `json:"modelSettings"`
	Env  map[string]string `json:"env"`
	user bool
}

// Claude Code reads these managed settings files on macOS and Linux.
var claudeManagedDirs = []string{"/Library/Application Support/ClaudeCode", "/etc/claude-code"}

// Default reads the model and effort Claude Code starts on in w.Dir.
func (ClaudeDefaults) Default(w Where, ids map[string]string) Default {
	files, ok := claudeFiles(w)
	env := func(key string) string {
		if v := w.Getenv(key); v != "" {
			return v
		}
		for _, f := range slices.Backward(files) {
			if v := f.Env[key]; v != "" {
				return v
			}
		}
		return ""
	}
	resolved := claudeCatalog(w, claudeProvider(env))
	for alias, id := range ids {
		if resolved[alias] == "" {
			resolved[alias] = id
		}
	}
	for _, alias := range claudeAliases {
		if pin := env("ANTHROPIC_DEFAULT_" + strings.ToUpper(alias) + "_MODEL"); pin != "" {
			resolved[alias] = pin
		}
	}
	if !ok {
		return Default{ModelIDs: resolved}
	}
	model := env("ANTHROPIC_MODEL")
	for _, f := range slices.Backward(files) {
		model = cmp.Or(model, f.Model)
	}
	model = cmp.Or(model, env("ANTHROPIC_DEFAULT_MODEL"))
	effort := env("CLAUDE_CODE_EFFORT_LEVEL")
	if effort == "" {
		effort = claudeEffort(files, canonical(model, resolved))
	}
	if len(resolved) == 0 {
		resolved = nil
	}
	return Default{Model: model, Effort: effort, ModelIDs: resolved}
}

// A custom endpoint without a cloud provider uses the gateway targets.
func claudeProvider(env func(string) string) string {
	for _, provider := range []string{"bedrock", "vertex", "foundry", "anthropic_aws", "anthropic_google_cloud", "mantle"} {
		switch strings.ToLower(env("CLAUDE_CODE_USE_" + strings.ToUpper(provider))) {
		case "1", "true", "yes", "on":
			return provider
		}
	}
	if url := strings.TrimRight(env("ANTHROPIC_BASE_URL"), "/"); url != "" && url != "https://api.anthropic.com" {
		return "gateway"
	}
	return ""
}

// claudeEffort is the effort the highest file that sets one for the model
// gives it. A top-level effortLevel in the user file applies only to older
// models, which can't be told apart here, so it leaves the effort unknown.
func claudeEffort(files []claudeSettings, model string) string {
	for _, f := range slices.Backward(files) {
		if e := f.ModelSettings[model].EffortLevel; model != "" && e != "" {
			return e
		}
		if model == "" && len(f.ModelSettings) > 0 {
			return ""
		}
		if f.EffortLevel != "" {
			if f.user {
				return ""
			}
			return f.EffortLevel
		}
	}
	return ""
}

// claudeConfigDir is where Claude Code keeps its settings and transcripts:
// CLAUDE_CONFIG_DIR, or ~/.claude without it.
func claudeConfigDir(w Where) string {
	return cmp.Or(w.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(w.Home, ".claude"))
}

// claudeTranscripts globs for a session's transcript under a Claude Code
// config dir, in whichever project directory it was written.
func claudeTranscripts(config, sessionID string) string {
	return filepath.Join(config, "projects", "*", sessionID+".jsonl")
}

// claudeFiles are the settings files lowest precedence first: user,
// project, project local, managed. Managed drop-in files merge in an order
// not worth guessing at, so with any of them there is no answer.
func claudeFiles(w Where) ([]claudeSettings, bool) {
	config := claudeConfigDir(w)
	paths := []string{
		filepath.Join(config, "settings.json"),
		filepath.Join(w.Dir, ".claude", "settings.json"),
		filepath.Join(w.Dir, ".claude", "settings.local.json"),
	}
	for _, dir := range claudeManagedDirs {
		if drop, _ := w.Files.Glob(filepath.Join(dir, "managed-settings.d", "*.json")); len(drop) > 0 {
			return nil, false
		}
		paths = append(paths, filepath.Join(dir, "managed-settings.json"))
	}
	var files []claudeSettings
	for i, path := range paths {
		data, err := w.Files.ReadFile(path, settingsLimit)
		if err != nil {
			continue
		}
		var s claudeSettings
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		s.user = i == 0
		files = append(files, s)
	}
	return files, true
}

// ClaudeModels learns aliases from Claude Code transcripts.
type ClaudeModels struct{}

const (
	transcriptHead  = 256 << 10
	transcriptReads = 12
)

// Claude Code keeps a catalog per account. Use the most recently fetched
// one, since glob order says nothing about which account was used last.
func claudeCatalog(w Where, provider string) map[string]string {
	ids := map[string]string{}
	var newest int64
	paths, _ := w.Files.Glob(filepath.Join(claudeConfigDir(w), "cache", "model-catalog", "*-cc.json"))
	for _, path := range paths {
		data, err := w.Files.ReadFile(path, settingsLimit)
		if err != nil {
			continue
		}
		var cache struct {
			FetchedAt int64 `json:"fetchedAt"`
			Catalog   struct {
				Config struct {
					Targets map[string]struct {
						Default     string            `json:"default"`
						PerProvider map[string]string `json:"per_provider"`
					} `json:"provider_alias_targets"`
				} `json:"config"`
			} `json:"catalog"`
		}
		if json.Unmarshal(data, &cache) != nil || cache.FetchedAt <= newest {
			continue
		}
		targets := map[string]string{}
		for alias, target := range cache.Catalog.Config.Targets {
			if id := cmp.Or(target.PerProvider[provider], target.Default); claudeID.MatchString(id) {
				targets[alias] = id
			}
		}
		if len(targets) > 0 {
			ids, newest = targets, cache.FetchedAt
		}
	}
	return ids
}

// ModelIDs reads the first reply from the newest start of each alias.
func (ClaudeModels) ModelIDs(w Where, started []Started) map[string]string {
	ids := map[string]string{}
	config := claudeConfigDir(w)
	reads := 0
	for _, s := range started {
		if s.SessionID == "" || s.Model == "" || s.Model == "default" || ids[s.Model] != "" || claudeID.MatchString(s.Model) {
			continue
		}
		if reads == transcriptReads {
			break
		}
		reads++
		paths, err := w.Files.Glob(claudeTranscripts(config, s.SessionID))
		if err != nil || len(paths) == 0 {
			continue
		}
		data, err := w.Files.ReadFile(paths[0], transcriptHead)
		if err != nil {
			continue
		}
		if id := firstReplyModel(data); id != "" {
			ids[s.Model] = id
		}
	}
	return ids
}

type transcriptLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Model string `json:"model"`
	} `json:"message"`
}

// firstReplyModel is the model of the transcript's first reply: the one it
// started on, before any /model switch.
func firstReplyModel(data []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64<<10), transcriptHead)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"type":"assistant"`)) {
			continue
		}
		var l transcriptLine
		if json.Unmarshal(line, &l) == nil && !l.IsSidechain && claudeID.MatchString(l.Message.Model) {
			return l.Message.Model
		}
	}
	return ""
}

// CodexDefaults reads Codex's config.toml layers.
type CodexDefaults struct{}

type codexConfig struct {
	Model  string `toml:"model"`
	Effort string `toml:"model_reasoning_effort"`
}

// Default reads the model and effort Codex starts on in w.Dir. Codex loads
// a project's .codex/config.toml only once the project is trusted, which
// for a new worktree can't be told ahead, so a key a project sets is unknown.
func (CodexDefaults) Default(w Where, _ map[string]string) Default {
	home := cmp.Or(w.Getenv("CODEX_HOME"), filepath.Join(w.Home, ".codex"))
	var d Default
	for _, path := range []string{"/etc/codex/config.toml", filepath.Join(home, "config.toml")} {
		c := readCodex(w.Files, path)
		d.Model, d.Effort = cmp.Or(c.Model, d.Model), cmp.Or(c.Effort, d.Effort)
	}
	project := readCodex(w.Files, filepath.Join(w.Dir, ".codex", "config.toml"))
	if project.Model != "" {
		d.Model = ""
	}
	if project.Effort != "" {
		d.Effort = ""
	}
	return d
}

func readCodex(files Reader, path string) codexConfig {
	var c codexConfig
	if data, err := files.ReadFile(path, settingsLimit); err == nil {
		_, _ = toml.Decode(string(data), &c)
	}
	return c
}

// CursorDefaults reads Cursor CLI's cli-config.json.
type CursorDefaults struct{}

type cursorConfig struct {
	SelectedModel struct {
		ModelID    string `json:"modelId"`
		Parameters []struct {
			ID    string `json:"id"`
			Value string `json:"value"`
		} `json:"parameters"`
	} `json:"selectedModel"`
	Model struct {
		ModelID string `json:"modelId"`
	} `json:"model"`
}

// Default reads the model and effort Cursor starts on. Cursor reads
// cli-config.json from CURSOR_CONFIG_DIR, XDG_CONFIG_HOME/cursor, or
// ~/.cursor.
func (CursorDefaults) Default(w Where, _ map[string]string) Default {
	data, err := w.Files.ReadFile(filepath.Join(cursorConfigDir(w), "cli-config.json"), settingsLimit)
	if err != nil {
		return Default{}
	}
	var c cursorConfig
	if json.Unmarshal(data, &c) != nil {
		return Default{}
	}
	if c.SelectedModel.ModelID != "" {
		var effort string
		for _, p := range c.SelectedModel.Parameters {
			if p.ID == "reasoning_effort" {
				effort = p.Value
				break
			}
		}
		return Default{Model: c.SelectedModel.ModelID, Effort: effort}
	}
	return Default{Model: c.Model.ModelID}
}

func cursorConfigDir(w Where) string {
	if w.Getenv != nil {
		if dir := strings.TrimSpace(w.Getenv("CURSOR_CONFIG_DIR")); dir != "" {
			return dir
		}
		if xdg := strings.TrimSpace(w.Getenv("XDG_CONFIG_HOME")); xdg != "" {
			return filepath.Join(xdg, "cursor")
		}
	}
	return filepath.Join(w.Home, ".cursor")
}
