package harness

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Window is how much of a subscription's limit was used over one of its
// rolling windows.
type Window struct {
	Span        time.Duration `json:"span"`
	UsedPercent int           `json:"used_percent"`
	// Resets is zero when the harness didn't say.
	Resets time.Time `json:"resets,omitzero"`
	// Scope names the models the window limits, "Fable" or "Gemini", and is
	// "" for a window over every model.
	Scope  string   `json:"scope,omitempty"`
	Models []string `json:"models,omitempty"`
}

// limits reports whether w limits model. A model that isn't known counts
// as limited by every window.
func (w Window) limits(model string) bool {
	if w.Scope == "" || model == "" {
		return true
	}
	return slices.ContainsFunc(w.Models, func(name string) bool {
		return strings.Contains(nameWords(model), nameWords(name))
	})
}

// nameWords writes a model's name or id as lowercase words, so "Gemini 4
// Neon" is found in "gemini-4-neon-high".
func nameWords(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}), " ")
}

// UsageFor picks the windows that limit model, by its id or alias, or "" for
// one not known: those over every model, shortest first, then those over a
// family of models, the family nearest its limit first. A window that has
// reset since it was read is left out, since what was used in it no longer
// counts.
func UsageFor(windows []Window, model string, now time.Time) []Window {
	var out []Window
	nearest := map[string]int{}
	for _, w := range windows {
		if (w.Resets.IsZero() || w.Resets.After(now)) && w.limits(model) {
			out = append(out, w)
			nearest[w.Scope] = max(nearest[w.Scope], w.UsedPercent)
		}
	}
	scoped := func(w Window) int {
		if w.Scope == "" {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b Window) int {
		return cmp.Or(
			cmp.Compare(scoped(a), scoped(b)), cmp.Compare(nearest[b.Scope], nearest[a.Scope]),
			cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Span, b.Span),
		)
	})
	return out
}

// Asker runs a harness's program to ask it something.
type Asker interface {
	// Ask runs argv, writes each request to its stdin as a line, and returns
	// the first line of its output that answers, stopping the program then.
	Ask(ctx context.Context, argv []string, requests []string, answers func(line []byte) bool) ([]byte, error)
}

// UsageFinder asks a harness how much of its subscription it has used.
type UsageFinder interface {
	Usage(ctx context.Context, program string, ask Asker) ([]Window, error)
}

// AskUsage asks each harness that can tell how much of its subscription it
// has used, by harness name. It asks them all at once, so one that stalls
// doesn't spend the others' time. One that fails is left out, and its error
// joined into the one returned.
func (s Set) AskUsage(ctx context.Context, ask Asker) (map[string][]Window, error) {
	out := map[string][]Window{}
	var errs []error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, r := range s {
		if r.Usage == nil || len(r.Start) == 0 {
			continue
		}
		wg.Go(func() {
			windows, err := r.Usage.Usage(ctx, r.Start[0], ask)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("asking %s for its usage: %w", r.Name, err))
				return
			}
			out[r.Name] = windows
		})
	}
	wg.Wait()
	slices.SortFunc(errs, func(a, b error) int { return cmp.Compare(a.Error(), b.Error()) })
	return out, errors.Join(errs...)
}

// Programs runs harness programs, each in a new empty directory of its own,
// so none picks up a project's settings, hooks or MCP servers.
type Programs struct{}

