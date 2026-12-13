package watcher

import (
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// rolled is what one row shows of a block's status records.
type rolled struct {
	status        triage.Status
	waitingOnWork bool
	anyWorking    bool
	kind          string
	msg           string
	title         string
	openWork      []snapshot.Work
}

// rollUp sums a block's status records into one row's status. Rex does no
// roll-up of child records, so this is the only place a sub-agent's status
// reaches its row. A block with no records yet is starting.
//
// The root record gives the kind, msg and title, except when a child is
// the one that needs you: an error outranks a block, and the root speaks
// first between equals.
func rollUp(records []rex.StatusRecord) rolled {
	root, hasRoot := rootRecord(records)
	r := rolled{status: triage.StatusStarting, kind: root.Kind, msg: root.Msg, title: root.Title}
	if hasRoot {
		r.status = statusOf(root)
	}

	var needsYou *rex.StatusRecord
	for i, rec := range records {
		if rec.ID != "" && isOpen(rec) {
			r.openWork = append(r.openWork, snapshot.Work{What: workKind(rec), Title: rec.Title, Status: statusOf(rec)})
		}
		switch statusOf(rec) {
		case triage.StatusWorking:
			r.anyWorking = true
		case triage.StatusBlocked, triage.StatusError:
			if needsYou == nil || outranks(rec, *needsYou) {
				needsYou = &records[i]
			}
		}
	}

	switch {
	case needsYou != nil:
		r.status = statusOf(*needsYou)
		if needsYou.ID != "" {
			r.kind, r.msg = needsYou.Kind, needsYou.Msg
		}
	case r.anyWorking:
		r.waitingOnWork = hasRoot && r.status != triage.StatusWorking
		r.status = triage.StatusWorking
	}
	return r
}

// isOpen is whether a child record stands for work still under way. Claude
// Code removes a child's record when its work ends, so a done, idle or
// failed child is another harness's, and finished.
func isOpen(rec rex.StatusRecord) bool {
	s := statusOf(rec)
	return s == triage.StatusWorking || s == triage.StatusBlocked
}

// workKind reads what a Claude Code child record stands for from its id,
// the only thing that tells them apart: a sub-agent's is "a" and 16 hex
// digits, a background shell's "b" and 8 characters.
func workKind(rec rex.StatusRecord) snapshot.WorkKind {
	switch {
	case rec.EffectiveApp != "claude-code":
		return snapshot.WorkTask
	case len(rec.ID) == 17 && strings.HasPrefix(rec.ID, "a"):
		return snapshot.WorkAgent
	case len(rec.ID) == 9 && strings.HasPrefix(rec.ID, "b"):
		return snapshot.WorkShell
	default:
		return snapshot.WorkTask
	}
}

func outranks(rec, other rex.StatusRecord) bool {
	if statusOf(rec) != statusOf(other) {
		return statusOf(rec) == triage.StatusError
	}
	return rec.ID == ""
}

func rootRecord(records []rex.StatusRecord) (rex.StatusRecord, bool) {
	for _, rec := range records {
		if rec.ID == "" {
			return rec, true
		}
	}
	return rex.StatusRecord{}, false
}

// statusOf reads a record's status. OSC 7501 has only the five words; a status
// this build doesn't know reads as idle, which asks nothing of you.
func statusOf(rec rex.StatusRecord) triage.Status {
	switch s := triage.Status(rec.State); s {
	case triage.StatusIdle, triage.StatusWorking, triage.StatusDone, triage.StatusBlocked, triage.StatusError:
		return s
	default:
		return triage.StatusIdle
	}
}
