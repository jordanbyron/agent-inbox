package list_test

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
)

const runningNightly = "v0.14.0-nightly.20261205.0331.e166b77"

func nightlyListHearing(t *testing.T, width int, latest string) *screen {
	t.Helper()
	snap := fixture(t)
	snap.Latest = latest
	s := &screen{t: t, actions: &recorder{}, clock: now}
	s.model = list.New(list.Config{
		Load:      func() (snapshot.Snapshot, time.Time, error) { return snap, now, nil },
		Actions:   s.actions,
		Now:       func() time.Time { return s.clock },
		Version:   runningNightly,
		Installed: func() (string, error) { return runningNightly, nil },
		Upgrade:   func() error { return nil },
	})
	return s.send(tea.WindowSizeMsg{Width: width, Height: 30})
}

func TestNightlyReleasePill(t *testing.T) {
	t.Run("a newer nightly offers an upgrade", func(t *testing.T) {
		s := nightlyListHearing(t, 100, "v0.14.0-nightly.20261206.0331.0a1b2c3")
		require.Contains(t, s.frame(), "↑ agent-inbox nightly Dec 6 03:31 available   U upgrade")
	})

	t.Run("a narrow list names it by when it was built", func(t *testing.T) {
		s := nightlyListHearing(t, 40, "v0.14.0-nightly.20261206.0331.0a1b2c3")
		require.Contains(t, s.frame(), "│ ↑ nightly Dec 6 03:31  U upgrade │")
	})

	t.Run("an older nightly offers nothing", func(t *testing.T) {
		s := nightlyListHearing(t, 100, "v0.14.0-nightly.20261204.2359.fffffff")
		require.NotContains(t, s.frame(), "available")
	})

	for _, stable := range []string{"v0.15.0", "v0.13.0"} {
		t.Run("stable "+stable+" offers nothing, since the next nightly carries it", func(t *testing.T) {
			s := nightlyListHearing(t, 100, stable)
			require.NotContains(t, s.frame(), "available")
			s.press("U")
			require.Nil(t, s.last)
		})
	}
}
