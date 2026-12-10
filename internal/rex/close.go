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

// Detacher detaches blocks and closes windows left holding nothing but the
// parked inbox. *Client has it.
type Detacher interface {
	DetachBlock(ctx context.Context, sessionID, blockID string) error
	CloseWindow(ctx context.Context, sessionID, windowID string) error
}

// Tab is a window in a session.
type Tab struct {
	SessionID string
	WindowID  string
}

// TabBlock is a block, the tab it is in and its label. A detached block has
// an empty WindowID.
type TabBlock struct {
	Tab
	BlockID string
	Label   string
}

// CloseAll closes the blocks named, given every pane in their tabs. A tab
// left holding nothing but the parked inbox closes whole; otherwise each
// block closes by itself, so the panes beside it stay. Detached blocks close
// individually. A block or tab already gone counts as closed. It closes the
// last named first, so a family named root first loses its root last, and
// stops at the first that fails to close. It returns the tabs it closed whole.
func CloseAll(ctx context.Context, c Closer, panes []TabBlock, blockIDs []string) (wholeTabs []Tab, err error) {
	named := func(p TabBlock) bool { return slices.Contains(blockIDs, p.BlockID) }
	var done []Tab
	for _, id := range slices.Backward(blockIDs) {
		i := slices.IndexFunc(panes, func(p TabBlock) bool { return p.BlockID == id })
		if i < 0 {
			continue
		}
		tab := panes[i].Tab
		if tab.WindowID == "" {
			if err := gone(c.CloseBlock(ctx, tab.SessionID, id)); err != nil {
				return wholeTabs, err
			}
			continue
		}
		if slices.Contains(done, tab) {
			continue
		}
		done = append(done, tab)
		stays := func(p TabBlock) bool { return p.Tab == tab && !named(p) && p.Label != ParkedLabel }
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

// DetachAll detaches the placed blocks named, keeping their programs running,
// and closes any tab left holding nothing but the parked inbox. Blocks
// already detached or gone are skipped. It returns the tabs it closed whole.
func DetachAll(ctx context.Context, d Detacher, panes []TabBlock, blockIDs []string) (wholeTabs []Tab, err error) {
	named := func(p TabBlock) bool { return slices.Contains(blockIDs, p.BlockID) }
	var touched []Tab
	for _, id := range slices.Backward(blockIDs) {
		i := slices.IndexFunc(panes, func(p TabBlock) bool { return p.BlockID == id })
		if i < 0 || panes[i].WindowID == "" {
			continue
		}
		tab := panes[i].Tab
		if err := gone(d.DetachBlock(ctx, tab.SessionID, id)); err != nil {
			return wholeTabs, err
		}
		if !slices.Contains(touched, tab) {
			touched = append(touched, tab)
		}
	}
	for _, tab := range touched {
		stays := func(p TabBlock) bool { return p.Tab == tab && !named(p) && p.Label != ParkedLabel }
		hasParked := func(p TabBlock) bool { return p.Tab == tab && !named(p) && p.Label == ParkedLabel }
		if !slices.ContainsFunc(panes, stays) && slices.ContainsFunc(panes, hasParked) {
			if err := gone(d.CloseWindow(ctx, tab.SessionID, tab.WindowID)); err != nil {
				return wholeTabs, err
			}
			wholeTabs = append(wholeTabs, tab)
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
