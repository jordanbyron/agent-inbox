// Package rextest holds an in-memory Rex server for other packages' tests.
package rextest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

// RemoteControlRefusal is the text Rex.app answers with while Remote Control
// is off.
const RemoteControlRefusal = "Rex.app is not accepting actions. Turn on Remote Control in its Settings under Rex Server."

// ErrDown is what every call returns after Shutdown.
var ErrDown = errors.New("rextest: the server is not running")

// Fake has the same methods as rex.Client, backed by sessions, windows and
// blocks a test adds. Changes made through either kind of method come out
// of every stream Events returned, as the real server's events would.
type Fake struct {
	mu             sync.Mutex
	server         rex.Server
	sessions       []*session
	apps           []rex.App
	remoteOff      bool
	down           bool
	captures       map[string]string
	sent           map[string][]string
	lastID         int
	streams        []*stream
	started        []rex.StartOptions
	closedBlocks   []string
	detachedBlocks []string
	attached       []rex.AttachOptions
	dirAsked       map[string]int
	closedWindows  []string
	focusedBlocks  []string
	shown          []string
	layers         []rex.LayerOptions
	parked         []rex.ParkOptions
	noStatus       map[string]bool
}

type session struct {
	id       string
	label    string
	active   string
	revision int
	windows  []*window
	detached []*block
}

type window struct {
	id      string
	label   string
	focused string
	blocks  []*block
}

type block struct {
	id        string
	label     string
	dir       string
	process   rex.Process
	minimized bool
	records   []rex.StatusRecord
}

// New returns an empty Fake whose server has the given identity.
func New(server rex.Server) *Fake {
	return &Fake{server: server, captures: map[string]string{}, sent: map[string][]string{}, noStatus: map[string]bool{}}
}

// AddSession adds a session and returns its id.
func (f *Fake) AddSession(label string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addSession(label).id
}

// AddWindow adds a window to a session and returns its id. A session's first
// window becomes its active one.
func (f *Fake) AddWindow(sessionID, label string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.session(sessionID)
	if err != nil {
		return "", err
	}
	return f.addWindow(s, label).id, nil
}

// AddBlock adds a block to a window and returns its id.
func (f *Fake) AddBlock(sessionID, windowID, label string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, w, err := f.window(sessionID, windowID)
	if err != nil {
		return "", err
	}
	return f.addBlock(s, w, label, "").id, nil
}

// SetStatus replaces the block's record with the same id, as an OSC 7501
// report would.
func (f *Fake) SetStatus(sessionID, blockID string, record rex.StatusRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(b.records, func(r rex.StatusRecord) bool { return r.ID == record.ID })
	if i < 0 {
		b.records = append(b.records, record)
	} else {
		b.records[i] = record
	}
	f.emit(rex.Event{Type: rex.EventStatusChanged, SessionID: sessionID, BlockID: blockID, Record: record})
	return nil
}

// RemoveStatus removes the block's records with the given ids, the root
// being "".
func (f *Fake) RemoveStatus(sessionID, blockID string, ids ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	b.records = slices.DeleteFunc(b.records, func(r rex.StatusRecord) bool { return slices.Contains(ids, r.ID) })
	f.emit(rex.Event{Type: rex.EventStatusRemoved, SessionID: sessionID, BlockID: blockID, RecordIDs: ids})
	return nil
}

// ExitBlock ends a block's program, which closes the block as it would in
// Rex, without counting as a CloseBlock request.
func (f *Fake) ExitBlock(sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, w, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	f.emit(rex.Event{Type: rex.EventProgramExited, SessionID: sessionID, BlockID: blockID})
	f.removeBlock(s, w, b)
	return nil
}

// SetActiveWindow makes a window its session's active one, as a click on
// its tab would.
func (f *Fake) SetActiveWindow(sessionID, windowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _, err := f.window(sessionID, windowID)
	if err != nil {
		return err
	}
	f.activate(s, windowID)
	return nil
}

// SetFocusedBlock moves a window's focus to blockID, as Rex.app would,
// without counting as a FocusBlock request.
func (f *Fake) SetFocusedBlock(sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, w, _, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	w.focused = blockID
	f.viewChanged(s)
	return nil
}

