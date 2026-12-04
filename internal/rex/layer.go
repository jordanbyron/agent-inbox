package rex

import "context"

// Floating is a floating layer: where it sits, as x, y, width and height
// fractions of its window, and the blocks it holds.
type Floating struct {
	ID       string
	Bounds   [4]float64
	BlockIDs []string
}

// FloatingLayer returns the floating layer that holds a block, and false
// when the block is in the window's tiled layer or in no window.
func (c *Client) FloatingLayer(ctx context.Context, sessionID, blockID string) (Floating, bool, error) {
	var out struct {
		Windows []struct {
			Layers []struct {
				ID     string     `json:"layer_id"`
				Kind   string     `json:"kind"`
				Bounds [4]float64 `json:"bounds"`
				Blocks []struct {
					ID string `json:"block_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if err := c.call(ctx, sessionID, "session.view", nil, &out); err != nil {
		return Floating{}, false, err
	}
	for _, w := range out.Windows {
		for _, l := range w.Layers {
			layer := Floating{ID: l.ID, Bounds: l.Bounds}
			holds := false
			for _, b := range l.Blocks {
				layer.BlockIDs = append(layer.BlockIDs, b.ID)
				holds = holds || b.ID == blockID
			}
			// Rex says to draw a layer kind it doesn't know as floating.
			if holds {
				return layer, l.Kind != "tiled", nil
			}
		}
	}
	return Floating{}, false, nil
}

// TerminalSize returns a terminal block's size in cells.
func (c *Client) TerminalSize(ctx context.Context, sessionID, blockID string) (columns, rows int, err error) {
	var out struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
	}
	if err := c.blockMethod(ctx, sessionID, blockID, "size", &out); err != nil {
		return 0, 0, err
	}
	return out.Columns, out.Rows, nil
}

// ResizeLayer moves or resizes a floating layer to bounds, x, y, width and
// height as fractions of its window.
func (c *Client) ResizeLayer(ctx context.Context, sessionID, layerID string, bounds [4]float64) error {
	args := map[string]any{"layer_id": layerID, "bounds": bounds}
	return c.call(ctx, sessionID, "session.resize_layer", args, nil)
}
