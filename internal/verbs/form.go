package verbs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

// formBounds centers the form's layer over most of the window.
var formBounds = [4]float64{0.1, 0.1, 0.8, 0.8}

// OpenForm shows the new-agent form, started in the current directory. Run
// from a Rex pane, it opens in a floating layer over the pane's tab and
// returns nil. Anywhere else it returns the command for the caller to run
// in its own terminal.
func (in *Inbox) OpenForm(ctx context.Context) (*exec.Cmd, error) {
	if len(in.Form) == 0 {
		return nil, errors.New("opening the form: no command for it")
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("opening the form: %w", err)
	}
	tab, inRex, err := in.currentTab(ctx)
	if err != nil {
		return nil, fmt.Errorf("opening the form: %w", err)
	}
	if !inRex {
		cmd := exec.CommandContext(ctx, in.Form[0], in.Form[1:]...)
		cmd.Dir = dir
		return cmd, nil
	}
	_, err = in.Rex.OpenLayer(ctx, rex.LayerOptions{
		SessionID: tab.SessionID,
		WindowID:  tab.WindowID,
		Command:   in.Form,
		Dir:       dir,
		Bounds:    formBounds,
	})
	if err != nil {
		return nil, fmt.Errorf("opening the form in Rex: %w", err)
	}
	return nil, nil
}

// Tab returns the window of the Rex block this runs in, or "" outside Rex.
func (in *Inbox) Tab(ctx context.Context) (string, error) {
	tab, _, err := in.currentTab(ctx)
	return tab.WindowID, err
}

// The layer has to name the pane's own window: the session's active window
// is the server's idea, which an app switching tabs doesn't change.
func (in *Inbox) currentTab(ctx context.Context) (rex.Tab, bool, error) {
	own, ok, err := in.ownBlock(ctx)
	if err != nil || !ok {
		return rex.Tab{}, false, err
	}
	if own.WindowID == "" {
		return rex.Tab{}, false, fmt.Errorf("block %s is in no window of its session", own.BlockID)
	}
	return own.Tab, true, nil
}

// ownBlock finds the Rex block this command runs in. It reports false
// outside Rex, and leaves WindowID empty when the block is in no window of
// its session.
func (in *Inbox) ownBlock(ctx context.Context) (rex.TabBlock, bool, error) {
	pane, ok := rex.PaneFromEnv(in.Getenv)
	if !ok {
		return rex.TabBlock{}, false, nil
	}
	// Rex takes the block for its session when REX_SESSION is unset.
	view, err := in.Rex.View(ctx, cmp.Or(pane.SessionID, pane.BlockID))
	if err != nil {
		return rex.TabBlock{}, false, fmt.Errorf("reading the Rex session this runs in: %w", err)
	}
	session := cmp.Or(pane.SessionID, view.SessionID)
	for _, w := range view.Windows {
		for _, b := range w.Blocks {
			if b.ID == pane.BlockID {
				return rex.TabBlock{SessionID: session, WindowID: w.ID, BlockID: b.ID, Label: b.Label}, true, nil
			}
		}
	}
	return rex.TabBlock{SessionID: session, BlockID: pane.BlockID}, true, nil
}

// LayerFitter is what fitting the form's layer needs from Rex.
type LayerFitter interface {
	FloatingLayer(ctx context.Context, sessionID, blockID string) (rex.Floating, bool, error)
	TerminalSize(ctx context.Context, sessionID, blockID string) (columns, rows int, err error)
	ResizeLayer(ctx context.Context, sessionID, layerID string, bounds [4]float64) error
}

// FitForm shrinks the floating layer the form runs in to columns by rows,
// centered, as a dialog, where its window has room to spare. It leaves
// alone a form in a pane, in a layer it shares, or outside Rex. Rex gives a
// layer's bounds only as fractions of its window, so the window's size in
// cells comes from the layer's own size and bounds.
func (in *Inbox) FitForm(ctx context.Context, columns, rows int) error {
	pane, ok := rex.PaneFromEnv(in.Getenv)
	if !ok || in.Layers == nil {
		return nil
	}
	rx := in.Layers
	session := cmp.Or(pane.SessionID, pane.BlockID)
	layer, floating, err := rx.FloatingLayer(ctx, session, pane.BlockID)
	if err != nil || !floating || len(layer.BlockIDs) != 1 {
		return err
	}
	haveColumns, haveRows, err := rx.TerminalSize(ctx, session, pane.BlockID)
	if err != nil {
		return err
	}
	bounds, ok := fitted(layer.Bounds, haveColumns, haveRows, columns, rows)
	if !ok {
		return nil
	}
	if err := rx.ResizeLayer(ctx, session, layer.ID, bounds); err != nil {
		return fmt.Errorf("fitting the form's layer: %w", err)
	}
	return nil
}

// fitted is bounds for a layer of columns by rows, centered, given one at
// bounds that measures haveColumns by haveRows. A layer already no bigger
// than that, within a cell, stays as it is.
func fitted(bounds [4]float64, haveColumns, haveRows, columns, rows int) ([4]float64, bool) {
	if bounds[2] <= 0 || bounds[3] <= 0 || haveColumns <= 0 || haveRows <= 0 {
		return bounds, false
	}
	if haveColumns <= columns+1 && haveRows <= rows+1 {
		return bounds, false
	}
	w := min(bounds[2]*float64(columns)/float64(haveColumns), bounds[2])
	h := min(bounds[3]*float64(rows)/float64(haveRows), bounds[3])
	return [4]float64{(1 - w) / 2, (1 - h) / 2, w, h}, true
}
