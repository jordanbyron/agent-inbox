package rex_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

type closer struct {
	closed []string
	fail   map[string]error
}

func (c *closer) CloseBlock(_ context.Context, _, blockID string) error {
	c.closed = append(c.closed, "block "+blockID)
	return c.fail[blockID]
}

func (c *closer) CloseWindow(_ context.Context, _, windowID string) error {
	c.closed = append(c.closed, "window "+windowID)
	return c.fail[windowID]
}

func TestCloseAll(t *testing.T) {
	pane := func(window, block, label string) rex.TabBlock {
		return rex.TabBlock{SessionID: "s", WindowID: window, BlockID: block, Label: label}
	}
	agent := pane("w1", "agent", "agent-inbox:a1")
	parked := pane("w1", "parked", rex.ParkedLabel)
	sub := pane("w1", "sub", "review")
	shell := pane("w1", "shell", "")
	child := pane("w2", "child", "agent-inbox:a2")
	broken := errors.New("broken")
	cases := []struct {
		name   string
		panes  []rex.TabBlock
		blocks []string
		fail   map[string]error
		closed []string
		whole  []string
		err    error
	}{
		{name: "the agent alone", panes: []rex.TabBlock{agent}, blocks: []string{"agent"}, closed: []string{"window w1"}, whole: []string{"w1"}},
		{name: "with its parked inbox", panes: []rex.TabBlock{parked, agent}, blocks: []string{"agent"}, closed: []string{"window w1"}, whole: []string{"w1"}},
		{name: "with a shell", panes: []rex.TabBlock{parked, agent, shell}, blocks: []string{"agent"}, closed: []string{"block agent"}},
		{
			name: "with a sub-agent closing too", panes: []rex.TabBlock{parked, agent, sub}, blocks: []string{"agent", "sub"},
			closed: []string{"window w1"}, whole: []string{"w1"},
		},
		{
			name: "with a sub-agent closing too and a shell", panes: []rex.TabBlock{parked, agent, sub, shell}, blocks: []string{"agent", "sub"},
			closed: []string{"block agent", "block sub"},
		},
		{
			name: "across tabs", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"},
			closed: []string{"window w1", "window w2"}, whole: []string{"w1", "w2"},
		},
		{
			name: "a tab already gone", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"}, fail: map[string]error{"w1": rex.ErrNotFound},
			closed: []string{"window w1", "window w2"}, whole: []string{"w1", "w2"},
		},
		{
			name: "a tab that won't close", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"}, fail: map[string]error{"w1": broken},
			closed: []string{"window w1"}, err: broken,
		},
		{
			name: "a block that won't close", panes: []rex.TabBlock{agent, sub, shell}, blocks: []string{"agent", "sub"}, fail: map[string]error{"agent": broken},
			closed: []string{"block agent"}, err: broken,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cl := &closer{fail: c.fail}
			whole, err := rex.CloseAll(t.Context(), cl, c.panes, c.blocks)
			require.ErrorIs(t, err, c.err)
			require.Equal(t, c.closed, cl.closed)
			require.Equal(t, c.whole, whole)
		})
	}
}
