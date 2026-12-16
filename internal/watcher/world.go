package watcher

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

// world is the watcher's picture of the Rex server: its sessions, their
// blocks and status records, and which tab each app is showing. Only the
// watcher's own loop touches it.
type world struct {
	sessions map[string]*session
	// apps holds each connected Rex app by client id.
	apps map[string]rex.App
	// showing is the tab each app last displayed. An app with none yet
	// shows nothing as far as the watcher knows.
	showing map[string]rex.Tab
	// heard holds the apps that have displayed a tab since this picture
	// was scanned. Until every app has, what they show is a guess.
	heard map[string]bool
	// inferred holds status records read from a harness's StatusFinder,
	// keyed by agent key, used only when Rex reports no records for the block.
	inferred map[string][]rex.StatusRecord
}

type session struct {
	revision int
	blocks   map[string]*block
}

type block struct {
	id       string
	label    string
	windowID string
	records  []rex.StatusRecord
	// dir is the block's working directory, read once it is a found agent.
	dir string
	// dirRetryAt is when to ask Rex for dir again, after it couldn't say,
	// and dirWait the wait before that.
	dirRetryAt time.Time
	dirWait    time.Duration
}

func newWorld() *world {
	return &world{
		sessions: map[string]*session{},
		apps:     map[string]rex.App{},
		showing:  map[string]rex.Tab{},
		heard:    map[string]bool{},
		inferred: map[string][]rex.StatusRecord{},
	}
}

// setView replaces what is known of a session's windows with view. A block
// seen before keeps its records and directory; new blocks are returned so
// the caller can ask for their status, along with any tab that lost its
// last non-parked block and now holds only the parked inbox.
func (w *world) setView(view rex.View) (added []*block, orphaned []rex.Tab) {
	s := w.sessions[view.SessionID]
	if s == nil {
		s = &session{blocks: map[string]*block{}}
		w.sessions[view.SessionID] = s
	}
	hadOther := map[string]bool{}
	for _, b := range s.blocks {
		if b.label != rex.ParkedLabel {
			hadOther[b.windowID] = true
		}
	}
	s.revision = view.Revision
	blocks := map[string]*block{}
	for _, win := range view.Windows {
		for _, b := range win.Blocks {
			known := s.blocks[b.ID]
			if known == nil {
				known = &block{id: b.ID}
				added = append(added, known)
			}
			known.label = b.Label
			known.windowID = win.ID
			blocks[b.ID] = known
		}
	}
	for _, b := range view.Detached {
		known := s.blocks[b.ID]
		if known == nil {
			known = &block{id: b.ID}
			added = append(added, known)
		}
		known.label = b.Label
		known.windowID = ""
		blocks[b.ID] = known
	}
	s.blocks = blocks
	for _, win := range view.Windows {
		tab := rex.Tab{SessionID: view.SessionID, WindowID: win.ID}
		if hadOther[win.ID] && w.parkedOnly(tab) {
			orphaned = append(orphaned, tab)
		}
	}
	return added, orphaned
}

func (w *world) block(sessionID, blockID string) *block {
	if s := w.sessions[sessionID]; s != nil {
		return s.blocks[blockID]
	}
	return nil
}

// closeAll closes the blocks as rex.CloseAll does, and forgets what it
// knows closed. After a failure, Rex's events say what else did.
func (w *world) closeAll(ctx context.Context, c rex.Closer, blockIDs []string) (wholeTabs []rex.Tab, err error) {
	var all []rex.TabBlock
	for _, b := range w.blocks() {
		all = append(all, rex.TabBlock{SessionID: b.sessionID, WindowID: b.windowID, BlockID: b.id, Label: b.label})
	}
	wholeTabs, err = rex.CloseAll(ctx, c, all, blockIDs)
	for _, tab := range wholeTabs {
		w.removeWindow(tab.SessionID, tab.WindowID)
	}
	if err != nil {
		return wholeTabs, err
	}
	for _, b := range all {
		if slices.Contains(blockIDs, b.BlockID) {
			w.removeBlock(b.SessionID, b.BlockID)
		}
	}
	return wholeTabs, nil
}

// detachAll detaches the blocks as rex.DetachAll does, keeping them live
// without a window, and forgets any parked-only tabs closed beside them.
func (w *world) detachAll(ctx context.Context, d rex.Detacher, blockIDs []string) (wholeTabs []rex.Tab, err error) {
	var all []rex.TabBlock
	for _, b := range w.blocks() {
		all = append(all, rex.TabBlock{SessionID: b.sessionID, WindowID: b.windowID, BlockID: b.id, Label: b.label})
	}
	wholeTabs, err = rex.DetachAll(ctx, d, all, blockIDs)
	for _, tab := range wholeTabs {
		w.removeWindow(tab.SessionID, tab.WindowID)
	}
	if err != nil {
		return wholeTabs, err
	}
	for _, b := range all {
		if slices.Contains(blockIDs, b.BlockID) {
			if blk := w.block(b.SessionID, b.BlockID); blk != nil {
				win := blk.windowID
				blk.windowID = ""
				if win != "" && !w.hasWindow(rex.Tab{SessionID: b.SessionID, WindowID: win}) {
					w.clearShowing(b.SessionID, win)
				}
			}
		}
	}
	return wholeTabs, nil
}

func (w *world) removeBlock(sessionID, blockID string) {
	if s := w.sessions[sessionID]; s != nil {
		delete(s.blocks, blockID)
	}
}

