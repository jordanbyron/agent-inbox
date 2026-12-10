// Package rex is the one place that knows how to talk to Rex, the terminal
// multiplexer the agents run in. Other packages declare the small interface
// they need and take a *Client, or a rextest.Fake in their tests.
package rex

// Server identifies the running Rex server.
type Server struct {
	HostID     string
	InstanceID string
}

// StateID names the server's state directory. The host id survives a
// server restart; Rex leaves it out only when it has no state directory of
// its own, and then the instance id is all there is.
func (s Server) StateID() string {
	if s.HostID != "" {
		return s.HostID
	}
	return s.InstanceID
}

// Session is one Rex session.
type Session struct {
	ID    string
	Label string
}

// View is a session's windows (the app's tabs), detached blocks and which
// window is active.
type View struct {
	SessionID      string
	Label          string
	ActiveWindowID string
	// Revision goes up with every change; compare it only within one session.
	Revision int
	Windows  []Window
	// Detached holds live blocks in the session that are not in any window.
	Detached []Block
}

// Window is one tab of a session.
type Window struct {
	ID             string
	Label          string
	FocusedBlockID string
	// Blocks holds the tiled blocks in layout order, then each floating
	// layer's, back to front.
	Blocks []Block
}

// Block is one terminal in a window.
type Block struct {
	ID        string
	Label     string
	Minimized bool
}

// StatusRecord is one program status record a block holds, as reported
// with OSC 7501. Rex decodes Title and Msg from their base64.
type StatusRecord struct {
	// ID is empty for the root record and slash-separated for children.
	ID           string `json:"id"`
	State        string `json:"state"`
	Kind         string `json:"kind"`
	App          string `json:"app"`
	EffectiveApp string `json:"effective_app"`
	Title        string `json:"title"`
	Msg          string `json:"msg"`
}

// Process is the program running in a terminal block, as Rex reports it.
type Process struct {
	PID   int
	Name  string
	Argv0 string
	Dir   string
}

// App is a connected Rex app, as opposed to a CLI or other client.
type App struct {
	ClientID   string
	Label      string
	SessionIDs []string
}

// StartOptions says where and how Client.Start runs a command.
type StartOptions struct {
	// SessionID is the session to open a window in. Empty makes a new
	// session labeled SessionLabel, or one Rex names when that is empty too.
	SessionID    string
	SessionLabel string
	Command      []string
	Dir          string
	BlockLabel   string
	WindowLabel  string
	// Focus makes the new window the session's active window on the server.
	// It does not move an app; Client.Show does that.
	Focus bool
}

// Started is where Client.Start put the command.
type Started struct {
	SessionID string
	WindowID  string
	BlockID   string
}

// LayerOptions says where and how Client.OpenLayer runs a command.
type LayerOptions struct {
	SessionID string
	WindowID  string
	Command   []string
	Dir       string
	// Bounds is the layer's x, y, width and height, each a fraction of the
	// window's size.
	Bounds [4]float64
}

// ParkOptions says what Client.Park runs and beside which block.
type ParkOptions struct {
	SessionID     string
	BlockID       string
	Command       []string
	WidthFraction float64
}

// AttachOptions says which detached block Client.Attach places in a new tab
// and whether to park the inbox beside it.
type AttachOptions struct {
	SessionID     string
	BlockID       string
	WindowLabel   string
	Parked        []string
	WidthFraction float64
}

// Layer is where Client.OpenLayer put the command.
type Layer struct {
	ID      string
	BlockID string
}
