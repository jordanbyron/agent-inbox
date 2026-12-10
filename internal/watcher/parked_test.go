package watcher_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

func TestClosingAPaneClosesATabLeftWithOnlyTheParkedInbox(t *testing.T) {
	cases := []struct {
		name      string
		other     string
		showTab   bool
		closeWhat string
		wantClose bool
	}{
		{
			name:      "closing the agent closes the parked inbox with it, even while shown",
			showTab:   true,
			closeWhat: "agent",
			wantClose: true,
		},
		{
			name:      "closing the agent keeps the tab when another pane sits beside it",
			other:     "shell",
			closeWhat: "agent",
			wantClose: false,
		},
		{
			name:      "closing the parked inbox leaves the agent open",
			closeWhat: "parked",
			wantClose: false,
		},
		{
			name:      "closing an agent beside an unlabeled pane leaves the tab open",
			other:     "",
			closeWhat: "agent-no-parked",
			wantClose: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tw := newTestWatcher(t)
			work := tw.rex.AddSession("work")
			tab, agent := tw.tab(work, "agent-inbox:a1")
			var parked string
			if c.closeWhat != "agent-no-parked" {
				var err error
				parked, err = tw.rex.AddBlock(work, tab, rex.ParkedLabel)
				require.NoError(t, err)
			}
			var other string
			if c.other != "" || c.closeWhat == "agent-no-parked" {
				var err error
				other, err = tw.rex.AddBlock(work, tab, c.other)
				require.NoError(t, err)
			}
			tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
			app := tw.rex.AddApp("Rex", work)
			tw.start()
			tw.status(work, agent, idle)
			tw.waitSection("a1", active)
			if c.showTab {
				require.NoError(t, tw.rex.Display(app, work, tab))
				tw.waitLog(heardApp)
			}

			switch c.closeWhat {
			case "parked":
				require.NoError(t, tw.rex.ExitBlock(work, parked))
				tw.clock.Advance(time.Second)
				// Sync on a status update to ensure the watcher processed the close.
				tw.status(work, agent, working)
				tw.waitRow("a1", hasStatus(triage.StatusWorking))
			default:
				require.NoError(t, tw.rex.ExitBlock(work, agent))
				tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == "" })
			}

			if c.wantClose {
				require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
				return
			}
			require.Empty(t, tw.rex.ClosedWindows())

			// Once the last remaining non-parked pane closes too, the tab closes.
			if c.other != "" && other != "" {
				require.NoError(t, tw.rex.ExitBlock(work, other))
				tw.waitLog("closed a tab left with only the parked inbox")
				require.Equal(t, []string{tab}, tw.rex.ClosedWindows())
			}
		})
	}
}

func TestParkedOnlyTabOpenAtStartIsLeftAlone(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	_, _ = tw.tab(work, rex.ParkedLabel)
	_, agent := tw.tab(work, "agent-inbox:a1")
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, agent, idle)
	tw.waitSection("a1", active)

	require.Empty(t, tw.rex.ClosedWindows())
}

func TestDestroyingASessionWithAParkedInboxLogsNoError(t *testing.T) {
	tw := newTestWatcher(t)
	work := tw.rex.AddSession("work")
	tab, agent := tw.tab(work, "agent-inbox:a1")
	_, err := tw.rex.AddBlock(work, tab, rex.ParkedLabel)
	require.NoError(t, err)
	tw.edit(func(st *state.State) { st.Records["a1"] = launched(work, "/r/app") })
	tw.start()
	tw.status(work, agent, idle)
	tw.waitSection("a1", active)

	require.NoError(t, tw.rex.RemoveSession(work))
	tw.waitRow("a1", func(r snapshot.Row) bool { return r.RexBlock == "" })
	require.NotContains(t, tw.log.String(), "level=ERROR")
}