// SetMinimized marks a block's floating layer minimized or normal.
func (f *Fake) SetMinimized(sessionID, blockID string, minimized bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	b.minimized = minimized
	f.viewChanged(s)
	return nil
}

// RemoveSession destroys a session and closes its blocks.
func (f *Fake) RemoveSession(sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.session(sessionID)
	if err != nil {
		return err
	}
	for _, w := range s.windows {
		for _, b := range w.blocks {
			f.emit(rex.Event{Type: rex.EventBlockClosed, SessionID: s.id, BlockID: b.id})
		}
	}
	for _, b := range s.detached {
		f.emit(rex.Event{Type: rex.EventBlockClosed, SessionID: s.id, BlockID: b.id})
	}
	f.sessions = slices.DeleteFunc(f.sessions, func(other *session) bool { return other == s })
	f.emit(rex.Event{Type: rex.EventSessionDestroyed, SessionID: s.id})
	return nil
}

// AddApp connects a Rex app attached to the given sessions and returns its
// client id.
func (f *Fake) AddApp(label string, sessionIDs ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	app := rex.App{ClientID: f.newID("client"), Label: label, SessionIDs: sessionIDs}
	f.apps = append(f.apps, app)
	f.emit(rex.Event{Type: rex.EventClientJoined, ClientID: app.ClientID, ClientKind: "app"})
	for _, sessionID := range sessionIDs {
		f.emit(rex.Event{Type: rex.EventClientConnected, SessionID: sessionID, ClientID: app.ClientID})
	}
	return app.ClientID
}

// RemoveApp disconnects an app AddApp connected.
func (f *Fake) RemoveApp(clientID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.apps, func(app rex.App) bool { return app.ClientID == clientID })
	if i < 0 {
		return
	}
	app := f.apps[i]
	f.apps = slices.Delete(f.apps, i, i+1)
	for _, sessionID := range app.SessionIDs {
		f.emit(rex.Event{Type: rex.EventClientDisconnected, SessionID: sessionID, ClientID: clientID})
	}
	f.emit(rex.Event{Type: rex.EventClientLeft, ClientID: clientID})
}

// SetRemoteControl turns the apps' Remote Control setting on or off. While
// it is off, Show fails with an error matching rex.ErrRemoteControlOff.
func (f *Fake) SetRemoteControl(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remoteOff = !on
}

// SetCapture sets what Capture returns for a block.
func (f *Fake) SetCapture(blockID, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.captures[blockID] = text
}

// SetDir sets the working directory Dir reports for a block.
func (f *Fake) SetDir(sessionID, blockID, dir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	b.dir = dir
	b.process.Dir = dir
	return nil
}

// SetProcess sets the running program Process reports for a block.
func (f *Fake) SetProcess(sessionID, blockID string, p rex.Process) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	b.process = p
	if p.Dir != "" {
		b.dir = p.Dir
	} else {
		b.process.Dir = b.dir
	}
	return nil
}

// GoAway ends every open stream with rex.ErrStreamEnded, as the server
// going away would.
func (f *Fake) GoAway() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.endStreams()
}

// Shutdown stops the server: every open stream ends as GoAway ends it, and
// every call after fails as one to a server that is not running would.
func (f *Fake) Shutdown() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = true
	f.endStreams()
}

// endStreams ends every open stream; the caller holds f.mu.
func (f *Fake) endStreams() {
	for _, st := range f.streams {
		st.end(rex.ErrStreamEnded)
	}
	f.streams = nil
}

// Recover undoes Shutdown: calls reach the server again, and a stream
// Events returns from now on stays open.
func (f *Fake) Recover() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = false
}

// Started returns the options of every Start call, in order.
func (f *Fake) Started() []rex.StartOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.started)
}

// ClosedBlocks returns the blocks CloseBlock was asked to close, in order.
func (f *Fake) ClosedBlocks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.closedBlocks)
}

// DetachedBlocks returns the blocks DetachBlock detached, in order.
func (f *Fake) DetachedBlocks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.detachedBlocks)
}

