package watcher_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

func TestLabel(t *testing.T) {
	cases := []struct {
		name                     string
		agent, title, dir, harns string
		want                     string
	}{
		{name: "the name first", agent: "fix-login", title: "Fix", dir: "/r/app", harns: "claude", want: "fix-login"},
		{name: "then the status title", title: "Fix the login form", dir: "/r/app", harns: "claude", want: "Fix the login form"},
		{name: "then the directory's base name", dir: "/r/app", harns: "claude", want: "app"},
		{name: "then the harness", harns: "codex", want: "codex"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, watcher.Label(c.agent, c.title, c.dir, c.harns))
		})
	}
}

func TestFamiliesKeepsChildWhenRootAbsentFromAgents(t *testing.T) {
	st := &state.State{
		Records: map[string]state.Record{
			"root":  {Name: "root"},
			"child": {Name: "child", Parent: "root"},
		},
	}

	got := watcher.FamilyKeys([]string{"child"}, st)
	require.Equal(t, [][]string{{"child"}}, got)
}
