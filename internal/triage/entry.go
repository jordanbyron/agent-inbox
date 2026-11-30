package triage

import (
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

// Entry is what the inbox remembers about one agent between observations.
// The zero Entry is one nothing has been recorded for yet.
type Entry struct {
	Alias      string                `json:"alias,omitempty"`
	WakeAt     unixtime.Time         `json:"wake_at,omitzero"`
	UntilWoken bool                  `json:"until_woken,omitempty"`
	SnoozePRs  map[string]PRBaseline `json:"snooze_prs,omitempty"`
	// LastStatus keeps the key last_state from before status and state were
	// told apart; renaming it would take a new format version.
	LastStatus Status `json:"last_state,omitempty"`
	// StateSince is when the status or the headline pull request's health
	// last changed, or when an until-pr snooze woke.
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
	// PRWokeAt is when an until-pr snooze woke for pull request activity,
	// keeping the row in Needs you until acknowledged.
	PRWokeAt unixtime.Time `json:"pr_woke_at,omitzero"`
}

// Observe records what the agent is doing now: a change of status or of
// pull request trouble, and the end of any snooze that change or the clock
// brings.
func (e *Entry) Observe(a Agent, now time.Time) {
	at := unixtime.At(now)
	if e.LastStatus != a.Status {
		// Becoming blocked or failing wakes any snooze; an agent already
		// blocked when you snoozed it stays snoozed.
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

// ObservePRs checks an until-pr snooze against the family's current pull
// requests. It wakes into Needs you when a watched pull request gets new
// trouble, becomes ready to merge, or receives new review activity, and
// clears the snooze without demanding attention once all watched pull
// requests resolve or disappear.
func (e *Entry) ObservePRs(prs []PullRequest, now time.Time) {
	if len(e.SnoozePRs) == 0 {
		return
	}
	byURL := make(map[string]PullRequest, len(prs))
	for _, pr := range prs {
		byURL[pr.URL] = pr
	}
	at := unixtime.At(now)
	remaining := 0
	for url, base := range e.SnoozePRs {
		pr, ok := byURL[url]
		if !ok {
			continue
		}
		if !pr.Known {
			remaining++
			continue
		}
		if pr.Resolved() {
			continue
		}
		remaining++
		if base.Unseeded {
			e.SnoozePRs[url] = BaselineOf(pr)
			continue
		}
		if wakeForPR(base, pr) {
			e.clearSnooze()
			e.StateSince = at
			e.PRWokeAt = at
			e.AcknowledgedAt = unixtime.Time{}
			return
		}
		next := BaselineOf(pr)
		if base.ReviewActivityAt.After(next.ReviewActivityAt.Time) {
			next.ReviewActivityAt = base.ReviewActivityAt
		}
		e.SnoozePRs[url] = next
	}
	if remaining == 0 {
		e.clearSnooze()
	}
}

func wakeForPR(base PRBaseline, pr PullRequest) bool {
	baseHealth := base.Health
	if baseHealth == HealthUnknown {
		baseHealth = HealthClean
	}
	return (pr.Health != HealthUnknown && pr.Health != baseHealth && pr.NeedsYou()) ||
		(pr.Ready && !base.Ready) ||
		pr.ReviewActivityAt.After(base.ReviewActivityAt.Time)
}

// SetSnooze applies s, replacing any previous snooze.
func (e *Entry) SetSnooze(s Snooze) {
	e.clearSnooze()
	e.PRWokeAt = unixtime.Time{}
	switch s.Kind {
	case SnoozeUntilTime:
		e.WakeAt = unixtime.At(s.Until)
	case SnoozeUntilWoken:
		e.UntilWoken = true
	case SnoozeUntilPR:
		e.SnoozePRs = cloneBaselines(s.PRs)
	}
}

// Snooze hides the agent until the given time.
func (e *Entry) Snooze(until time.Time) {
	e.SetSnooze(SnoozeFor(until))
}

// SnoozeUntilWoken hides the agent until it is woken or needs you.
func (e *Entry) SnoozeUntilWoken() {
	e.SetSnooze(SnoozeForWoken())
}

// SnoozeUntilPR hides the agent until one of prs changes or all resolve.
func (e *Entry) SnoozeUntilPR(prs []PullRequest) {
	e.SetSnooze(SnoozeForPRs(prs))
}

// CurrentSnooze returns the snooze recorded on e.
func (e Entry) CurrentSnooze() Snooze {
	switch {
	case e.UntilWoken:
		return Snooze{Kind: SnoozeUntilWoken}
	case len(e.SnoozePRs) > 0:
		return Snooze{Kind: SnoozeUntilPR, PRs: e.SnoozePRs}
	case !e.WakeAt.IsZero():
		return Snooze{Kind: SnoozeUntilTime, Until: e.WakeAt.Time}
	default:
		return Snooze{}
	}
}

// Revive ends a snooze and a settle, and holds off auto-settle until a pull
// request resolves that had not resolved by now.
func (e *Entry) Revive(a Agent, now time.Time) {
	e.clearSnooze()
	e.PRWokeAt = unixtime.Time{}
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
	e.PRWokeAt = unixtime.Time{}
	e.RevivedAt = unixtime.Time{}
	e.RevivedPRs = nil
}

// Acknowledge records that the agent's tab was seen.
func (e *Entry) Acknowledge(now time.Time) {
	e.AcknowledgedAt = unixtime.At(now)
	e.LastVisitedAt = unixtime.At(now)
	e.PRWokeAt = unixtime.Time{}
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
	return e.UntilWoken || len(e.SnoozePRs) > 0 || (!e.WakeAt.IsZero() && !e.SnoozeExpired(now))
}

// WokeFromPR reports whether an until-pr snooze woke this entry for pull
// request activity and has not been acknowledged since.
func (e Entry) WokeFromPR() bool {
	return !e.PRWokeAt.IsZero() && !e.Acknowledged()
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
	e.SnoozePRs = nil
}