// Attached returns the options of every Attach call, in order.
func (f *Fake) Attached() []rex.AttachOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.attached)
}

// ClosedWindows returns the windows CloseWindow was asked to close, in order.
func (f *Fake) ClosedWindows() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.closedWindows)
}

// Sent returns the text Send typed into a block, in order.
func (f *Fake) Sent(blockID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent[blockID])
}

// Shown returns the blocks Show was asked to show, in order.
func (f *Fake) Shown() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.shown)
}

// FocusedBlocks returns the blocks FocusBlock was asked to focus, in order.
func (f *Fake) FocusedBlocks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.focusedBlocks)
}

// Server returns the identity New was given.
func (f *Fake) Server(ctx context.Context) (rex.Server, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.Server{}, err
	}
	return f.server, nil
}

// Sessions lists the sessions in the order they were added.
func (f *Fake) Sessions(ctx context.Context) ([]rex.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return nil, err
	}
	sessions := make([]rex.Session, 0, len(f.sessions))
	for _, s := range f.sessions {
		sessions = append(sessions, rex.Session{ID: s.id, Label: s.label})
	}
	return sessions, nil
}

// View returns a session's windows and blocks.
func (f *Fake) View(ctx context.Context, sessionID string) (rex.View, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.View{}, err
	}
	s, err := f.session(sessionID)
	if err != nil {
		return rex.View{}, err
	}
	view := rex.View{SessionID: s.id, Label: s.label, ActiveWindowID: s.active, Revision: s.revision}
	for _, w := range s.windows {
		window := rex.Window{ID: w.id, Label: w.label}
		for _, b := range w.blocks {
			window.Blocks = append(window.Blocks, rex.Block{ID: b.id, Label: b.label, Minimized: b.minimized})
		}
		if w.focused != "" {
			window.FocusedBlockID = w.focused
		} else if len(window.Blocks) > 0 {
			window.FocusedBlockID = window.Blocks[0].ID
		}
		view.Windows = append(view.Windows, window)
	}
	for _, b := range s.detached {
		view.Detached = append(view.Detached, rex.Block{ID: b.id, Label: b.label})
	}
	return view, nil
}

// Status returns a block's records in the order they were first set, and
// fails as Rex does for a block NoStatus made.
func (f *Fake) Status(ctx context.Context, sessionID, blockID string) ([]rex.StatusRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return nil, err
	}
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return nil, err
	}
	if f.noStatus[blockID] {
		return nil, &rex.Error{Command: "block.method", Code: "method_not_found", Message: `method not found: "program_status"`}
	}
	return slices.Clone(b.records), nil
}

// NoStatus makes a block one that has no program status to ask for, as a
// block that isn't a terminal is.
func (f *Fake) NoStatus(blockID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.noStatus[blockID] = true
}

// Process returns the process SetProcess, SetDir or Start gave the block.
func (f *Fake) Process(ctx context.Context, sessionID, blockID string) (rex.Process, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.Process{}, err
	}
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return rex.Process{}, err
	}
	p := b.process
	if p.Dir == "" {
		p.Dir = b.dir
	}
	return p, nil
}

// Dir returns the directory Start or SetDir gave the block, if any.
func (f *Fake) Dir(ctx context.Context, sessionID, blockID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return "", err
	}
	_, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return "", err
	}
	if f.dirAsked == nil {
		f.dirAsked = map[string]int{}
	}
	f.dirAsked[blockID]++
	return b.dir, nil
}

// DirAsked returns how many times Dir was asked about blockID.
func (f *Fake) DirAsked(blockID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dirAsked[blockID]
}

// Apps lists the apps AddApp connected.
func (f *Fake) Apps(ctx context.Context) ([]rex.App, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return nil, err
	}
	return slices.Clone(f.apps), nil
}

