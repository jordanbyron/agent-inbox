package triage

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/snoozetime"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

// SnoozeKind says what ends a snooze.
type SnoozeKind string

// The snooze kinds. SnoozeNone means not snoozed.
const (
	SnoozeNone       SnoozeKind = ""
	SnoozeUntilTime  SnoozeKind = "until_time"
	SnoozeUntilPR    SnoozeKind = "until_pr"
	SnoozeUntilWoken SnoozeKind = "until_woken"
)

// PRBaseline is what one open pull request looked like when an until-pr
// snooze began, so ObservePRs only wakes on changes that happened after.
type PRBaseline struct {
	Health           Health        `json:"health,omitempty"`
	Ready            bool          `json:"ready,omitempty"`
	ReviewActivityAt unixtime.Time `json:"review_activity_at,omitzero"`

	extra unknown.Fields
}

// UnmarshalJSON reads a PRBaseline, keeping the fields it does not know.
func (b *PRBaseline) UnmarshalJSON(data []byte) error {
	type plain PRBaseline
	extra, err := unknown.Unmarshal(data, (*plain)(b))
	b.extra = extra
	return err
}

// MarshalJSON writes a PRBaseline with the fields it was read with but does
// not know.
func (b PRBaseline) MarshalJSON() ([]byte, error) {
	type plain PRBaseline
	return unknown.Marshal(plain(b), b.extra)
}

// BaselineOf captures pr's current state as a PRBaseline.
func BaselineOf(pr PullRequest) PRBaseline {
	health := pr.Health
	if health == HealthClean {
		health = HealthUnknown
	}
	return PRBaseline{
		Health:           health,
		Ready:            pr.Ready,
		ReviewActivityAt: unixtime.At(pr.ReviewActivityAt),
	}
}

// Snooze is a snooze choice: until a wall-clock time, until one of the
// watched pull requests changes or all resolve, or until woken.
type Snooze struct {
	Kind  SnoozeKind            `json:"kind,omitempty"`
	Until unixtime.Time         `json:"until,omitzero"`
	PRs   map[string]PRBaseline `json:"prs,omitempty"`

	extra unknown.Fields
}

// UnmarshalJSON reads a Snooze, keeping the fields it does not know.
func (s *Snooze) UnmarshalJSON(data []byte) error {
	type plain Snooze
	extra, err := unknown.Unmarshal(data, (*plain)(s))
	s.extra = extra
	return err
}

// MarshalJSON writes a Snooze with the fields it was read with but does not
// know.
func (s Snooze) MarshalJSON() ([]byte, error) {
	type plain Snooze
	return unknown.Marshal(plain(s), s.extra)
}

// SnoozeFor returns a timed snooze ending at until.
func SnoozeFor(until time.Time) Snooze {
	return Snooze{Kind: SnoozeUntilTime, Until: unixtime.At(until)}
}

// SnoozeForWoken returns a snooze that holds until woken or the agent needs you.
func SnoozeForWoken() Snooze {
	return Snooze{Kind: SnoozeUntilWoken}
}

// SnoozeForPRs returns an until-pr snooze seeded from prs. The watch list is
// fixed to the open pull requests present when the snooze begins.
func SnoozeForPRs(prs []PullRequest) Snooze {
	baselines := make(map[string]PRBaseline, len(prs))
	for _, pr := range prs {
		baselines[pr.URL] = BaselineOf(pr)
	}
	return Snooze{Kind: SnoozeUntilPR, PRs: baselines}
}

// IsZero reports whether s represents no snooze.
func (s Snooze) IsZero() bool {
	return s.Kind == SnoozeNone
}

// Expired reports whether a timed snooze has reached its wake time.
func (s Snooze) Expired(now time.Time) bool {
	return s.Kind == SnoozeUntilTime && !s.Until.IsZero() && !now.Before(s.Until.Time)
}

// Active reports whether s hides the agent at now.
func (s Snooze) Active(now time.Time) bool {
	switch s.Kind {
	case SnoozeUntilWoken:
		return true
	case SnoozeUntilPR:
		return len(s.PRs) > 0
	case SnoozeUntilTime:
		return !s.Until.IsZero() && !s.Expired(now)
	default:
		return false
	}
}

// Summary drops the per-URL baseline map for snapshot rows.
func (s Snooze) Summary() Snooze {
	return Snooze{Kind: s.Kind, Until: s.Until}
}

// Rank orders snoozes in the Snoozed section: timed soonest first, then
// until-pr, then until-woken.
func (s Snooze) Rank() int {
	switch s.Kind {
	case SnoozeUntilWoken:
		return 2
	case SnoozeUntilPR:
		return 1
	default:
		return 0
	}
}

func (s Snooze) clone() Snooze {
	if len(s.PRs) == 0 {
		s.PRs = nil
		return s
	}
	s.PRs = maps.Clone(s.PRs)
	return s
}

// ParseSnooze reads a snooze as typed: until-pr, until-woken, or anything
// snoozetime reads, such as 15m, 1h or tomorrow.
func ParseSnooze(text string, now time.Time) (Snooze, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "until-woken":
		return SnoozeForWoken(), nil
	case "until-pr":
		return Snooze{Kind: SnoozeUntilPR}, nil
	}
	until, ok := snoozetime.Parse(text, now)
	if !ok {
		return Snooze{}, fmt.Errorf("can't read %q as a snooze: try 15m, 1h, tomorrow, fri 5pm, until-pr or until-woken", text)
	}
	return SnoozeFor(until), nil
}
