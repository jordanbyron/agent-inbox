package rex

import (
	"context"
	"errors"
	"slices"
)

// ParkedLabel labels the parked inbox; the init.lua snippet toggles it by this label.
const ParkedLabel = "agent-inbox-beside"

// DiffLabel labels a rexdiff pane beside an agent. rexdiff's own toggle
// labels its pane the same, so a pane opened either way goes with the tab.
const DiffLabel = "rexdiff"

// accessory reports whether a pane only serves the agents beside it, so a
// tab left holding nothing else has no reason to stay.
func accessory(label string) bool {
	return label == ParkedLabel || label == DiffLabel
}

// Closer closes blocks and windows. *Client has it.
type Closer interface {
	CloseBlock(ctx context.Context, sessionID, blockID string) error
	CloseWindow(ctx context.Context, sessionID, windowID string) error
}

// Tab is a window in a session.
type Tab struct {
	SessionID string
	WindowID  string
}

// TabBlock is a block, the tab it is in and its label.
type TabBlock struct {
	Tab
	BlockID string
	Label   string
}

// CloseAll closes the blocks named, given every pane in their tabs. A tab
// left holding nothing but the parked inbox or a rexdiff closes whole;
// otherwise each block closes by itself, so the panes beside it stay. A block or tab
// already gone counts as closed. It closes the last named first, so a
// family named root first loses its root last, and stops at the first that
// fails to close. It returns the tabs it closed whole.
func CloseAll(ctx context.Context, c Closer, panes []TabBlock, blockIDs []string) (wholeTabs []Tab, err error) {
	named := func(p TabBlock) bool { return slices.Contains(blockIDs, p.BlockID) }
	var done []Tab
	for _, id := range slices.Backward(blockIDs) {
		i := slices.IndexFunc(panes, func(p TabBlock) bool { return p.BlockID == id })
		if i < 0 || slices.Contains(done, panes[i].Tab) {
			continue
		}
		tab := panes[i].Tab
		done = append(done, tab)
		stays := func(p TabBlock) bool { return p.Tab == tab && !named(p) && !accessory(p.Label) }
		if !slices.ContainsFunc(panes, stays) {
			if err := gone(c.CloseWindow(ctx, tab.SessionID, tab.WindowID)); err != nil {
				return wholeTabs, err
			}
			wholeTabs = append(wholeTabs, tab)
			continue
		}
		for _, id := range slices.Backward(blockIDs) {
			if !slices.ContainsFunc(panes, func(p TabBlock) bool { return p.Tab == tab && p.BlockID == id }) {
				continue
			}
			if err := gone(c.CloseBlock(ctx, tab.SessionID, id)); err != nil {
				return wholeTabs, err
			}
		}
	}
	return wholeTabs, nil
}

func gone(err error) error {
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
