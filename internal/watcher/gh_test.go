package watcher_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
)

func TestTheSnapshotSaysWhenGHIsMissing(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, block := tw.tab(work, "agent-inbox:a1")
	require.NoError(t, tw.rex.SetStatus(work, block, idle))
	tw.gh.setMissing(true)
	tw.edit(func(st *state.State) {
		st.Records["a1"] = launched(work, "/r/app")
		st.PullRequests["a1"] = []state.PullRequest{{URL: prURL(912), Number: 912, Source: state.SourceCapture}}
	})
	tw.start()

	t.Run("a refresh that can't find gh says so", func(*testing.T) {
		tw.clock.Advance(time.Second)
		tw.waitSnapshot(func(s snapshot.Snapshot) bool { return s.GHMissing })
	})

	t.Run("the next refresh that finds it clears it", func(*testing.T) {
		tw.gh.setMissing(false)
		tw.gh.set(912, ghPR{state: "OPEN"}, "")
		tw.clock.Advance(pulls.RefreshAfter)
		tw.waitSnapshot(func(s snapshot.Snapshot) bool { return !s.GHMissing })
		tw.waitRow("a1", headline(state.PRStateOpen))
	})
}
