// Package snapshot holds the rows as the list shows them: what the watcher
// writes to snapshot.json and every view reads.
package snapshot

import (
	"cmp"
	"encoding/json"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

// FreshFor is how old a snapshot can be and still count as current.
const FreshFor = 15 * time.Second

// Order is the order the list draws its sections in.
var Order = []triage.Section{
	triage.SectionPinned,
	triage.SectionNeedsYou,
	triage.SectionActive,
	triage.SectionWorking,
	triage.SectionSnoozed,
	triage.SectionSettled,
}

// Snapshot is one moment of the inbox, as the watcher saw it.
type Snapshot struct {
	WatcherVersion string `json:"version"`
	// Latest is the newest agent-inbox release, as the watcher last heard.
	Latest string `json:"latest,omitempty"`
	// GHMissing says the watcher can't find gh, so no pull request updates.
	GHMissing bool `json:"gh_missing,omitempty"`
	// Sections are in Order, each with its rows already sorted.
	Sections []Section `json:"sections"`
}

// Section is one section of the list and its rows.
type Section struct {
	Name triage.Section `json:"name"`
	Rows []Row          `json:"rows"`
}

// New groups rows into every section in Order, sorting each by sort. A
// section with no rows is kept, empty.
func New(version string, rows map[triage.Section][]Row, sort Sort) Snapshot {
	s := Snapshot{WatcherVersion: version}
	for _, name := range Order {
		s.Sections = append(s.Sections, Section{Name: name, Rows: SortRows(name, rows[name], sort)})
	}
	return s
}

// Rows returns every row, section by section.
func (s Snapshot) Rows() []Row {
	var all []Row
	for _, sec := range s.Sections {
		all = append(all, sec.Rows...)
	}
	return all
}

// Find returns the row with the given key.
func (s Snapshot) Find(key string) (Row, bool) {
	for _, row := range s.Rows() {
		if row.Key == key {
			return row, true
		}
	}
	return Row{}, false
}

type sectionRowJSON struct {
	Row
	Section triage.Section `json:"section"`
}

// MarshalRowsJSON encodes every row in list order as a JSON array, each
// object carrying its section alongside the row's fields.
func (s Snapshot) MarshalRowsJSON() ([]byte, error) {
	rows := []sectionRowJSON{}
	for _, sec := range s.Sections {
		for _, row := range sec.Rows {
			rows = append(rows, sectionRowJSON{
				Row:     row,
				Section: sec.Name,
			})
		}
	}
	return json.MarshalIndent(rows, "", "  ")
}

// Kind is what a blocked agent is waiting for.
type Kind string

// The kinds of block OSC 7501 reports.
const (
	KindNone       Kind = ""
	KindPermission Kind = "permission"
	KindQuestion   Kind = "question"
	KindAuth       Kind = "auth"
)

// Row is one agent as the list draws it.
type Row struct {
	// Key is the agent id of a launched agent, or the block id of a found one.
	Key string `json:"key"`
	// Label is what the row is called: the alias if one is set, else the
	// agent's name.
	Label   string        `json:"label"`
	Alias   string        `json:"alias,omitempty"`
	Harness string        `json:"harness"`
	Status  triage.Status `json:"status"`
	Kind    Kind          `json:"kind,omitempty"`
	// Detail is the msg of the agent's last OSC 7501 report.
	Detail string `json:"detail,omitempty"`
	Dir    string `json:"dir,omitempty"`
	// Repo is the main checkout of the repository a worktree in Dir
	// belongs to, empty when Dir is not a worktree or that is unknown.
	Repo string `json:"repo,omitempty"`
	// RexSession, RexWindow and RexBlock are empty for an agent with no block.
	RexSession    string        `json:"rex_session,omitempty"`
	RexWindow     string        `json:"rex_window,omitempty"`
	RexBlock      string        `json:"rex_block,omitempty"`
	Unread        bool          `json:"unread,omitempty"`
	Read          bool          `json:"read,omitempty"`
	PinnedAt      unixtime.Time `json:"pinned_at,omitzero"`
	Snooze        triage.Snooze `json:"snooze,omitzero"`
	CanSnoozePR   bool          `json:"can_snooze_pr,omitempty"`
	StateSince    unixtime.Time `json:"state_since,omitzero"`
	Began         unixtime.Time `json:"began,omitzero"`
	WaitingOnWork bool          `json:"waiting_on_work,omitempty"`
	// PRWoke is whether a pull request change woke the agent from a snooze
	// and its tab hasn't been seen since.
	PRWoke bool `json:"pr_woke,omitempty"`
	// PullRequests has the headline pull request first.
	PullRequests []state.PullRequest `json:"pull_requests,omitempty"`
	// Launched is whether agent-inbox started it, so it has a record.
	Launched bool `json:"launched,omitempty"`
	// Parent is the key of the agent that started this one, if any.
	Parent string `json:"parent,omitempty"`
	// Closed marks a child whose block closed while its root lives.
	Closed bool `json:"closed,omitempty"`
	// Reviewer marks an agent started to pre-review its parent's changes.
	Reviewer bool `json:"reviewer,omitempty"`
	// Review is the latest pre-review of the agent's changes, and zero when
	// there is none or the agent has worked since.
	Review Review `json:"review,omitzero"`
}

// ReviewPending is a Review's State while its reviewer has not reported.
const ReviewPending = "pending"

// Review is a pre-review as a row shows it.
type Review struct {
	// State is ReviewPending, or the verdict as triage names it.
	State    string `json:"state"`
	Findings int    `json:"findings,omitempty"`
	Summary  string `json:"summary,omitempty"`
	// Reviewer is the key of the agent that did it.
	Reviewer string `json:"reviewer,omitempty"`
}

// ReviewOf returns r as a row shows it.
func ReviewOf(r triage.Review) Review {
	if r.Reviewer == "" || r.Outdated {
		return Review{}
	}
	return Review{
		State:    cmp.Or(string(r.Verdict), ReviewPending),
		Findings: r.Findings,
		Summary:  r.Summary,
		Reviewer: r.Reviewer,
	}
}

// Pinned reports whether the row is pinned.
func (r Row) Pinned() bool {
	return !r.PinnedAt.IsZero()
}

// Headline returns the pull request the row leads with.
func (r Row) Headline() (state.PullRequest, bool) {
	if len(r.PullRequests) == 0 {
		return state.PullRequest{}, false
	}
	return r.PullRequests[0], true
}
