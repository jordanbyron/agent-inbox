package watcher_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

func TestReconnectsWhenStreamEndsAndServerStays(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, block, working)
	tw.waitRow("a1", hasStatus(triage.StatusWorking))

	tw.rex.GoAway()
	tw.waitLog("reconnecting")
	// Lost with the stream, and found again by the scan after reconnecting.
	tw.status(work, block, blocked)
	tw.clock.Advance(time.Second)
	tw.waitSection("a1", needsYou)

	tw.status(work, block, idle)
	tw.waitRow("a1", hasStatus(triage.StatusIdle))
}

func TestExitsWhenServerGoes(t *testing.T) {
	tw := newTestWatcher(t)
	tw.rex.AddSession("work")
	tw.start()

	tw.rex.Shutdown()
	for failed := 1; failed < watcher.ServerProbes; failed++ {
		require.Eventually(t, func() bool { return strings.Count(tw.log.String(), "didn't answer") >= failed },
			waitFor, time.Millisecond, "probe %d:\n%s", failed, tw.log)
		tw.clock.Advance(time.Second)
	}
	select {
	case err := <-tw.done:
		require.NoError(t, err)
		tw.done <- nil
	case <-time.After(waitFor):
		require.FailNow(t, "the watcher kept running without its server")
	}
	require.Contains(t, tw.log.String(), "the Rex server is gone")
}

func TestHeartbeatRewritesUnchangedSnapshot(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.start()
	first := tw.waitSnapshot(func(s snapshot.Snapshot) bool { return len(s.Rows()) == 1 })
	require.Equal(t, "v-test", first.WatcherVersion)
	statePath := filepath.Join(tw.dir, "state.json")
	before, err := os.ReadFile(statePath)
	require.NoError(t, err)
	written := fileInfo(t, statePath).ModTime()

	tw.clock.Advance(watcher.HeartbeatEvery)
	require.Eventually(t, func() bool {
		_, at, ok := tw.readSnapshot()
		return ok && at.Equal(t0.Add(watcher.HeartbeatEvery))
	}, waitFor, time.Millisecond)
	again, _, _ := tw.readSnapshot()
	require.Equal(t, first, again)

	after, err := os.ReadFile(statePath)
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, after))
	require.Equal(t, written, fileInfo(t, statePath).ModTime(), "nothing changed, so state.json was not written")
}

// A block that isn't a terminal has no program status to give.
func TestStartsBesideABlockWithNoStatus(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, other := tw.tab(work, "")
	tw.rex.NoStatus(other)
	_, block := tw.tab(work, "agent-inbox:a1")
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })

	tw.start()

	tw.waitRow("a1", hasStatus(triage.StatusIdle))
}

func TestOutlastsABriefOutage(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()

	tw.rex.Shutdown()
	tw.waitLog("the Rex server didn't answer")
	tw.rex.Recover()
	tw.clock.Advance(time.Second)
	tw.waitLog("reconnected")

	tw.status(work, block, idle)
	tw.waitRow("a1", hasStatus(triage.StatusIdle))
}
