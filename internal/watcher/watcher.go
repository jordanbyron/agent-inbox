// Package watcher is the one process per Rex server that observes Rex,
// applies the triage rules, finds pull requests and writes the snapshot
// every view reads.
package watcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/reap"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

// HeartbeatEvery is how often the snapshot is rewritten when nothing changed.
const HeartbeatEvery = 5 * time.Second

const (
	// tickEvery is how often the clock alone can change something: a
	// snooze waking, a heartbeat, a refresh coming due.
	tickEvery = time.Second
	// branchScanEvery is how often a launched agent's worktree is checked
	// for new branches between turns.
	branchScanEvery = 2 * time.Minute
	// titleScanEvery is how often a launched agent's harness is asked for
	// the title it has given the conversation.
	titleScanEvery = 30 * time.Second
	// statusScanEvery is how often a launched agent whose harness has a
	// StatusFinder is polled on disk while Rex reports no records for it.
	statusScanEvery = 2 * time.Second
	reapEvery       = 10 * time.Minute
	// reopenRetryAfter is how long a failed reopen waits to be tried again.
	reopenRetryAfter = time.Minute
	releaseEvery     = time.Hour
	// usageEvery is how often the harnesses are asked how much of their
	// subscriptions they've used, each ask starting one of their programs.
	usageEvery = 5 * time.Minute
	// usageKeptFor is how long a harness's last answer stands while it
	// fails to answer again, after which the form shows none rather than
	// numbers that may have climbed since.
	usageKeptFor = 30 * time.Minute
	// serverProbes is how many times running, a tick apart, the server
	// must fail to answer before the watcher takes it as gone. A sleep and
	// wake or a hiccup ends the event stream too.
	serverProbes = 5
)

// Each finder job, reap sweep, release check and usage ask gets a deadline,
// since one that hung would stall whatever waits on it for good. A rex call
// needs none: the rex CLI gives up on its own after 10 seconds.
var (
	findTimeout = time.Minute
	reapTimeout = 2 * time.Minute
)

// Options is what Run needs from outside.
type Options struct {
	Rex   Rex
	GH    pulls.Runner
	Git   worktree.Git
	Clock Clock
	// StateDir is the Rex server's state directory, from state.Dir.
	StateDir string
	// Home holds the harnesses' own files, where their sessions, statuses
	// and titles are read.
	Home   string
	Config config.Config
	// Version is this binary's, written into the lock and the snapshot.
	Version string
	// Log is where the watcher says what it did; nil discards it.
	Log *slog.Logger
	// Deleter deletes what Config.Reap reaps; nil reaps nothing.
	Deleter reap.Deleter
	// Reopener reopens the tabs closed for a snooze when it ends; nil
	// leaves them closed.
	Reopener Reopener
	// Releases is asked for the newest release; nil never asks.
	Releases Releases
	// Asker runs the harnesses' programs to ask for their usage; nil never
	// asks.
	Asker harness.Asker
}

// Run takes the watcher lock and watches Rex until ctx ends or the Rex
// server goes away, and then returns nil. It returns nil at once when a
// watcher of the same version holds the lock, and asks one of another
// version to exit and takes over from it.
func Run(ctx context.Context, opts Options) error {
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	store := state.New(opts.StateDir)
	lock, err := takeLock(ctx, store, opts.Version, opts.Log)
	if errors.Is(err, errSameVersion) {
		opts.Log.Info("another watcher of this version is running", "version", opts.Version)
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()

	opts.Log.Info("watching", "version", opts.Version, "dir", opts.StateDir)
	w, err := newWatcher(opts, store)
	if err != nil {
		return fmt.Errorf("starting the watcher: %w", err)
	}
	return w.run(ctx)
}
