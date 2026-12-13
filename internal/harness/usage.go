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
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Window is how much of a subscription's limit was used over one of its
// rolling windows.
type Window struct {
	Span        time.Duration `json:"span"`
	UsedPercent int           `json:"used_percent"`
	// Resets is zero when the harness didn't say.
	Resets time.Time `json:"resets,omitzero"`
	// Scope names the models the window limits as the harness names them,
	// "Fable" or "Gemini Models", and is "" for a window over every model.
	Scope  string   `json:"scope,omitempty"`
	Models []string `json:"models,omitempty"`
}

// limits counts a model that isn't known as any of them.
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
// one not known: those over every model, shortest first, then those over
// the model's own family. A window that has reset since it was read is
// left out, since what was used in it no longer counts.
func UsageFor(windows []Window, model string, now time.Time) []Window {
	var out []Window
	for _, w := range windows {
		if (w.Resets.IsZero() || w.Resets.After(now)) && w.limits(model) {
			out = append(out, w)
		}
	}
	slices.SortStableFunc(out, func(a, b Window) int {
		return cmp.Or(cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Span, b.Span))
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
// has used, by harness name. One that fails is left out, and its error
// joined into the one returned.
func (s Set) AskUsage(ctx context.Context, ask Asker) (map[string][]Window, error) {
	out := map[string][]Window{}
	var errs []error
	for _, r := range s {
		if r.Usage == nil || len(r.Start) == 0 {
			continue
		}
		windows, err := r.Usage.Usage(ctx, r.Start[0], ask)
		if err != nil {
			errs = append(errs, fmt.Errorf("asking %s for its usage: %w", r.Name, err))
			continue
		}
		out[r.Name] = windows
	}
	return out, errors.Join(errs...)
}

// Programs runs harness programs in Dir, a directory with no settings of
// its own for a harness to pick up.
type Programs struct {
	Dir string
}

// Ask runs argv in p.Dir. Stdin stays open until the answer comes, since
// Codex's app server quits at the end of its input without replying.
func (p Programs) Ask(ctx context.Context, argv []string, requests []string, answers func([]byte) bool) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = p.Dir
	var stdin io.WriteCloser
	var err error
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
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()
	for _, r := range requests {
		if _, err := io.WriteString(stdin, r+"\n"); err != nil {
			return nil, fmt.Errorf("writing to %s: %w", argv[0], err)
		}
	}
	lines := bufio.NewScanner(stdout)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		if answers(lines.Bytes()) {
			return bytes.Clone(lines.Bytes()), nil
		}
	}
	return nil, cmp.Or(lines.Err(), ctx.Err(), fmt.Errorf("%s ended without answering", argv[0]))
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
		if l.Scope != nil && l.Scope.Model != nil {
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
		return bytes.Contains(line, []byte(`"id":2`))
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
	if reply.Status != "SUCCESS" {
		return nil, fmt.Errorf("agy: /usage gave %s", reply.Status)
	}
	var out []Window
	for _, g := range reply.Command.Data.Groups {
		models := agyGroupModels(g.Description)
		for _, b := range g.Buckets {
			span, ok := agySpans[b.Window]
			// A bucket no model has drawn on resets at the Unix epoch: its
			// window hasn't started.
			if !ok || b.RemainingFraction == nil || b.ResetTime.Unix() <= 0 {
				continue
			}
			out = append(out, Window{
				Span: span, UsedPercent: usedPercent((1 - *b.RemainingFraction) * 100), Resets: b.ResetTime,
				Scope: g.Name, Models: models,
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
