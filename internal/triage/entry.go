package triage

import (
	"cmp"
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

// Entry is what the inbox remembers about one agent between observations.
// The zero Entry is one nothing has been recorded for yet.
type Entry struct {
	Alias  string `json:"alias,omitempty"`
	Snooze Snooze `json:"snooze,omitzero"`
	// LastStatus keeps the key last_state from before status and state were
	// told apart; renaming it would take a new format version.
	LastStatus Status `json:"last_state,omitempty"`
	// StateSince is when the status or the headline pull request's health
	// last changed, or when an until-pr snooze woke.
	StateSince unixtime.Time `json:"state_since,omitzero"`
	PinnedAt   unixtime.Time `json:"pinned_at,omitzero"`
	SettledAt  unixtime.Time `json:"settled_at,omitzero"`
	// ShelvedAt is when the agent's tab closed while its family was
	// snoozed. The watcher reopens it once the snooze ends.
	ShelvedAt unixtime.Time `json:"shelved_at,omitzero"`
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
	// PRNudge says what woke an until-pr snooze. The watcher types it into
	// the agent's prompt, without sending it, once the agent waits there.
	PRNudge string `json:"pr_nudge,omitempty"`

	extra unknown.Fields
	// Review is the latest pre-review of the agent's changes.
	Review Review `json:"review,omitzero"`
}

// UnmarshalJSON reads Entry, keeping the fields it does not know, and
// upgrades pre-Snooze v2 state files that stored top-level wake_at or
// until_woken keys.
func (e *Entry) UnmarshalJSON(data []byte) error {
	type alias Entry
	var raw struct {
		alias
		WakeAt     unixtime.Time `json:"wake_at"`
		UntilWoken bool          `json:"until_woken"`
	}
	extra, err := unknown.Unmarshal(data, &raw)
	if err != nil {
		return err
	}
	// Format version 1's pr, which state moves to its pull requests.
	delete(extra, "pr")
	*e = Entry(raw.alias)
	e.extra = extra
	if e.Snooze.IsZero() {
		switch {
		case raw.UntilWoken:
			e.Snooze = SnoozeForWoken()
		case !raw.WakeAt.IsZero():
			e.Snooze = SnoozeFor(raw.WakeAt.Time)
		}
	}
	return nil
}

// MarshalJSON writes an Entry with the fields it was read with but does not
// know.
func (e Entry) MarshalJSON() ([]byte, error) {
	type plain Entry
	return unknown.Marshal(plain(e), e.extra)
}

// Observe records what the agent is doing now: a change of status or of
// pull request trouble, and the end of any snooze that change or the clock
// brings.
func (e *Entry) Observe(a Agent, now time.Time) {
	at := unixtime.At(now)
	if e.LastStatus != a.Status {
		// An agent back at work was given its next step another way.
		if a.Status == StatusWorking {
			e.PRNudge = ""
			e.Review.Nudge = ""
			// What it does next was not pre-reviewed. A reviewer still at
			// work reports on what it finds when it gets there.
			e.Review.Outdated = !e.Review.Pending() && e.Review.Reviewer != ""
		}
		// Becoming blocked or failing wakes any snooze; an agent already
		// blocked when you snoozed it stays snoozed.
		if e.LastStatus != "" && a.NeedsYou() {
			e.Snooze = Snooze{}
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
		e.Snooze = Snooze{}
	}
	if !e.Acknowledged() {
		e.AcknowledgedAt = unixtime.Time{}
	}
}

// ObservePRs checks an until-pr snooze against the family's current pull
// requests. It wakes into Needs you, with a nudge saying why, when a
// watched pull request gets new trouble, becomes ready to merge, or
// receives new review activity, and clears the snooze without demanding
// attention once all watched pull requests resolve or disappear.
func (e *Entry) ObservePRs(prs []PullRequest, now time.Time) {
	if e.Snooze.Kind != SnoozeUntilPR || len(e.Snooze.PRs) == 0 {
		return
	}
	byURL := make(map[string]PullRequest, len(prs))
	for _, pr := range prs {
		byURL[pr.URL] = pr
	}
	at := unixtime.At(now)
	remaining := 0
	for url, base := range e.Snooze.PRs {
		pr, ok := byURL[url]
		if !ok || !pr.Known || pr.Resolved() {
			continue
		}
		remaining++
		if nudge := wakeNudge(base, pr); nudge != "" {
			e.Snooze = Snooze{}
			e.StateSince = at
			e.PRWokeAt = at
			e.PRNudge = nudge
			e.AcknowledgedAt = unixtime.Time{}
			return
		}
		next := BaselineOf(pr)
		next.extra = base.extra
		if base.ReviewActivityAt.After(next.ReviewActivityAt.Time) {
			next.ReviewActivityAt = base.ReviewActivityAt
		}
		e.Snooze.PRs[url] = next
	}
	if remaining == 0 {
		e.Snooze = Snooze{}
	}
}

// wakeNudge says what changed on pr since base that should wake the
// snooze, as a prompt for the agent, or returns "" if nothing should. It is
// one line, since a newline would send it.
func wakeNudge(base PRBaseline, pr PullRequest) string {
	baseHealth := base.Health
	if baseHealth == HealthUnknown {
		baseHealth = HealthClean
	}
	newHealth := pr.Health != HealthUnknown && pr.Health != baseHealth
	switch {
	case newHealth && pr.Health == HealthFailing:
		return "Checks are failing on " + pr.URL + ". Find out why and fix them."
	case newHealth && pr.Health == HealthChangesRequested:
		return "Changes were requested on " + pr.URL + ". Read the review and address it."
	case pr.Ready && !base.Ready:
		return pr.URL + " is ready to merge."
	case pr.ReviewActivityAt.After(base.ReviewActivityAt.Time):
		return "There are new review comments on " + pr.URL + ". Read them and address them."
	default:
		return ""
	}
}

// SetSnooze applies s, replacing any previous snooze.
func (e *Entry) SetSnooze(s Snooze) {
	e.Snooze = s.clone()
	e.PRWokeAt = unixtime.Time{}
	e.PRNudge = ""
}

// Revive ends a snooze, a settle and a shelving, and holds off auto-settle
// until a pull request resolves that had not resolved by now.
func (e *Entry) Revive(a Agent, now time.Time) {
	e.Snooze = Snooze{}
	e.PRWokeAt = unixtime.Time{}
	e.PRNudge = ""
	e.SettledAt = unixtime.Time{}
	e.ShelvedAt = unixtime.Time{}
	e.RevivedAt = unixtime.At(now)
	e.RevivedPRs = nil
	for _, pr := range a.PullRequests {
		if pr.Resolved() && !slices.Contains(e.RevivedPRs, pr.URL) {
			e.RevivedPRs = append(e.RevivedPRs, pr.URL)
		}
	}
}

// Settle records when the agent was settled, ending any snooze, shelving and
// earlier revival. The section follows the block, which the caller closes.
func (e *Entry) Settle(now time.Time) {
	e.SettledAt = unixtime.At(now)
	e.ShelvedAt = unixtime.Time{}
	e.Snooze = Snooze{}
	e.PRWokeAt = unixtime.Time{}
	e.PRNudge = ""
	e.RevivedAt = unixtime.Time{}
	e.RevivedPRs = nil
}

// Shelve records that the agent's tab closed while its family was snoozed,
// so it is reopened rather than settled.
func (e *Entry) Shelve(now time.Time) {
	e.ShelvedAt = unixtime.At(now)
}

// Unshelve records that the agent's tab is open again, leaving the rest as
// it was, so a snooze or a pull request wake carries on.
func (e *Entry) Unshelve() {
	e.ShelvedAt = unixtime.Time{}
}

// Shelved reports whether the agent's tab waits to be reopened.
func (e Entry) Shelved() bool {
	return !e.ShelvedAt.IsZero()
}

// Acknowledge records that the agent's tab was seen.
func (e *Entry) Acknowledge(now time.Time) {
	e.AcknowledgedAt = unixtime.At(now)
	e.LastVisitedAt = unixtime.At(now)
	e.PRWokeAt = unixtime.Time{}
	e.Review.Unseen = false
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
	return e.Snooze.Expired(now)
}

// Snoozed reports whether the agent is snoozed at now.
func (e Entry) Snoozed(now time.Time) bool {
	return e.Snooze.Active(now)
}

// WokeFromPR reports whether an until-pr snooze woke this entry for pull
// request activity and has not been acknowledged since.
func (e Entry) WokeFromPR() bool {
	return !e.PRWokeAt.IsZero() && !e.Acknowledged()
}

// NudgeDue returns the nudge to type into the agent's prompt now: one is
// pending and the agent has stopped at its prompt. A blocked agent shows a
// question or a permission dialog, which typing would answer. A pull
// request's nudge goes before a pre-review's.
func (e Entry) NudgeDue(a Agent) (string, bool) {
	nudge := cmp.Or(e.PRNudge, e.Review.Nudge)
	return nudge, nudge != "" && a.HasBlock && a.Finished()
}

// Nudged records that the nudge NudgeDue returned was typed.
func (e *Entry) Nudged() {
	if e.PRNudge != "" {
		e.PRNudge = ""
		return
	}
	e.Review.Nudge = ""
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
