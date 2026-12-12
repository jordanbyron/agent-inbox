// Package state keeps what agent-inbox remembers on disk for one Rex server:
// the state file and its lock, the watcher's snapshot and the watcher lock.
package state

import (
	"cmp"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

// Version is the format of state.json this build writes. Store.Read also
// upgrades format version 1 in memory.
const Version = 2

// State is everything state.json holds. Read and Update return one with
// every map made, so a caller can add to them straight away.
type State struct {
	// Records are the launched agents, keyed by agent id.
	Records map[string]Record `json:"records"`
	// Entries are the triage entries, keyed by agent key.
	Entries map[string]triage.Entry `json:"entries"`
	// PullRequests are the pull requests found for each agent, keyed by
	// agent key.
	PullRequests map[string][]PullRequest `json:"pull_requests"`
	// Adopted gives, for each found agent the watcher has placed, keyed by
	// its block id, the launched agent whose family took it, or "" for one
	// left on its own.
	Adopted map[string]string `json:"adopted,omitempty"`
	// LastDir is the directory last chosen in the new-agent form, where the
	// form starts next time.
	LastDir string `json:"last_dir,omitempty"`
	// LastChoices are the harness and its picks last started from the
	// form, which it starts on next time.
	LastChoices Choices `json:"last_choices,omitzero"`
	// Runners are the harness, model and effort combinations started from
	// the form, most recent first.
	Runners []Runner `json:"runners,omitempty"`
	// Dirs are the directories agents were started in from the form, most
	// recent first.
	Dirs []DirUse `json:"dirs,omitempty"`

	extra unknown.Fields
}

// Runner is who runs an agent: a harness with its model and effort, ""
// where the harness offers none, and how often and lately it was picked.
type Runner struct {
	Harness string        `json:"harness"`
	Model   string        `json:"model,omitempty"`
	Effort  string        `json:"effort,omitempty"`
	Uses    int           `json:"uses,omitempty"`
	Last    unixtime.Time `json:"last,omitzero"`

	extra unknown.Fields
}

// UnmarshalJSON reads a Runner, keeping the fields it does not know.
func (r *Runner) UnmarshalJSON(data []byte) error {
	type plain Runner
	extra, err := unknown.Unmarshal(data, (*plain)(r))
	r.extra = extra
	return err
}

// MarshalJSON writes a Runner with the fields it was read with but does not
// know.
func (r Runner) MarshalJSON() ([]byte, error) {
	type plain Runner
	return unknown.Marshal(plain(r), r.extra)
}

// DirUse is a directory an agent was started in, and how often and lately.
type DirUse struct {
	Dir  string        `json:"dir"`
	Uses int           `json:"uses,omitempty"`
	Last unixtime.Time `json:"last,omitzero"`

	extra unknown.Fields
}

// UnmarshalJSON reads a DirUse, keeping the fields it does not know.
func (d *DirUse) UnmarshalJSON(data []byte) error {
	type plain DirUse
	extra, err := unknown.Unmarshal(data, (*plain)(d))
	d.extra = extra
	return err
}

// MarshalJSON writes a DirUse with the fields it was read with but does not
// know.
func (d DirUse) MarshalJSON() ([]byte, error) {
	type plain DirUse
	return unknown.Marshal(plain(d), d.extra)
}

// MaxRunners is how many combinations Runners keeps.
const MaxRunners = 8

// MaxDirs is how many directories Dirs keeps.
const MaxDirs = 20

// Ran puts r first in Runners, once, counting the use, and drops the
// oldest past MaxRunners. A runner kept before uses were counted counts as
// used once.
func (s *State) Ran(r Runner, at time.Time) {
	r.Uses, r.Last = 1, unixtime.At(at)
	runners := []Runner{r}
	for _, old := range s.Runners {
		switch {
		case old.Harness == r.Harness && old.Model == r.Model && old.Effort == r.Effort:
			runners[0].Uses = max(old.Uses, 1) + 1
			runners[0].extra = old.extra
		case len(runners) < MaxRunners:
			runners = append(runners, old)
		}
	}
	s.Runners = runners
}

// UsedDir puts dir first in Dirs, once, counting the use, and drops the
// oldest past MaxDirs.
func (s *State) UsedDir(dir string, at time.Time) {
	dirs := []DirUse{{Dir: dir, Uses: 1, Last: unixtime.At(at)}}
	for _, old := range s.Dirs {
		switch {
		case old.Dir == dir:
			dirs[0].Uses = max(old.Uses, 1) + 1
			dirs[0].extra = old.extra
		case len(dirs) < MaxDirs:
			dirs = append(dirs, old)
		}
	}
	s.Dirs = dirs
}

// Choices are the form's picks for a harness, "" where it offers none.
type Choices struct {
	Harness     string `json:"harness"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
	Permissions string `json:"permissions,omitempty"`

	extra unknown.Fields
}

// UnmarshalJSON reads Choices, keeping the fields it does not know.
func (c *Choices) UnmarshalJSON(data []byte) error {
	type plain Choices
	extra, err := unknown.Unmarshal(data, (*plain)(c))
	c.extra = extra
	return err
}

// MarshalJSON writes Choices with the fields they were read with but do not
// know.
func (c Choices) MarshalJSON() ([]byte, error) {
	type plain Choices
	return unknown.Marshal(plain(c), c.extra)
}

func emptyState() *State {
	s := &State{}
	s.makeMaps()
	return s
}

func (s *State) makeMaps() {
	if s.Records == nil {
		s.Records = map[string]Record{}
	}
	if s.Entries == nil {
		s.Entries = map[string]triage.Entry{}
	}
	if s.PullRequests == nil {
		s.PullRequests = map[string][]PullRequest{}
	}
	if s.Adopted == nil {
		s.Adopted = map[string]string{}
	}
}

type stateFile struct {
	Version int `json:"version"`
	State
}

func (f *stateFile) UnmarshalJSON(data []byte) error {
	type plain stateFile
	extra, err := unknown.Unmarshal(data, (*plain)(f))
	f.extra = extra
	return err
}

func (f stateFile) MarshalJSON() ([]byte, error) {
	type plain stateFile
	return unknown.Marshal(plain(f), f.extra)
}

// Record is what agent-inbox remembers about an agent it launched.
type Record struct {
	Harness string `json:"harness"`
	// SessionID is the harness's own id for the conversation, which its
	// resume command takes.
	SessionID string `json:"session_id,omitempty"`
	// Name is what the agent was launched as: the name typed in the form,
	// or one made from the prompt. Its worktree and branch are named for it.
	Name string `json:"name"`
	// Title is the harness's own title for the conversation, which the
	// watcher keeps up to date. It is empty until the harness gives one.
	Title string `json:"title,omitempty"`
	Dir   string `json:"dir"`
	// Model is the model it was started on as the form or --model named
	// it: "default", an alias such as "opus", or a full id.
	Model string `json:"model,omitempty"`
	// Worktree and Branch are empty for an agent started without a worktree.
	Worktree string `json:"worktree,omitempty"`
	// Repo is the main checkout the worktree was made from, empty for an
	// agent started without a worktree and for one started before it was
	// kept.
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch,omitempty"`
	// Parent is the id of the agent that launched this one, if any.
	Parent     string        `json:"parent,omitempty"`
	RexSession string        `json:"rex_session"`
	Began      unixtime.Time `json:"began,omitzero"`

	extra unknown.Fields
}

// UnmarshalJSON reads a Record, keeping the fields it does not know.
func (r *Record) UnmarshalJSON(data []byte) error {
	type plain Record
	extra, err := unknown.Unmarshal(data, (*plain)(r))
	r.extra = extra
	return err
}

// MarshalJSON writes a Record with the fields it was read with but does not
// know.
func (r Record) MarshalJSON() ([]byte, error) {
	type plain Record
	return unknown.Marshal(plain(r), r.extra)
}

// Label is what the agent is called: the harness's title once it has one,
// else its name.
func (r Record) Label() string {
	return cmp.Or(r.Title, r.Name)
}

// PRState is gh's word for whether a pull request is open, merged or closed.
type PRState string

// The states a pull request can be in. PRStateUnknown means gh has not said.
// gh reports a draft as OPEN plus isDraft; it is kept as DRAFT here.
const (
	PRStateUnknown PRState = ""
	PRStateOpen    PRState = "OPEN"
	PRStateDraft   PRState = "DRAFT"
	PRStateMerged  PRState = "MERGED"
	PRStateClosed  PRState = "CLOSED"
)

// Source is how a pull request came to be an agent's.
type Source string

const (
	// SourceBranch is a branch checked out in the agent's worktree.
	SourceBranch Source = "branch"
	// SourceCapture is a link read from the agent's terminal.
	SourceCapture Source = "capture"
	// SourceLinked is a link you gave it by hand.
	SourceLinked Source = "linked"
)

// PullRequest is what is remembered about one of an agent's pull requests,
// so it outlives the block it was found in.
type PullRequest struct {
	URL               string        `json:"url"`
	Number            int           `json:"number,omitempty"`
	Title             string        `json:"title,omitempty"`
	State             PRState       `json:"state,omitempty"`
	Health            triage.Health `json:"health,omitempty"`
	Ready             bool          `json:"ready,omitempty"`
	UnresolvedThreads int           `json:"unresolved_threads,omitempty"`
	ReviewActivityAt  unixtime.Time `json:"review_activity_at,omitzero"`
	// ResolvedAt is when it was merged or closed, and zero while it is open
	// or gh has not said when.
	ResolvedAt unixtime.Time `json:"resolved_at,omitzero"`
	Source     Source        `json:"source"`

	extra unknown.Fields
}

// UnmarshalJSON reads a PullRequest, keeping the fields it does not know.
func (pr *PullRequest) UnmarshalJSON(data []byte) error {
	type plain PullRequest
	extra, err := unknown.Unmarshal(data, (*plain)(pr))
	pr.extra = extra
	return err
}

// MarshalJSON writes a PullRequest with the fields it was read with but does
// not know.
func (pr PullRequest) MarshalJSON() ([]byte, error) {
	type plain PullRequest
	return unknown.Marshal(plain(pr), pr.extra)
}

// Open reports whether gh has described the pull request as open or draft.
func (pr PullRequest) Open() bool {
	return pr.State == PRStateOpen || pr.State == PRStateDraft
}

// Triage returns what the triage rules need to know about the pull request.
func (pr PullRequest) Triage() triage.PullRequest {
	return triage.PullRequest{
		URL:              pr.URL,
		Known:            pr.State != PRStateUnknown,
		Open:             pr.Open(),
		Draft:            pr.State == PRStateDraft,
		Health:           pr.Health,
		Ready:            pr.Ready,
		ReviewActivityAt: pr.ReviewActivityAt.Time,
		ResolvedAt:       pr.ResolvedAt.Time,
	}
}

// TriagePullRequests returns what the triage rules need to know about each pull request.
func TriagePullRequests(prs []PullRequest) []triage.PullRequest {
	out := make([]triage.PullRequest, 0, len(prs))
	for _, pr := range prs {
		out = append(out, pr.Triage())
	}
	return out
}
