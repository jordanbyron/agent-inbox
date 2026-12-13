package watcher

import (
	"testing"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

type Identity struct {
	Key      string
	Launched bool
	Harness  string
}

func Identify(blockID, label string, records []rex.StatusRecord, held map[string]state.Record, harnesses harness.Set) (Identity, bool) {
	id, ok := identify(blockID, label, records, held, harnesses)
	return Identity{Key: id.key, Launched: id.launched, Harness: id.harness}, ok
}

type Rolled struct {
	Status        triage.Status
	WaitingOnWork bool
	Kind          string
	Msg           string
	Title         string
	OpenWork      []snapshot.Work
}

func RollUp(records []rex.StatusRecord) Rolled {
	r := rollUp(records)
	return Rolled{Status: r.status, WaitingOnWork: r.waitingOnWork, Kind: r.kind, Msg: r.msg, Title: r.title, OpenWork: r.openWork}
}

var Label = label

// FamilyKeys runs families on agents with the given keys and returns each
// resulting family's member keys, root first.
func FamilyKeys(keys []string, st *state.State) [][]string {
	agents := make([]sighting, len(keys))
	for i, k := range keys {
		agents[i] = sighting{key: k}
	}
	var out [][]string
	for _, f := range families(agents, st) {
		var memberKeys []string
		for _, m := range f.members() {
			memberKeys = append(memberKeys, m.key)
		}
		out = append(out, memberKeys)
	}
	return out
}

// Placed is an agent as adopt sees it: in tab Window of session "s"
// unless it has closed, and working in Dir.
type Placed struct {
	Key      string
	Launched bool
	Window   string
	Dir      string
}

// Adopt runs adopt on st with the agents placed.
func Adopt(st *state.State, placed []Placed) {
	agents := make([]sighting, len(placed))
	for i, p := range placed {
		a := sighting{key: p.Key, launched: p.Launched, sessionID: "s"}
		if p.Launched {
			a.record.Dir = p.Dir
		}
		if p.Window != "" {
			a.block = &block{id: p.Key, windowID: p.Window, dir: p.Dir}
		}
		agents[i] = a
	}
	adopt(st, agents)
}

// ShortenTimeouts bounds the watcher's gh, git and reap work by d for the
// rest of the test.
func ShortenTimeouts(t *testing.T, d time.Duration) {
	find, reap := findTimeout, reapTimeout
	findTimeout, reapTimeout = d, d
	t.Cleanup(func() { findTimeout, reapTimeout = find, reap })
}

const ServerProbes = serverProbes

const ReopenRetryAfter = reopenRetryAfter