// Start records opts and adds the window and block they describe.
func (f *Fake) Start(ctx context.Context, opts rex.StartOptions) (rex.Started, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.Started{}, err
	}
	var s *session
	if opts.SessionID == "" {
		s = f.addSession(opts.SessionLabel)
	} else {
		var err error
		if s, err = f.session(opts.SessionID); err != nil {
			return rex.Started{}, err
		}
	}
	f.started = append(f.started, opts)
	w := f.addWindow(s, opts.WindowLabel)
	b := f.addBlock(s, w, opts.BlockLabel, opts.Dir)
	if opts.Focus {
		f.activate(s, w.id)
	}
	return rex.Started{SessionID: s.id, WindowID: w.id, BlockID: b.id}, nil
}

// OpenLayer records opts and adds a block for the layer to the window.
func (f *Fake) OpenLayer(ctx context.Context, opts rex.LayerOptions) (rex.Layer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.Layer{}, err
	}
	s, w, err := f.window(opts.SessionID, opts.WindowID)
	if err != nil {
		return rex.Layer{}, err
	}
	f.layers = append(f.layers, opts)
	b := f.addBlock(s, w, "", opts.Dir)
	return rex.Layer{ID: f.newID("layer"), BlockID: b.id}, nil
}

// Park records opts and adds the parked block to the anchor block's window.
func (f *Fake) Park(ctx context.Context, opts rex.ParkOptions) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return "", err
	}
	s, w, _, err := f.block(opts.SessionID, opts.BlockID)
	if err != nil {
		return "", err
	}
	f.parked = append(f.parked, opts)
	return f.addBlock(s, w, rex.ParkedLabel, "").id, nil
}

// Parked returns the options of every Park call, in order.
func (f *Fake) Parked() []rex.ParkOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.parked)
}

// Layers returns the options of every OpenLayer call, in order.
func (f *Fake) Layers() []rex.LayerOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.layers)
}

// CloseBlock records the request and closes the block.
func (f *Fake) CloseBlock(ctx context.Context, sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	f.closedBlocks = append(f.closedBlocks, blockID)
	f.removeBlock(s, w, b)
	return nil
}

// CloseWindow records the request and closes the window and its blocks.
func (f *Fake) CloseWindow(ctx context.Context, sessionID, windowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, err := f.window(sessionID, windowID)
	if err != nil {
		return err
	}
	f.closedWindows = append(f.closedWindows, windowID)
	f.removeWindow(s, w)
	return nil
}

// DetachBlock takes a block out of its window without closing it, keeping
// its status and directory intact.
func (f *Fake) DetachBlock(ctx context.Context, sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	if w == nil {
		return nil
	}
	f.detachedBlocks = append(f.detachedBlocks, blockID)
	w.blocks = slices.DeleteFunc(w.blocks, func(other *block) bool { return other == b })
	if w.focused == b.id {
		w.focused = ""
	}
	s.detached = append(s.detached, b)
	if len(w.blocks) == 0 {
		f.removeWindow(s, w)
		return nil
	}
	f.viewChanged(s)
	return nil
}

// Attach places a detached block into a new window in its session, beside a
// parked inbox when opts.Parked is set.
func (f *Fake) Attach(ctx context.Context, opts rex.AttachOptions) (rex.Started, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return rex.Started{}, err
	}
	s, w, b, err := f.block(opts.SessionID, opts.BlockID)
	if err != nil {
		return rex.Started{}, err
	}
	if w != nil {
		return rex.Started{}, fmt.Errorf("attaching %s: block is already in a window", opts.BlockID)
	}
	f.attached = append(f.attached, opts)
	s.detached = slices.DeleteFunc(s.detached, func(other *block) bool { return other == b })
	win := f.addWindow(s, opts.WindowLabel)
	if len(opts.Parked) > 0 {
		f.addBlock(s, win, rex.ParkedLabel, "")
	}
	win.blocks = append(win.blocks, b)
	win.focused = b.id
	f.viewChanged(s)
	return rex.Started{SessionID: s.id, WindowID: win.id, BlockID: b.id}, nil
}

// SetBlockLabel relabels a block.
func (f *Fake) SetBlockLabel(ctx context.Context, sessionID, blockID, label string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, _, b, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	b.label = label
	f.viewChanged(s)
	return nil
}

