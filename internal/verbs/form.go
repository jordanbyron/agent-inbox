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
