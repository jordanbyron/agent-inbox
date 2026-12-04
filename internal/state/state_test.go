package state_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

func TestRanKeepsTheRunnersMostRecentFirst(t *testing.T) {
	opus := state.Runner{Harness: "claude", Model: "opus", Effort: "high"}
	luna := state.Runner{Harness: "codex", Model: "gpt-6-luna"}
	cursor := state.Runner{Harness: "cursor"}
	cases := []struct {
		name string
		had  []state.Runner
		ran  state.Runner
		want []state.Runner
	}{
		{"the first one", nil, opus, []state.Runner{opus}},
		{"a new one goes first", []state.Runner{opus, luna}, cursor, []state.Runner{cursor, opus, luna}},
		{"one used before moves to the front, once", []state.Runner{opus, luna, cursor}, cursor, []state.Runner{cursor, opus, luna}},
		{"the first again changes nothing", []state.Runner{opus, luna}, opus, []state.Runner{opus, luna}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &state.State{Runners: tc.had}
			st.Ran(tc.ran)
			require.Equal(t, tc.want, st.Runners)
		})
	}
}

func TestRanDropsTheOldestPastTheCap(t *testing.T) {
	st := &state.State{}
	for i := range state.MaxRunners + 3 {
		st.Ran(state.Runner{Harness: "claude", Model: strconv.Itoa(i)})
	}
	require.Len(t, st.Runners, state.MaxRunners)
	require.Equal(t, strconv.Itoa(state.MaxRunners+2), st.Runners[0].Model)
	require.Equal(t, "3", st.Runners[state.MaxRunners-1].Model)
}