// SetWindowLabel relabels a window.
func (f *Fake) SetWindowLabel(ctx context.Context, sessionID, windowID, label string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, err := f.window(sessionID, windowID)
	if err != nil {
		return err
	}
	w.label = label
	f.viewChanged(s)
	return nil
}

// FocusBlock records the request, focuses the block, and makes its window active.
func (f *Fake) FocusBlock(ctx context.Context, sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, _, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	if w == nil {
		return fmt.Errorf("focusing block %s: it is not in a window", blockID)
	}
	f.focusedBlocks = append(f.focusedBlocks, blockID)
	changed := w.focused != blockID
	w.focused = blockID
	f.activate(s, w.id)
	if changed {
		f.viewChanged(s)
	}
	return nil
}

// Show records the request and makes the block's window active, and each
// app attached to the session displays it. With Remote Control off and an
// app attached, it fails as Rex does instead.
func (f *Fake) Show(ctx context.Context, sessionID, blockID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	s, w, _, err := f.block(sessionID, blockID)
	if err != nil {
		return err
	}
	if w == nil {
		return fmt.Errorf("showing block %s: it is not in a window", blockID)
	}
	f.shown = append(f.shown, blockID)
	f.activate(s, w.id)
	for _, app := range f.apps {
		if !slices.Contains(app.SessionIDs, sessionID) {
			continue
		}
		if f.remoteOff {
			return &rex.Error{Command: "client.perform", Code: "refused", Message: RemoteControlRefusal}
		}
		f.display(app.ClientID, s, w)
	}
	return nil
}

// Display has an app display a tab, as clicking it there would: the app
// sizes each of the tab's blocks, and the session's active window, which is
// the server's own, stays as it was.
func (f *Fake) Display(clientID, sessionID, windowID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, w, err := f.window(sessionID, windowID)
	if err != nil {
		return err
	}
	f.display(clientID, s, w)
	return nil
}

func (f *Fake) display(clientID string, s *session, w *window) {
	for _, b := range w.blocks {
		f.emit(rex.Event{Type: rex.EventBlockSized, SessionID: s.id, BlockID: b.id, ClientID: clientID})
	}
}

// Capture returns what SetCapture set for the block.
func (f *Fake) Capture(ctx context.Context, sessionID, blockID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return "", err
	}
	if _, _, _, err := f.block(sessionID, blockID); err != nil {
		return "", err
	}
	return f.captures[blockID], nil
}

// Send records text as typed into the block, for Sent to return.
func (f *Fake) Send(ctx context.Context, sessionID, blockID, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.reachable(ctx); err != nil {
		return err
	}
	if _, _, _, err := f.block(sessionID, blockID); err != nil {
		return err
	}
	f.sent[blockID] = append(f.sent[blockID], text)
	return nil
}

// Events returns a stream of every change from now on, which ends when ctx
// is canceled or GoAway or Shutdown is called, as rex.Client's does.
func (f *Fake) Events(ctx context.Context) (<-chan rex.Event, <-chan error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := newStream(ctx)
	if f.down {
		st.end(rex.ErrStreamEnded)
		return st.events, st.errs
	}
	f.streams = append(f.streams, st)
	return st.events, st.errs
}

// reachable is the error a call gets before it reaches the server; the
// caller holds f.mu.
func (f *Fake) reachable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.down {
		return ErrDown
	}
	return nil
}

func (f *Fake) emit(event rex.Event) {
	for _, st := range f.streams {
		st.push(event)
	}
}

func (f *Fake) newID(kind string) string {
	f.lastID++
	return fmt.Sprintf("%s:%d", kind, f.lastID)
}

func (f *Fake) addSession(label string) *session {
	s := &session{id: f.newID("session"), label: label}
	if s.label == "" {
		s.label = s.id
	}
	f.sessions = append(f.sessions, s)
	f.emit(rex.Event{Type: rex.EventSessionCreated, SessionID: s.id})
	return s
}

func (f *Fake) addWindow(s *session, label string) *window {
	w := &window{id: f.newID("window"), label: label}
	if w.label == "" {
		w.label = w.id
	}
	s.windows = append(s.windows, w)
	f.emit(rex.Event{Type: rex.EventWindowCreated, SessionID: s.id, WindowID: w.id})
	if s.active == "" {
		f.activate(s, w.id)
	}
	f.viewChanged(s)
	return w
}