// Ask runs argv in its own process group and kills the whole group once it
// answers or ctx ends, so a helper the harness started is neither left
// running nor able to hold the answer up. Stdin stays open until the answer
// comes, since Codex's app server quits at the end of its input without
// replying.
func (Programs) Ask(ctx context.Context, argv []string, requests []string, answers func([]byte) bool) ([]byte, error) {
	dir, err := os.MkdirTemp("", "agent-inbox-ask-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stderr tail
	cmd.Stderr = &stderr
	var stdin io.WriteCloser
	if len(requests) > 0 {
		if stdin, err = cmd.StdinPipe(); err != nil {
			return nil, err
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// A helper that left the group could still hold stdout open.
	defer context.AfterFunc(ctx, func() { _ = stdout.Close() })()
	stop := sync.OnceFunc(func() {
		cancel()
		_ = cmd.Wait()
	})
	defer stop()
	for _, r := range requests {
		// A program that has already quit says why on stderr.
		if _, err := io.WriteString(stdin, r+"\n"); err != nil {
			break
		}
	}
	lines := bufio.NewScanner(stdout)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		if answers(lines.Bytes()) {
			return bytes.Clone(lines.Bytes()), nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stop()
	if why := stderr.lastLine(); why != "" {
		return nil, fmt.Errorf("%s ended without answering: %s", argv[0], why)
	}
	return nil, fmt.Errorf("%s ended without answering", argv[0])
}

// tail keeps the end of what a program writes to stderr, where it says why
// it failed.
type tail struct{ buf []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 4096; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tail) lastLine() string {
	lines := strings.Split(strings.TrimSpace(string(t.buf)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func usedPercent(used float64) int {
	return min(max(int(used+0.5), 0), 100)
}

// ClaudeUsage asks Claude Code with the get_usage control request its SDK
// sends. It reads no settings, so no hook of the user's runs, and keeps no
// session.
type ClaudeUsage struct{}

type claudeLimit struct {
	Group          string    `json:"group"`
	PercentPrecise float64   `json:"percent_precise"`
	ResetsAt       time.Time `json:"resets_at"`
	Scope          *struct {
		Model *struct {
			DisplayName string `json:"display_name"`
		} `json:"model"`
	} `json:"scope"`
}

var claudeSpans = map[string]time.Duration{"session": 5 * time.Hour, "weekly": 7 * 24 * time.Hour}

// Usage asks for the session and weekly limits, and the weekly limit of
// each model that has its own.
func (ClaudeUsage) Usage(ctx context.Context, program string, ask Asker) ([]Window, error) {
	argv := []string{
		program, "-p", "--setting-sources", "project", "--no-session-persistence",
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	}
	request := `{"type":"control_request","request_id":"usage","request":{"subtype":"get_usage"}}`
	line, err := ask.Ask(ctx, argv, []string{request}, func(line []byte) bool {
		return bytes.Contains(line, []byte(`"request_id":"usage"`))
	})
	if err != nil {
		return nil, err
	}
	var reply struct {
		Response struct {
			Subtype  string `json:"subtype"`
			Error    string `json:"error"`
			Response struct {
				RateLimits struct {
					Limits []claudeLimit `json:"limits"`
				} `json:"rate_limits"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, fmt.Errorf("reading Claude Code's usage: %w", err)
	}
	if reply.Response.Subtype != "success" {
		return nil, fmt.Errorf("claude: %s", cmp.Or(reply.Response.Error, reply.Response.Subtype))
	}
	var out []Window
	for _, l := range reply.Response.Response.RateLimits.Limits {
		span, ok := claudeSpans[l.Group]
		if !ok {
			continue
		}
		w := Window{Span: span, UsedPercent: usedPercent(l.PercentPrecise), Resets: l.ResetsAt}
		if l.Scope != nil {
			// A limit scoped to something other than a model, such as a
			// surface, can't be told apart from the shared one it sits by.
			if l.Scope.Model == nil || l.Scope.Model.DisplayName == "" {
				continue
			}
			w.Scope, w.Models = l.Scope.Model.DisplayName, []string{l.Scope.Model.DisplayName}
		}
		out = append(out, w)
	}
	return out, nil
}

// CodexUsage asks Codex's app server for the account's rate limits.
type CodexUsage struct{}

type codexWindow struct {
	UsedPercent       float64 `json:"usedPercent"`
	WindowDurationMin int     `json:"windowDurationMins"`
	ResetsAt          int64   `json:"resetsAt"`
}

type codexLimits struct {
	LimitID   string       `json:"limitId"`
	PlanType  string       `json:"planType"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

// Usage asks for the limits every model shares. Codex also keeps limits for
// single models, which it names by an id only, so they're left out.
func (CodexUsage) Usage(ctx context.Context, program string, ask Asker) ([]Window, error) {
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"agent-inbox","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"account/rateLimits/read"}`,
	}
	line, err := ask.Ask(ctx, []string{program, "app-server"}, requests, func(line []byte) bool {
		var reply struct {
			ID json.Number `json:"id"`
		}
		return json.Unmarshal(line, &reply) == nil && reply.ID == "2"
	})
	if err != nil {
		return nil, err
	}
	var reply struct {
		Result *struct {
			RateLimits codexLimits            `json:"rateLimits"`
			ByLimitID  map[string]codexLimits `json:"rateLimitsByLimitId"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, fmt.Errorf("reading Codex's usage: %w", err)
	}
	switch {
	case reply.Error != nil:
		return nil, fmt.Errorf("codex: %s", reply.Error.Message)
	case reply.Result == nil:
		return nil, errors.New("codex: no result")
	}
	limits, ok := reply.Result.ByLimitID["codex"]
	if !ok {
		limits = reply.Result.RateLimits
	}
	if limits.LimitID != "" && limits.LimitID != "codex" {
		return nil, nil
	}
	// primary and secondary are positions, not spans. Without a span given,
	// the free and Go plans' primary window is a month, others' five hours.
	primary := 5 * time.Hour
	if limits.PlanType == "free" || limits.PlanType == "go" {
		primary = 30 * 24 * time.Hour
	}
	var out []Window
	for _, p := range []struct {
		w    *codexWindow
		span time.Duration
	}{{limits.Primary, primary}, {limits.Secondary, 7 * 24 * time.Hour}} {
		if p.w == nil {
			continue
		}
		span := p.span
		if p.w.WindowDurationMin > 0 {
			span = time.Duration(p.w.WindowDurationMin) * time.Minute
		}
		out = append(out, Window{Span: span, UsedPercent: usedPercent(p.w.UsedPercent), Resets: unixOrZero(p.w.ResetsAt)})
	}
	return out, nil
}

func unixOrZero(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

// AgyUsage runs agy's /usage command. agy meters groups of models apart,
// Gemini's and Claude and GPT's, each with a five-hour and a weekly limit.
type AgyUsage struct{}

var agySpans = map[string]time.Duration{"5h": 5 * time.Hour, "weekly": 7 * 24 * time.Hour}

// Usage runs /usage in print mode, which starts no conversation. agy logs
// each run to a file of its own, which this one sends nowhere.
func (AgyUsage) Usage(ctx context.Context, program string, ask Asker) ([]Window, error) {
	argv := []string{program, "-p", "/usage", "--output-format", "json", "--log-file", "/dev/null"}
	line, err := ask.Ask(ctx, argv, nil, func(line []byte) bool { return bytes.HasPrefix(line, []byte("{")) })
	if err != nil {
		return nil, err
	}
	var reply struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					Buckets     []struct {
						Window            string    `json:"window"`
						RemainingFraction *float64  `json:"remaining_fraction"`
						ResetTime         time.Time `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, fmt.Errorf("reading agy's usage: %w", err)
	}
	switch {
	case reply.Status != "SUCCESS":
		return nil, fmt.Errorf("agy: /usage gave %s", reply.Status)
	case reply.Command.Name != "usage":
		// An agy that no longer runs /usage as a command in print mode would
		// send it to a model as a prompt, spending quota on every ask.
		return nil, errors.New("agy: /usage didn't run as a command")
	}
	var out []Window
	for _, g := range reply.Command.Data.Groups {
		models := agyGroupModels(g.Description)
		for _, b := range g.Buckets {
			span, ok := agySpans[b.Window]
			// A bucket no model has drawn on resets at the Unix epoch: its
			// window hasn't started.
			if !ok || b.ResetTime.Unix() <= 0 {
				continue
			}
			// agy leaves out a field that is zero, so a bucket used up has no
			// remaining_fraction at all.
			used := 1.0
			if b.RemainingFraction != nil {
				used = 1 - *b.RemainingFraction
			}
			out = append(out, Window{
				Span: span, UsedPercent: usedPercent(used * 100), Resets: b.ResetTime,
				Scope: agyGroupName(g.Name), Models: models,
			})
		}
	}
	return out, nil
}

// agyGroupModels reads the models out of a group's description, "Models
// within this group: Gemini 4 Neon, Gemini 4 Carbon".
func agyGroupModels(description string) []string {
	_, list, _ := strings.Cut(description, ":")
	var models []string
	for m := range strings.SplitSeq(list, ",") {
		if m = strings.TrimSpace(m); m != "" {
			models = append(models, m)
		}
	}
	return models
}

// agyGroupName shortens "Gemini Models" to "Gemini", since the form names
// the group beside its windows.
func agyGroupName(name string) string {
	const suffix = " models"
	if cut := len(name) - len(suffix); cut > 0 && strings.EqualFold(name[cut:], suffix) {
		return name[:cut]
	}
	return name
}
