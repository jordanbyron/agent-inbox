package list_test

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// moving is a list whose snapshot the test rearranges, as the watcher
// would after an action.
func moving(t *testing.T, sections map[triage.Section][]snapshot.Row) (*screen, func(map[triage.Section][]snapshot.Row)) {
	t.Helper()
	current := snapshot.New("v1", sections, snapshot.SortDefault)
	s := &screen{t: t, actions: &recorder{}, clock: now}
	s.model = list.New(list.Config{
		Load:    func() (snapshot.Snapshot, time.Time, error) { return current, now, nil },
		Actions: s.actions,
		Now:     func() time.Time { return s.clock },
	})
	s.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return s, func(next map[triage.Section][]snapshot.Row) {
		current = snapshot.New("v1", next, snapshot.SortDefault)
		s.send(list.ReloadMsg{})
	}
}

func TestUBringsBackTheRowThatJustLeft(t *testing.T) {
	first := snapshot.Row{Key: "a1", Label: "first agent", Status: triage.StatusWorking}
	second := snapshot.Row{Key: "a2", Label: "second agent", Status: triage.StatusWorking}
	asleep := snapshot.Row{Key: "s1", Label: "sleeping agent", Status: triage.StatusIdle}

	t.Run("after a settle, from the row the cursor stepped to", func(t *testing.T) {
		s, rearrange := moving(t, map[triage.Section][]snapshot.Row{triage.SectionActive: {first, second}})
		s.press("x")
		require.Contains(t, s.header(), "settled — u brings it back")
		rearrange(map[triage.Section][]snapshot.Row{triage.SectionActive: {second}, triage.SectionSettled: {first}})
		require.Contains(t, s.selectedLine(), "second agent")

		s.press("u")
		require.Equal(t, []string{"settle a1", "wake a1"}, s.actions.calls)

		s.press("u")
		require.Equal(t, "wake a2", s.actions.calls[2], "once, and then u is the cursor's again")
	})

	t.Run("after a snooze, which says so", func(t *testing.T) {
		s, rearrange := moving(t, map[triage.Section][]snapshot.Row{triage.SectionActive: {first, second}})
		s.press("s", "1")
		require.Contains(t, s.header(), "snoozed — u wakes it")
		rearrange(map[triage.Section][]snapshot.Row{triage.SectionActive: {second}, triage.SectionSnoozed: {first}})

		s.press("u")
		require.Equal(t, "wake a1", s.actions.calls[len(s.actions.calls)-1])
	})

	t.Run("but u on a snoozed or settled row means that row", func(t *testing.T) {
		s, rearrange := moving(t, map[triage.Section][]snapshot.Row{triage.SectionActive: {first}, triage.SectionSnoozed: {asleep}})
		s.press("x")
		rearrange(map[triage.Section][]snapshot.Row{triage.SectionSnoozed: {asleep}, triage.SectionSettled: {first}})
		s.press("g", "g", "z", "o")
		require.Contains(t, s.selectedLine(), "sleeping agent")

		s.press("u")
		require.Equal(t, "wake s1", s.actions.calls[len(s.actions.calls)-1])
	})

	t.Run("and on a closed row means that row", func(t *testing.T) {
		closed := snapshot.Row{Key: "c1", Label: "closed agent", Status: triage.StatusDone, Launched: true, Closed: true}
		s, rearrange := moving(t, map[triage.Section][]snapshot.Row{triage.SectionActive: {first, closed}})
		s.press("x")
		rearrange(map[triage.Section][]snapshot.Row{triage.SectionActive: {closed}, triage.SectionSettled: {first}})
		require.Contains(t, s.selectedLine(), "closed agent")

		s.press("u")
		require.Equal(t, "wake c1", s.actions.calls[len(s.actions.calls)-1])
	})

	t.Run("not once the row is back where it was", func(t *testing.T) {
		s, rearrange := moving(t, map[triage.Section][]snapshot.Row{triage.SectionActive: {first, second}})
		s.press("x")
		rearrange(map[triage.Section][]snapshot.Row{triage.SectionActive: {second, first}})
		s.press("u")
		require.Equal(t, "wake a2", s.actions.calls[len(s.actions.calls)-1])
	})
}
