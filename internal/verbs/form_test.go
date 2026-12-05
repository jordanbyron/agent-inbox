package verbs_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

func TestNewOpensTheForm(t *testing.T) {
	here, err := os.Getwd()
	require.NoError(t, err)

	t.Run("in a floating layer over the pane's own tab, inside Rex", func(t *testing.T) {
		w := newWorld(t)
		w.tab(t, "editor", "")
		listBlock := w.tab(t, "inbox", "")
		w.env["REX_SESSION"], w.env["REX_BLOCK"] = w.session, listBlock
		view, err := w.rex.View(t.Context(), w.session)
		require.NoError(t, err)

		cmd, err := w.inbox.ListActions(t.Context()).New()

		require.NoError(t, err)
		require.Nil(t, cmd, "nothing is left for the list to run")
		require.Equal(t, []rex.LayerOptions{{
			SessionID: w.session,
			WindowID:  view.Windows[1].ID,
			Command:   []string{"/opt/agent-inbox", "new"},
			Dir:       here,
			Bounds:    [4]float64{0.1, 0.1, 0.8, 0.8},
		}}, w.rex.Layers())
	})

	t.Run("in place, outside Rex", func(t *testing.T) {
		w := newWorld(t)

		cmd, err := w.inbox.ListActions(t.Context()).New()

		require.NoError(t, err)
		require.Equal(t, []string{"/opt/agent-inbox", "new"}, cmd.Args)
		require.Equal(t, here, cmd.Dir)
		require.Empty(t, w.rex.Layers())
	})

	t.Run("a pane Rex no longer has", func(t *testing.T) {
		w := newWorld(t)
		w.env["REX_SESSION"], w.env["REX_BLOCK"] = w.session, "block:gone"

		_, err := w.inbox.ListActions(t.Context()).New()

		require.ErrorContains(t, err, "block:gone is in no window")
	})
}

func TestTabIsThePaneWindow(t *testing.T) {
	t.Run("the window holding the block, found from the block alone", func(t *testing.T) {
		w := newWorld(t)
		w.tab(t, "editor", "")
		listBlock := w.tab(t, "inbox", "")
		w.env["REX_BLOCK"] = listBlock
		view, err := w.rex.View(t.Context(), w.session)
		require.NoError(t, err)

		tab, err := w.inbox.Tab(t.Context())

		require.NoError(t, err)
		require.Equal(t, view.Windows[1].ID, tab)
	})

	t.Run("none outside Rex", func(t *testing.T) {
		tab, err := newWorld(t).inbox.Tab(t.Context())

		require.NoError(t, err)
		require.Empty(t, tab)
	})
}

type layers struct {
	layer    rex.Floating
	floating bool
	columns  int
	rows     int
	err      error
	resized  [][4]float64
}

func (l *layers) FloatingLayer(context.Context, string, string) (rex.Floating, bool, error) {
	return l.layer, l.floating, l.err
}

func (l *layers) TerminalSize(context.Context, string, string) (int, int, error) {
	return l.columns, l.rows, nil
}

func (l *layers) ResizeLayer(_ context.Context, _, _ string, bounds [4]float64) error {
	l.resized = append(l.resized, bounds)
	return nil
}

func TestFitFormSizesItsLayerToTheForm(t *testing.T) {
	opened := [4]float64{0.1, 0.1, 0.8, 0.8}
	sole := rex.Floating{ID: "layer:form", Bounds: opened, BlockIDs: []string{"block:form"}}
	cases := []struct {
		name   string
		layers *layers
		env    map[string]string
		want   [][4]float64
	}{
		{
			"a 320 by 90 window shrinks the layer to 92 by 30, centered",
			&layers{layer: sole, floating: true, columns: 256, rows: 72}, nil,
			[][4]float64{{(1 - 92.0/320) / 2, (1 - 30.0/90) / 2, 92.0 / 320, 30.0 / 90}},
		},
		{
			"a 120 by 40 window shrinks it a little",
			&layers{layer: sole, floating: true, columns: 96, rows: 32}, nil,
			[][4]float64{{(1 - 92.0/120) / 2, (1 - 30.0/40) / 2, 92.0 / 120, 30.0 / 40}},
		},
		{
			"a window where it is already small enough leaves it be",
			&layers{layer: sole, floating: true, columns: 80, rows: 24}, nil, nil,
		},
		{
			"a narrow tall window keeps its width and shrinks its height",
			&layers{layer: sole, floating: true, columns: 80, rows: 72}, nil,
			[][4]float64{{0.1, (1 - 30.0/90) / 2, 0.8, 30.0 / 90}},
		},
		{"a pane is left alone", &layers{layer: sole, columns: 256, rows: 72}, nil, nil},
		{
			"a layer shared with another block is left alone",
			&layers{layer: rex.Floating{ID: "layer:x", Bounds: opened, BlockIDs: []string{"block:form", "block:other"}}, floating: true, columns: 256, rows: 72},
			nil, nil,
		},
		{"outside Rex nothing is asked", &layers{layer: sole, floating: true, columns: 256, rows: 72}, map[string]string{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.env["REX_SESSION"], w.env["REX_BLOCK"] = w.session, "block:form"
			if tc.env != nil {
				w.env = tc.env
			}
			w.inbox.Layers = tc.layers

			require.NoError(t, w.inbox.FitForm(t.Context(), 92, 30))

			require.Len(t, tc.layers.resized, len(tc.want))
			for i, want := range tc.want {
				require.InDeltaSlice(t, want[:], tc.layers.resized[i][:], 1e-9)
			}
		})
	}
}

func TestFitFormSaysWhenRexFails(t *testing.T) {
	w := newWorld(t)
	w.env["REX_SESSION"], w.env["REX_BLOCK"] = w.session, "block:form"
	w.inbox.Layers = &layers{err: errors.New("no server")}
	require.ErrorContains(t, w.inbox.FitForm(t.Context(), 92, 30), "no server")
}
