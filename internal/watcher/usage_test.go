package watcher_test

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
)

// fakeAsker plays Claude Code answering get_usage with a session window
// used percent, or failing with err, and counts the asks.
type fakeAsker struct {
	mu      sync.Mutex
	percent int
	err     error
	asked   int
}

func (a *fakeAsker) Ask(_ context.Context, argv, _ []string, answers func([]byte) bool) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if argv[0] != "claude" {
		return nil, errors.New("exec: " + argv[0] + ": not found")
	}
	a.asked++
	if a.err != nil {
		return nil, a.err
	}
	line := []byte(`{"type":"control_response","response":{"subtype":"success","request_id":"usage","response":{"rate_limits":{"limits":[{"group":"session","percent_precise":` +
		strconv.Itoa(a.percent) + `}]}}}}`)
	if !answers(line) {
		return nil, errors.New("not an answer")
	}
	return bytes.Clone(line), nil
}

func (a *fakeAsker) set(percent int, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.percent, a.err = percent, err
}

func (a *fakeAsker) asks() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

func sessionUsed(percent int) func(snapshot.Snapshot) bool {
	return func(s snapshot.Snapshot) bool {
		w := s.Usage["claude"]
		return len(w) == 1 && w[0].Span == 5*time.Hour && w[0].UsedPercent == percent
	}
}

func TestTheSnapshotCarriesTheHarnessesUsage(t *testing.T) {
	tw := newTestWatcher(t)
	asker := &fakeAsker{percent: 2}
	tw.asker = asker
	tw.start()

	t.Run("it asks at the start", func(t *testing.T) {
		tw.waitSnapshot(sessionUsed(2))
		require.Equal(t, 1, asker.asks())
	})

	t.Run("and not again within five minutes", func(t *testing.T) {
		asker.set(3, nil)
		tw.clock.Advance(4 * time.Minute)
		tw.heartbeat()
		require.Equal(t, 1, asker.asks())
	})

	t.Run("a failed ask keeps what the harness last said", func(t *testing.T) {
		asker.set(0, errors.New("not logged in"))
		tw.clock.Advance(2 * time.Minute)
		tw.waitLog("not logged in")
		tw.heartbeat()
		snap, _, _ := tw.readSnapshot()
		require.True(t, sessionUsed(2)(snap))
	})

	t.Run("the next ask brings the new usage", func(*testing.T) {
		asker.set(4, nil)
		tw.clock.Advance(5 * time.Minute)
		tw.waitSnapshot(sessionUsed(4))
	})

	t.Run("an answer goes once it's half an hour old", func(t *testing.T) {
		asker.set(0, errors.New("not logged in"))
		for range 7 {
			tw.clock.Advance(5 * time.Minute)
			tw.heartbeat()
		}
		tw.waitSnapshot(func(s snapshot.Snapshot) bool { return s.Usage["claude"] == nil })
	})
}
