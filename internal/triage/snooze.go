package triage

import (
	"maps"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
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
	// Unseeded marks a pull request snoozed before gh had described it; the
	// first refresh fills in the baseline without waking.
	Unseeded bool `json:"unseeded,omitempty"`
}

// BaselineOf captures pr's current state as a PRBaseline.
func BaselineOf(pr PullRequest) PRBaseline {
	if !pr.Known {
		return PRBaseline{Unseeded: true}
	}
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

// Snooze is a snooze choice: until a wall-clock time, until a watched pull
// request changes or resolves, or until woken.
type Snooze struct {
	Kind  SnoozeKind
	Until time.Time
	// PRs holds the open pull requests watched by a SnoozeUntilPR snooze,
	// keyed by URL.
	PRs map[string]PRBaseline
}

// SnoozeFor returns a timed snooze ending at until.
func SnoozeFor(until time.Time) Snooze {
	return Snooze{Kind: SnoozeUntilTime, Until: until}
}

// SnoozeForWoken returns a snooze that holds until woken or the agent needs you.
func SnoozeForWoken() Snooze {
	return Snooze{Kind: SnoozeUntilWoken}
}

// SnoozeForPRs returns an until-pr snooze seeded from prs.
func SnoozeForPRs(prs []PullRequest) Snooze {
	baselines := make(map[string]PRBaseline, len(prs))
	for _, pr := range prs {
		baselines[pr.URL] = BaselineOf(pr)
	}
	return Snooze{Kind: SnoozeUntilPR, PRs: baselines}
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

func cloneBaselines(m map[string]PRBaseline) map[string]PRBaseline {
	if len(m) == 0 {
		return nil
	}
	return maps.Clone(m)
}