// parkedOnly reports whether tab has at least one block and every block in
// it is the parked inbox.
func (w *world) parkedOnly(tab rex.Tab) bool {
	s := w.sessions[tab.SessionID]
	if s == nil {
		return false
	}
	has := false
	for _, b := range s.blocks {
		if b.windowID != tab.WindowID {
			continue
		}
		if b.label != rex.ParkedLabel {
			return false
		}
		has = true
	}
	return has
}

func (w *world) removeWindow(sessionID, windowID string) {
	s := w.sessions[sessionID]
	if s == nil {
		return
	}
	maps.DeleteFunc(s.blocks, func(_ string, b *block) bool { return b.windowID == windowID })
	w.clearShowing(sessionID, windowID)
}

func (w *world) clearShowing(sessionID, windowID string) {
	maps.DeleteFunc(w.showing, func(_ string, t rex.Tab) bool { return t == rex.Tab{SessionID: sessionID, WindowID: windowID} })
}

func (w *world) removeSession(sessionID string) {
	delete(w.sessions, sessionID)
	maps.DeleteFunc(w.showing, func(_ string, t rex.Tab) bool { return t.SessionID == sessionID })
}

func (w *world) setApps(apps []rex.App) {
	w.apps = map[string]rex.App{}
	for _, app := range apps {
		w.apps[app.ClientID] = app
	}
	maps.DeleteFunc(w.showing, func(clientID string, _ rex.Tab) bool { return !w.isApp(clientID) })
	maps.DeleteFunc(w.heard, func(clientID string, _ bool) bool { return !w.isApp(clientID) })
}

// keepShowing carries over from before a scan what each app was showing,
// where that tab is still there.
func (w *world) keepShowing(before *world) {
	for clientID, t := range before.showing {
		if w.isApp(clientID) && w.hasWindow(t) {
			w.showing[clientID] = t
		}
	}
}

// keepInferred carries over inferred status records across a scan so a
// reconnect does not drop them before the next status poll.
func (w *world) keepInferred(before *world) {
	maps.Copy(w.inferred, before.inferred)
}

func (w *world) setInferred(key string, records []rex.StatusRecord) {
	if len(records) == 0 {
		delete(w.inferred, key)
		return
	}
	w.inferred[key] = records
}

// pruneInferred drops inferred records for agents that closed or began
// reporting native OSC 7501 records to Rex.
func (w *world) pruneInferred(agents []sighting) {
	keep := map[string]bool{}
	for _, a := range agents {
		if a.live() && len(a.block.records) == 0 {
			keep[a.key] = true
		}
	}
	maps.DeleteFunc(w.inferred, func(key string, _ []rex.StatusRecord) bool { return !keep[key] })
}

func (w *world) hasWindow(t rex.Tab) bool {
	s := w.sessions[t.SessionID]
	if s == nil {
		return false
	}
	for _, b := range s.blocks {
		if b.windowID == t.WindowID {
			return true
		}
	}
	return false
}

// sized records that an app displayed the block's tab, and reports false
// for a block the watcher doesn't know.
func (w *world) sized(sessionID, blockID, clientID string) bool {
	b := w.block(sessionID, blockID)
	if b == nil {
		return false
	}
	w.showing[clientID] = rex.Tab{SessionID: sessionID, WindowID: b.windowID}
	w.heard[clientID] = true
	return true
}

// unheardApps returns the connected apps that haven't displayed a tab since
// the last scan, by client id. Rex says what an app shows only when it next
// sizes a block, so until each has, a tab on screen looks like one that
// isn't.
func (w *world) unheardApps() []rex.App {
	var out []rex.App
	for clientID, app := range w.apps {
		if !w.heardFrom(clientID) {
			out = append(out, app)
		}
	}
	slices.SortFunc(out, func(a, b rex.App) int { return cmp.Compare(a.ClientID, b.ClientID) })
	return out
}

func (w *world) heardFrom(clientID string) bool {
	return w.heard[clientID]
}

func (w *world) isApp(clientID string) bool {
	_, ok := w.apps[clientID]
	return ok
}

// shown reports whether a Rex app is showing the window. A session's
// active window can't say: Rex.app attaches to every session, and its tab
// changes don't move the server's active window.
func (w *world) shown(sessionID, windowID string) bool {
	if windowID == "" {
		return false
	}
	for _, t := range w.showing {
		if t.SessionID == sessionID && t.WindowID == windowID {
			return true
		}
	}
	return false
}

// located is a block and the session it is in.
type located struct {
	sessionID string
	*block
}

// blocks returns every block in a fixed order, so the same picture always
// yields the same agents.
func (w *world) blocks() []located {
	var all []located
	for sessionID, s := range w.sessions {
		for _, b := range s.blocks {
			all = append(all, located{sessionID: sessionID, block: b})
		}
	}
	slices.SortFunc(all, func(a, b located) int {
		return cmp.Or(cmp.Compare(a.sessionID, b.sessionID), cmp.Compare(a.id, b.id))
	})
	return all
}

// setRecord replaces the block's record with the same id, as Rex does with
// each report.
func (b *block) setRecord(record rex.StatusRecord) {
	i := slices.IndexFunc(b.records, func(r rex.StatusRecord) bool { return r.ID == record.ID })
	if i < 0 {
		b.records = append(b.records, record)
		return
	}
	b.records[i] = record
}

func (b *block) removeRecords(ids []string) {
	b.records = slices.DeleteFunc(b.records, func(r rex.StatusRecord) bool { return slices.Contains(ids, r.ID) })
}
