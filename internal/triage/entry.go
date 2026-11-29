package triage

import (
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

// Entry is what the inbox remembers about one agent between observations.
// The zero Entry is one nothing has been recorded for yet.
type Entry struct {
	Alias      string        `json:"alias,omitempty"`
	WakeAt     unixtime.Time `json:"wake_at,omitzero"`
	UntilWoken bool          `json:"until_woken,omitempty"`
	// LastStatus keeps the key last_state from before status and state were
	// told apart; renaming it would take a new format version.
	LastStatus Status `json:"last_state,omitempty"`
	// StateSince is when the status or the headline pull request's health
	// last changed. Both make up the agent's state.
	StateSince unixtime.Time `json:"state_since,omitzero"`
	PinnedAt   unixtime.Time `json:"pinned_at,omitzero"`
	SettledAt  unixtime.Time `json:"settled_at,omitzero"`
	// AcknowledgedAt is when the agent's tab was last seen, and lapses when
	// its state changes.
	AcknowledgedAt unixtime.Time `json:"acknowledged_at,omitzero"`
	// LastVisitedAt is when the agent's tab was last seen, and never lapses.
	LastVisitedAt unixtime.Time `json:"last_visited_at,omitzero"`
	RevivedAt     unixtime.Time `json:"revived_at,omitzero"`
	// RevivedPRs are the URLs of the pull requests that had resolved when
	// the agent was last woken or restored.
	RevivedPRs []string `json:"revived_prs,omitempty"`
	// PRHealth is empty while nothing is wrong.
	PRHealth Health `json:"pr_health,omitempty"`
}

// Observe records what the agent is doing now: a change of status or of
// pull request trouble, and the end of any snooze that change or the clock
// brings.
func (e *Entry) Observe(a Agent, now time.Time) {
	at := unixtime.At(now)
	if e.LastStatus != a.Status {
		// Only becoming blocked or failing wakes a snooze, not PR trouble:
		// an agent blocked when you snoozed it stays snoozed.
		if e.LastStatus != "" && a.NeedsYou() {
			e.clearSnooze()
		}
		e.LastStatus = a.Status
		e.StateSince = at
	}
	if pr, ok := a.Headline(); ok && pr.Health != HealthUnknown && pr.Health != e.prHealthOrClean() {
		e.PRHealth = pr.Health
		if pr.Health == HealthClean {
			e.PRHealth = HealthUnknown
		}
		e.StateSince = at
	}
	if e.SnoozeExpired(now) {
		e.clearSnooze()
	}
	if !e.Acknowledged() {
		e.AcknowledgedAt = unixtime.Time{}
	}
}

// Snooze hides the agent until the given time.
func (e *Entry) Snooze(until time.Time) {
	e.WakeAt = unixtime.At(until)
	e.UntilWoken = false
}

// SnoozeUntilWoken hides the agent until it is woken or needs you.
func (e *Entry) SnoozeUntilWoken() {
	e.WakeAt = unixtime.Time{}
	e.UntilWoken = true
}

// Revive ends a snooze and a settle, and holds off auto-settle until a pull
// request resolves that had not resolved by now.
func (e *Entry) Revive(a Agent, now time.Time) {
	e.clearSnooze()
	e.SettledAt = unixtime.Time{}
	e.RevivedAt = unixtime.At(now)
	e.RevivedPRs = nil
	for _, pr := range a.PullRequests {
		if pr.Resolved() && !slices.Contains(e.RevivedPRs, pr.URL) {
			e.RevivedPRs = append(e.RevivedPRs, pr.URL)
		}
	}
}

// Settle records when the agent was settled, ending any snooze and any
// earlier revival. The section follows the block, which the caller closes.
func (e *Entry) Settle(now time.Time) {
	e.SettledAt = unixtime.At(now)
	e.clearSnooze()
	e.RevivedAt = unixtime.Time{}
	e.RevivedPRs = nil
}

// Acknowledge records that the agent's tab was seen.
func (e *Entry) Acknowledge(now time.Time) {
	e.AcknowledgedAt = unixtime.At(now)
	e.LastVisitedAt = unixtime.At(now)
}

// TogglePin pins the agent, or unpins it if it was pinned.
func (e *Entry) TogglePin(now time.Time) {
	if e.Pinned() {
		e.PinnedAt = unixtime.Time{}
	} else {
		e.PinnedAt = unixtime.At(now)
	}
}

// Pinned reports whether the agent is pinned.
func (e Entry) Pinned() bool {
	return !e.PinnedAt.IsZero()
}

// SnoozeExpired reports whether a timed snooze has run out.
func (e Entry) SnoozeExpired(now time.Time) bool {
	return !e.WakeAt.IsZero() && !now.Before(e.WakeAt.Time)
}

// Snoozed reports whether the agent is snoozed at now.
func (e Entry) Snoozed(now time.Time) bool {
	return e.UntilWoken || (!e.WakeAt.IsZero() && !e.SnoozeExpired(now))
}

// Acknowledged reports whether the agent's tab was seen since its state
// last changed.
func (e Entry) Acknowledged() bool {
	return e.unchangedSince(e.AcknowledgedAt)
}

func (e Entry) unchangedSince(at unixtime.Time) bool {
	return !at.IsZero() && !e.StateSince.After(at.Time)
}

func (e Entry) prHealthOrClean() Health {
	if e.PRHealth == HealthUnknown {
		return HealthClean
	}
	return e.PRHealth
}

func (e *Entry) clearSnooze() {
	e.WakeAt = unixtime.Time{}
	e.UntilWoken = false
}
