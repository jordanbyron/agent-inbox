package rex_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

const (
	floatingBlock = "block:01a24134-79c1-7328-8a1d-1ffa494f793d"
	tiledBlock    = "block:01a24134-5926-7710-8675-e1709a9bfce8"
)

func TestFloatingLayer(t *testing.T) {
	client, _ := fakeRex(t, reply{match: "session.view", file: "session_view_layers.json"})

	layer, floating, err := client.FloatingLayer(t.Context(), testSession, floatingBlock)
	require.NoError(t, err)
	require.True(t, floating)
	require.Equal(t, rex.Floating{
		ID:       "layer:01a24134-79ca-70a7-97fb-71aff74f8681",
		Bounds:   [4]float64{0.1, 0.1, 0.8, 0.8},
		BlockIDs: []string{floatingBlock},
	}, layer)

	_, floating, err = client.FloatingLayer(t.Context(), testSession, tiledBlock)
	require.NoError(t, err)
	require.False(t, floating, "the tiled layer is not floating")

	_, floating, err = client.FloatingLayer(t.Context(), testSession, "block:gone")
	require.NoError(t, err)
	require.False(t, floating)
}

func TestTerminalSize(t *testing.T) {
	client, calls := fakeRex(t, reply{match: "block.method", file: "terminal_size.json"})

	columns, rows, err := client.TerminalSize(t.Context(), testSession, floatingBlock)

	require.NoError(t, err)
	require.Equal(t, []int{256, 72}, []int{columns, rows})
	require.Equal(t, []string{"api call -s " + testSession + ` block.method {"block_id":"` + floatingBlock + `","method":"size"}`}, calls())
}

func TestResizeLayer(t *testing.T) {
	client, calls := fakeRex(t, reply{match: "session.resize_layer"})

	err := client.ResizeLayer(t.Context(), testSession, "layer:1", [4]float64{0.25, 0.3, 0.5, 0.4})

	require.NoError(t, err)
	require.Equal(t, []string{"api call -s " + testSession + ` session.resize_layer {"bounds":[0.25,0.3,0.5,0.4],"layer_id":"layer:1"}`}, calls())
}

func TestTabColumns(t *testing.T) {
	cases := []struct {
		name  string
		block string
		want  int
	}{
		{"the before block of a horizontal split", testBlock, 640},
		{"the after block of a horizontal split, rounded", "block:01a20b3e-5241-75e7-b413-68522863a41d", 427},
		{"a floating block's share of the tab", "block:01a20b3e-5241-75e7-b413-68522863a41e", 320},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client, calls := fakeRex(t,
				reply{match: "block.method", file: "terminal_size.json"},
				reply{match: "session.view", file: "session_view_split.json"})

			cols, err := client.TabColumns(t.Context(), testSession, c.block)

			require.NoError(t, err)
			require.Equal(t, c.want, cols)
			require.Equal(t, []string{
				"api call -s " + testSession + ` block.method {"block_id":"` + c.block + `","method":"size"}`,
				"api call -s " + testSession + " session.view",
			}, calls())
		})
	}
}

func TestTabColumnsOfABlockNotInTheLayout(t *testing.T) {
	client, _ := fakeRex(t,
		reply{match: "block.method", file: "terminal_size.json"},
		reply{match: "session.view", file: "session_view_split.json"})

	_, err := client.TabColumns(t.Context(), testSession, "block:gone")

	require.ErrorIs(t, err, rex.ErrNotFound)
}
