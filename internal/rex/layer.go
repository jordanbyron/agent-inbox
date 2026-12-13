package rex

import (
	"context"
	"fmt"
	"math"
)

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

// TabColumns estimates how many columns wide a block's tab is: the block's
// own width over its share of the tab's width. A floating layer's rects are
// fractions of the whole tab too, so a block in one works the same.
func (c *Client) TabColumns(ctx context.Context, sessionID, blockID string) (int, error) {
	columns, _, err := c.TerminalSize(ctx, sessionID, blockID)
	if err != nil {
		return 0, err
	}
	if columns <= 0 {
		return 0, nil
	}
	var out struct {
		Windows []struct {
			Layers []struct {
				Layout layoutNode `json:"layout"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if err := c.call(ctx, sessionID, "session.view", nil, &out); err != nil {
		return 0, err
	}
	for _, w := range out.Windows {
		for _, layer := range w.Layers {
			if share, ok := layer.Layout.widthOf(blockID); ok && share > 0 {
				return int(math.Round(float64(columns) / share)), nil
			}
		}
	}
	return 0, fmt.Errorf("finding %s in its session's layout: %w", blockID, ErrNotFound)
}

// layoutNode is one node of a layer's layout in session.view: a block, or a
// split of two nodes. Rect is x, y, width and height as fractions of the tab.
type layoutNode struct {
	Rect    [4]float64 `json:"rect"`
	BlockID string     `json:"block_id"`
	Split   *struct {
		Before layoutNode `json:"before"`
		After  layoutNode `json:"after"`
	} `json:"split"`
}

// widthOf returns the share of the tab's width that blockID takes.
func (n layoutNode) widthOf(blockID string) (float64, bool) {
	if blockID == "" {
		return 0, false
	}
	if n.BlockID == blockID {
		return n.Rect[2], true
	}
	if n.Split == nil {
		return 0, false
	}
	if share, ok := n.Split.Before.widthOf(blockID); ok {
		return share, true
	}
	return n.Split.After.widthOf(blockID)
}
