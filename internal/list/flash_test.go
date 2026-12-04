package list_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestARowThatChangesFlashesAndFades(t *testing.T) {
	row := func(key, label string, status triage.Status) snapshot.Row {
		return snapshot.Row{Key: key, Label: label, Status: status, StateSince: unixtime.At(now)}
	}
	working := snapshot.New("v1", map[triage.Section][]snapshot.Row{
		triage.SectionActive: {row("a1", "port the worker", triage.StatusWorking), row("a2", "steady one", triage.StatusWorking)},
	}, snapshot.SortDefault)
	asking := snapshot.New("v1", map[triage.Section][]snapshot.Row{
		triage.SectionNeedsYou: {row("a1", "port the worker", triage.StatusBlocked)},
		triage.SectionActive:   {row("a2", "steady one", triage.StatusWorking)},
	}, snapshot.SortDefault)
	current := working
	s := &screen{t: t, actions: &recorder{}, clock: now}
	s.model = list.New(list.Config{
		Load:    func() (snapshot.Snapshot, time.Time, error) { return current, now, nil },
		Actions: s.actions,
		Now:     func() time.Time { return s.clock },
	})
	s.send(tea.WindowSizeMsg{Width: 100, Height: 20})
	flashing := func(label string) bool {
		for _, line := range s.lines() {
			if strings.Contains(line, label) {
				return strings.HasPrefix(line, "▎")
			}
		}
		return false
	}
	tinted := func() bool { return strings.Contains(s.model.View().Content, "\x1b[48;2;") }

	require.False(t, flashing("port the worker"), "a row already in its state as the list opens doesn't flash")
	require.False(t, tinted())

	current = asking
	s.send(list.ReloadMsg{})
	require.True(t, flashing("port the worker"), "a row that came to need you flashes")
	require.False(t, flashing("steady one"), "a row that stayed as it was doesn't")
	require.True(t, tinted())

	s.clock = now.Add(2 * time.Second)
	s.send(list.ReloadMsg{})
	require.False(t, flashing("port the worker"), "the bar goes halfway through the fade")
	require.True(t, tinted(), "the tint fades on")

	s.clock = now.Add(3 * time.Second)
	s.send(list.ReloadMsg{})
	require.False(t, tinted(), "and is gone after three seconds")
}
