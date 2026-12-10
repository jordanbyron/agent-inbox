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

func (c *closer) CloseWindow(_ context.Context, sessionID, windowID string) error {
	c.closed = append(c.closed, "window "+sessionID+"/"+windowID)
	return c.fail[sessionID+"/"+windowID]
}

func (c *closer) DetachBlock(_ context.Context, _, blockID string) error {
	c.closed = append(c.closed, "detach "+blockID)
	return c.fail[blockID]
}

func TestCloseAll(t *testing.T) {
	pane := func(session, window, block, label string) rex.TabBlock {
		return rex.TabBlock{SessionID: session, WindowID: window, BlockID: block, Label: label}
	}
	w1, w2, otherW1 := rex.Tab{SessionID: "s", WindowID: "w1"}, rex.Tab{SessionID: "s", WindowID: "w2"}, rex.Tab{SessionID: "t", WindowID: "w1"}
	agent := pane("s", "w1", "agent", "agent-inbox:a1")
	parked := pane("s", "w1", "parked", rex.ParkedLabel)
	sub := pane("s", "w1", "sub", "review")
	shell := pane("s", "w1", "shell", "")
	child := pane("s", "w2", "child", "agent-inbox:a2")
	elsewhere := pane("t", "w1", "elsewhere", "agent-inbox:a3")
	broken := errors.New("broken")
	cases := []struct {
		name   string
		panes  []rex.TabBlock
		blocks []string
		fail   map[string]error
		closed []string
		whole  []rex.Tab
		err    error
	}{
		{name: "the agent alone", panes: []rex.TabBlock{agent}, blocks: []string{"agent"}, closed: []string{"window s/w1"}, whole: []rex.Tab{w1}},
		{name: "with its parked inbox", panes: []rex.TabBlock{parked, agent}, blocks: []string{"agent"}, closed: []string{"window s/w1"}, whole: []rex.Tab{w1}},
		{name: "with a shell", panes: []rex.TabBlock{parked, agent, shell}, blocks: []string{"agent"}, closed: []string{"block agent"}},
		{
			name: "with a sub-agent closing too", panes: []rex.TabBlock{parked, agent, sub}, blocks: []string{"agent", "sub"},
			closed: []string{"window s/w1"}, whole: []rex.Tab{w1},
		},
		{
			name: "with a sub-agent closing too and a shell, the agent last", panes: []rex.TabBlock{parked, agent, sub, shell}, blocks: []string{"agent", "sub"},
			closed: []string{"block sub", "block agent"},
		},
		{
			name: "across tabs, the agent's last", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"},
			closed: []string{"window s/w2", "window s/w1"}, whole: []rex.Tab{w2, w1},
		},
		{
			name: "the same window id in two sessions", panes: []rex.TabBlock{agent, elsewhere}, blocks: []string{"agent", "elsewhere"},
			closed: []string{"window t/w1", "window s/w1"}, whole: []rex.Tab{otherW1, w1},
		},
		{
			name: "a tab already gone", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"}, fail: map[string]error{"s/w2": rex.ErrNotFound},
			closed: []string{"window s/w2", "window s/w1"}, whole: []rex.Tab{w2, w1},
		},
		{
			name: "a child's tab that won't close keeps the agent's", panes: []rex.TabBlock{agent, child}, blocks: []string{"agent", "child"}, fail: map[string]error{"s/w2": broken},
			closed: []string{"window s/w2"}, err: broken,
		},
		{
			name: "a sub-agent that won't close keeps the agent", panes: []rex.TabBlock{agent, sub, shell}, blocks: []string{"agent", "sub"}, fail: map[string]error{"sub": broken},
			closed: []string{"block sub"}, err: broken,
		},
		{
			name: "a detached block closes by itself", panes: []rex.TabBlock{pane("s", "", "agent", "agent-inbox:a1")}, blocks: []string{"agent"},
			closed: []string{"block agent"},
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

func TestDetachAll(t *testing.T) {
	pane := func(session, window, block, label string) rex.TabBlock {
		return rex.TabBlock{SessionID: session, WindowID: window, BlockID: block, Label: label}
	}
	w1 := rex.Tab{SessionID: "s", WindowID: "w1"}
	agent := pane("s", "w1", "agent", "agent-inbox:a1")
	parked := pane("s", "w1", "parked", rex.ParkedLabel)
	shell := pane("s", "w1", "shell", "")
	detached := pane("s", "", "agent", "agent-inbox:a1")
	cases := []struct {
		name   string
		panes  []rex.TabBlock
		blocks []string
		want   []string
		whole  []rex.Tab
	}{
		{name: "agent alone lets Rex close the empty window", panes: []rex.TabBlock{agent}, blocks: []string{"agent"}, want: []string{"detach agent"}},
		{name: "agent with parked inbox closes the window after detaching", panes: []rex.TabBlock{parked, agent}, blocks: []string{"agent"}, want: []string{"detach agent", "window s/w1"}, whole: []rex.Tab{w1}},
		{name: "agent with a shell keeps the tab", panes: []rex.TabBlock{parked, agent, shell}, blocks: []string{"agent"}, want: []string{"detach agent"}},
		{name: "already detached is skipped", panes: []rex.TabBlock{detached}, blocks: []string{"agent"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cl := &closer{}
			whole, err := rex.DetachAll(t.Context(), cl, c.panes, c.blocks)
			require.NoError(t, err)
			require.Equal(t, c.want, cl.closed)
			require.Equal(t, c.whole, whole)
		})
	}
}
