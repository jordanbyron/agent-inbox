package harness

import (
	"context"
	"time"
)

// StatusFinder infers OSC 7501 status records for a harness that does not
// report them to Rex on its own.
type StatusFinder interface {
	// FindStatus returns the agent's current status records in OSC 7501's
	// terms, and nil when the harness has written nothing for it yet.
	FindStatus(ctx context.Context, q StatusQuery) ([]StatusRecord, error)
}

// StatusQuery names the agent whose status to infer, and the home directory
// that holds the harness's files.
type StatusQuery struct {
	Home      string
	Dir       string
	SessionID string
	Began     time.Time
}

// StatusRecord is one inferred OSC 7501 status record: empty ID for the root
// agent, a non-empty ID for a child such as a sub-agent.
type StatusRecord struct {
	ID    string
	State string
	Kind  string
	Title string
	Msg   string
}
