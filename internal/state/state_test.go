package state_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

var monday = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

func TestRanKeepsTheRunnersMostRecentFirst(t *testing.T) {
	opus := state.Runner{Harness: "claude", Model: "opus", Effort: "high"}
	luna := state.Runner{Harness: "codex", Model: "gpt-6-luna"}
	cursor := state.Runner{Harness: "cursor"}
	at := unixtime.At(monday)
	used := func(r state.Runner, n int) state.Runner {
		r.Uses, r.Last = n, at
		return r
	}
	cases := []struct {
		name string
		had  []state.Runner
		ran  state.Runner
		want []state.Runner
	}{
		{"the first one", nil, opus, []state.Runner{used(opus, 1)}},
		{"a new one goes first", []state.Runner{opus, luna}, cursor, []state.Runner{used(cursor, 1), opus, luna}},
		{
			"one used before moves to the front, once, counting the use",
			[]state.Runner{opus, luna, used(cursor, 4)},
			cursor,
			[]state.Runner{used(cursor, 5), opus, luna},
		},
		{"one kept before uses were counted counts as used once", []state.Runner{opus, luna}, opus, []state.Runner{used(opus, 2), luna}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &state.State{Runners: tc.had}
			st.Ran(tc.ran, monday)
			require.Equal(t, tc.want, st.Runners)
		})
	}
}

func TestRanDropsTheOldestPastTheCap(t *testing.T) {
	st := &state.State{}
	for i := range state.MaxRunners + 3 {
		st.Ran(state.Runner{Harness: "claude", Model: strconv.Itoa(i)}, monday)
	}
	require.Len(t, st.Runners, state.MaxRunners)
	require.Equal(t, strconv.Itoa(state.MaxRunners+2), st.Runners[0].Model)
	require.Equal(t, "3", st.Runners[state.MaxRunners-1].Model)
}

func TestUsedDirCountsEachDirectoryOnce(t *testing.T) {
	st := &state.State{}
	st.UsedDir("/src/app", monday)
	st.UsedDir("/src/web", monday.Add(time.Hour))
	st.UsedDir("/src/app", monday.Add(2*time.Hour))
	require.Equal(t, []state.DirUse{
		{Dir: "/src/app", Uses: 2, Last: unixtime.At(monday.Add(2 * time.Hour))},
		{Dir: "/src/web", Uses: 1, Last: unixtime.At(monday.Add(time.Hour))},
	}, st.Dirs)

	for i := range state.MaxDirs + 2 {
		st.UsedDir("/d/"+strconv.Itoa(i), monday)
	}
	require.Len(t, st.Dirs, state.MaxDirs)
}

func TestRunnersFromBeforeUsesWereCountedReadWithoutLoss(t *testing.T) {
	var st state.State
	require.NoError(t, json.Unmarshal([]byte(`{"runners":[{"harness":"claude","model":"opus","effort":"high"}]}`), &st))
	require.Equal(t, []state.Runner{{Harness: "claude", Model: "opus", Effort: "high"}}, st.Runners)
}
