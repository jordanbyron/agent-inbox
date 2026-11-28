package rex

import (
	"context"
	"errors"
	"slices"
)

// ParkedLabel labels the parked inbox; the init.lua snippet toggles it by this label.
const ParkedLabel = "agent-inbox-beside"

// Closer closes blocks and windows. *Client has it.
type Closer interface {
	CloseBlock(ctx context.Context, sessionID, blockID string) error
	CloseWindow(ctx context.Context, sessionID, windowID string) error
}

// TabBlock is a block, the tab it is in and its label.
type TabBlock struct {
	SessionID string
	WindowID  string
	BlockID   string
	Label     string
}

// CloseAll closes the blocks named, given every pane in their tabs. A tab
// left holding nothing but the parked inbox closes whole; otherwise each
// block closes by itself, so the panes beside it stay. A block or tab
// already gone counts as closed. It stops at the first that fails to
// close, and returns the windows it closed whole.
func CloseAll(ctx context.Context, c Closer, panes []TabBlock, blockIDs []string) (wholeTabs []string, err error) {
	var tabs []TabBlock
	for _, p := range panes {
		if slices.Contains(blockIDs, p.BlockID) && !slices.ContainsFunc(tabs, func(t TabBlock) bool { return t.WindowID == p.WindowID }) {
			tabs = append(tabs, p)
		}
	}
	for _, tab := range tabs {
		inTab := func(p TabBlock) bool { return p.WindowID == tab.WindowID }
		stays := func(p TabBlock) bool {
			return inTab(p) && !slices.Contains(blockIDs, p.BlockID) && p.Label != ParkedLabel
		}
		if !slices.ContainsFunc(panes, stays) {
			if err := gone(c.CloseWindow(ctx, tab.SessionID, tab.WindowID)); err != nil {
				return wholeTabs, err
			}
			wholeTabs = append(wholeTabs, tab.WindowID)
			continue
		}
		for _, p := range panes {
			if inTab(p) && slices.Contains(blockIDs, p.BlockID) {
				if err := gone(c.CloseBlock(ctx, p.SessionID, p.BlockID)); err != nil {
					return wholeTabs, err
				}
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