func (f *Fake) addBlock(s *session, w *window, label, dir string) *block {
	b := &block{id: f.newID("block"), label: label, dir: dir}
	w.blocks = append(w.blocks, b)
	f.emit(rex.Event{Type: rex.EventBlockCreated, SessionID: s.id, BlockID: b.id})
	f.viewChanged(s)
	return b
}

func (f *Fake) removeBlock(s *session, w *window, b *block) {
	if w == nil {
		s.detached = slices.DeleteFunc(s.detached, func(other *block) bool { return other == b })
		f.emit(rex.Event{Type: rex.EventBlockClosed, SessionID: s.id, BlockID: b.id})
		f.viewChanged(s)
		return
	}
	w.blocks = slices.DeleteFunc(w.blocks, func(other *block) bool { return other == b })
	if w.focused == b.id {
		w.focused = ""
	}
	f.emit(rex.Event{Type: rex.EventBlockClosed, SessionID: s.id, BlockID: b.id})
	if len(w.blocks) == 0 {
		f.removeWindow(s, w)
		return
	}
	f.viewChanged(s)
}

// removeWindow follows Rex's order for session.close_window: the window's
// close comes before its blocks'.
func (f *Fake) removeWindow(s *session, w *window) {
	i := slices.Index(s.windows, w)
	s.windows = slices.Delete(s.windows, i, i+1)
	f.emit(rex.Event{Type: rex.EventWindowClosed, SessionID: s.id, WindowID: w.id})
	for _, b := range w.blocks {
		f.emit(rex.Event{Type: rex.EventBlockClosed, SessionID: s.id, BlockID: b.id})
	}
	if s.active == w.id {
		next := ""
		if len(s.windows) > 0 {
			next = s.windows[min(i, len(s.windows)-1)].id
		}
		f.activate(s, next)
	}
	f.viewChanged(s)
}

func (f *Fake) activate(s *session, windowID string) {
	if s.active == windowID {
		return
	}
	s.active = windowID
	if windowID != "" {
		f.emit(rex.Event{Type: rex.EventActiveWindowChanged, SessionID: s.id, WindowID: windowID})
	}
	f.viewChanged(s)
}

func (f *Fake) viewChanged(s *session) {
	s.revision++
	f.emit(rex.Event{Type: rex.EventViewChanged, SessionID: s.id, Revision: s.revision})
}

// session finds a session by id or label, or, as Rex does, by the id of a
// block in it.
func (f *Fake) session(id string) (*session, error) {
	for _, s := range f.sessions {
		if s.id == id || s.label == id {
			return s, nil
		}
		for _, w := range s.windows {
			for _, b := range w.blocks {
				if b.id == id {
					return s, nil
				}
			}
		}
		for _, b := range s.detached {
			if b.id == id {
				return s, nil
			}
		}
	}
	return nil, notFound("session", id)
}

func (s *session) window(id string) (*window, error) {
	for _, w := range s.windows {
		if w.id == id {
			return w, nil
		}
	}
	return nil, notFound("window", id)
}

func (f *Fake) window(sessionID, windowID string) (*session, *window, error) {
	s, err := f.session(sessionID)
	if err != nil {
		return nil, nil, err
	}
	w, err := s.window(windowID)
	if err != nil {
		return nil, nil, err
	}
	return s, w, nil
}

func (f *Fake) block(sessionID, blockID string) (*session, *window, *block, error) {
	s, err := f.session(sessionID)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, w := range s.windows {
		for _, b := range w.blocks {
			if b.id == blockID {
				return s, w, b, nil
			}
		}
	}
	for _, b := range s.detached {
		if b.id == blockID {
			return s, nil, b, nil
		}
	}
	return nil, nil, nil, notFound("block", blockID)
}

func notFound(kind, id string) error {
	return &rex.Error{Command: "fake", Code: "not_found", Message: kind + " " + id + " not found"}
}
