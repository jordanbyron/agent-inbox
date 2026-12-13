package harness

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"time"
)

// Window is how much of a subscription's limit was used over one of its
// rolling windows, as of the last time the harness reported it.
type Window struct {
	Span        time.Duration
	UsedPercent int
	// Resets is zero when the harness didn't say.
	Resets time.Time
}

// UsageFinder reads the subscription usage a harness last reported.
type UsageFinder interface {
	Usage(w Where) []Window
}

// UsageIn is the subscription usage the harness last reported, shortest
// window first, leaving out a window that has reset since.
func (r Harness) UsageIn(w Where, now time.Time) []Window {
	if r.Usage == nil || w.Files == nil {
		return nil
	}
	var out []Window
	for _, win := range r.Usage.Usage(w) {
		if win.Resets.IsZero() || win.Resets.After(now) {
			out = append(out, win)
		}
	}
	slices.SortFunc(out, func(a, b Window) int { return cmp.Compare(a.Span, b.Span) })
	return out
}

func usedPercent(used float64) int {
	return min(max(int(used+0.5), 0), 100)
}

// ClaudeUsage reads rate_limits.json in Claude Code's config dir. Claude
// Code writes no such file: it hands its status line a rate_limits object
// on each turn, and the README's status line saves it there. It is the
// only record of the limits that costs no API call.
type ClaudeUsage struct{}

type claudeWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       int64    `json:"resets_at"`
}

// Usage reads the five-hour and weekly windows.
func (ClaudeUsage) Usage(w Where) []Window {
	body, err := w.Files.ReadFile(filepath.Join(claudeConfigDir(w), "rate_limits.json"), settingsLimit)
	if err != nil {
		return nil
	}
	var limits struct {
		FiveHour claudeWindow `json:"five_hour"`
		SevenDay claudeWindow `json:"seven_day"`
	}
	if json.Unmarshal(body, &limits) != nil {
		return nil
	}
	var out []Window
	for span, win := range map[time.Duration]claudeWindow{5 * time.Hour: limits.FiveHour, 7 * 24 * time.Hour: limits.SevenDay} {
		if win.UsedPercentage != nil {
			out = append(out, Window{Span: span, UsedPercent: usedPercent(*win.UsedPercentage), Resets: unixOrZero(win.ResetsAt)})
		}
	}
	return out
}

func unixOrZero(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

// CodexUsage reads the rate limits Codex writes into its rollouts with
// each turn's token count.
type CodexUsage struct{}

// codexRollouts is how many of the newest rollouts are read for the latest
// report. A rollout is named for when it began, so one still going can be
// written after a newer one.
const (
	codexRollouts     = 3
	codexRolloutLimit = 64 << 20
)

type codexWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes int     `json:"window_minutes"`
	ResetsAt      int64   `json:"resets_at"`
}

type codexEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Payload   struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *codexWindow `json:"primary"`
			Secondary *codexWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

// Usage reads the windows of the newest report in the newest rollouts.
func (CodexUsage) Usage(w Where) []Window {
	home := cmp.Or(w.Getenv("CODEX_HOME"), filepath.Join(w.Home, ".codex"))
	rollouts, err := w.Files.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	if err != nil {
		return nil
	}
	slices.Sort(rollouts)
	var newest codexEvent
	for _, path := range rollouts[max(len(rollouts)-codexRollouts, 0):] {
		if e, ok := lastRateLimits(w.Files, path); ok && e.Timestamp.After(newest.Timestamp) {
			newest = e
		}
	}
	if newest.Payload.RateLimits == nil {
		return nil
	}
	var out []Window
	for _, win := range []*codexWindow{newest.Payload.RateLimits.Primary, newest.Payload.RateLimits.Secondary} {
		if win != nil && win.WindowMinutes > 0 {
			out = append(out, Window{
				Span:        time.Duration(win.WindowMinutes) * time.Minute,
				UsedPercent: usedPercent(win.UsedPercent),
				Resets:      unixOrZero(win.ResetsAt),
			})
		}
	}
	return out
}

func lastRateLimits(files Reader, path string) (codexEvent, bool) {
	body, err := files.ReadFile(path, codexRolloutLimit)
	if err != nil {
		return codexEvent{}, false
	}
	var last codexEvent
	found := false
	lines := bufio.NewScanner(bytes.NewReader(body))
	lines.Buffer(nil, len(body)+1)
	for lines.Scan() {
		line := lines.Bytes()
		if !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var e codexEvent
		if json.Unmarshal(line, &e) == nil && e.Payload.Type == "token_count" && e.Payload.RateLimits != nil {
			last, found = e, true
		}
	}
	return last, found
}
