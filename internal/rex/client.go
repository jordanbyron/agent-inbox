package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"time"
)

// Client talks to the Rex server by running the rex CLI, which ships with
// the server and so keeps up with its API revisions.
type Client struct {
	bin string
}

// New returns a Client that runs the rex binary at bin.
func New(bin string) *Client {
	return &Client{bin: bin}
}

// Server identifies the running server.
func (c *Client) Server(ctx context.Context) (Server, error) {
	var out struct {
		PID         int       `json:"pid"`
		InstanceID  string    `json:"instance_id"`
		HostID      string    `json:"host_id"`
		StartedAt   time.Time `json:"started_at"`
		APIRevision int       `json:"api_revision"`
	}
	if err := c.call(ctx, "", "server.status", nil, &out); err != nil {
		return Server{}, err
	}
	return Server{
		HostID:      out.HostID,
		InstanceID:  out.InstanceID,
		PID:         out.PID,
		StartedAt:   out.StartedAt,
		APIRevision: out.APIRevision,
	}, nil
}

// Sessions lists the server's sessions in Rex's order.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	var out struct {
		Sessions []struct {
			ID    string `json:"session_id"`
			Label string `json:"label"`
		} `json:"sessions"`
	}
	if err := c.call(ctx, "", "session.list", nil, &out); err != nil {
		return nil, err
	}
	sessions := make([]Session, 0, len(out.Sessions))
	for _, s := range out.Sessions {
		sessions = append(sessions, Session(s))
	}
	return sessions, nil
}

// View returns a session's windows and their blocks.
func (c *Client) View(ctx context.Context, sessionID string) (View, error) {
	var out struct {
		SessionID      string `json:"session_id"`
		Label          string `json:"label"`
		ActiveWindowID string `json:"active_window_id"`
		Revision       int    `json:"revision"`
		Windows        []struct {
			ID             string `json:"window_id"`
			Label          string `json:"label"`
			FocusedBlockID string `json:"focused_block_id"`
			Layers         []struct {
				State  string `json:"state"`
				Blocks []struct {
					ID    string `json:"block_id"`
					Label string `json:"label"`
					Owner string `json:"owner"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if err := c.call(ctx, sessionID, "session.view", nil, &out); err != nil {
		return View{}, err
	}
	view := View{
		SessionID:      out.SessionID,
		Label:          out.Label,
		ActiveWindowID: out.ActiveWindowID,
		Revision:       out.Revision,
	}
	for _, w := range out.Windows {
		window := Window{ID: w.ID, Label: w.Label, FocusedBlockID: w.FocusedBlockID}
		for _, layer := range w.Layers {
			minimized := layer.State == "minimized"
			for _, b := range layer.Blocks {
				window.Blocks = append(window.Blocks, Block{
					ID:        b.ID,
					Label:     b.Label,
					Owner:     b.Owner,
					Minimized: minimized,
				})
			}
		}
		view.Windows = append(view.Windows, window)
	}
	return view, nil
}

// TabColumns estimates how many columns wide a block's tab is: the block's
// own width over its share of the tab's width. A floating layer's rects are
// fractions of the whole tab too, so a block in one works the same.
func (c *Client) TabColumns(ctx context.Context, sessionID, blockID string) (int, error) {
	var size struct {
		Columns int `json:"columns"`
	}
	if err := c.blockMethod(ctx, sessionID, blockID, "size", &size); err != nil {
		return 0, err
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
				return int(math.Round(float64(size.Columns) / share)), nil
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

// Status returns the program status records a block holds, root first.
func (c *Client) Status(ctx context.Context, sessionID, blockID string) ([]StatusRecord, error) {
	var out struct {
		Records []StatusRecord `json:"records"`
	}
	if err := c.blockMethod(ctx, sessionID, blockID, "program_status", &out); err != nil {
		return nil, err
	}
	return out.Records, nil
}

// Dir returns where a block's program works: the foreground process's
// working directory, or the program's when nothing else is in the foreground.
// It is empty once the program has exited.
func (c *Client) Dir(ctx context.Context, sessionID, blockID string) (string, error) {
	type process struct {
		Cwd string `json:"cwd"`
	}
	var out struct {
		Child      *process `json:"child"`
		Foreground *process `json:"foreground"`
	}
	if err := c.blockMethod(ctx, sessionID, blockID, "process", &out); err != nil {
		return "", err
	}
	var dir string
	if out.Child != nil {
		dir = out.Child.Cwd
	}
	// The child can be login(1), running as root, whose cwd Rex can't read.
	if out.Foreground != nil && out.Foreground.Cwd != "" {
		dir = out.Foreground.Cwd
	}
	return dir, nil
}

// Apps lists the connected Rex apps.
func (c *Client) Apps(ctx context.Context) ([]App, error) {
	var out struct {
		Clients []struct {
			ID   string `json:"client_id"`
			Info struct {
				Label string `json:"label"`
			} `json:"info"`
			ConnectionState string   `json:"connection_state"`
			SessionIDs      []string `json:"session_ids"`
		} `json:"clients"`
	}
	args := map[string]any{"kinds": []string{"app"}}
	if err := c.call(ctx, "", "client.list", args, &out); err != nil {
		return nil, err
	}
	var apps []App
	for _, cl := range out.Clients {
		// A lost app may still reconnect, but it can't be shown anything now.
		if cl.ConnectionState == "lost" {
			continue
		}
		apps = append(apps, App{ClientID: cl.ID, Label: cl.Info.Label, SessionIDs: cl.SessionIDs})
	}
	return apps, nil
}

// Start runs a command in a new window and returns where it went. A new
// session it made is destroyed again if the window can't be made.
func (c *Client) Start(ctx context.Context, opts StartOptions) (Started, error) {
	sessionID := opts.SessionID
	if sessionID == "" {
		var err error
		if sessionID, err = c.createSession(ctx, opts.SessionLabel); err != nil {
			return Started{}, err
		}
	}
	started, err := c.newWindow(ctx, sessionID, opts)
	if err != nil && opts.SessionID == "" {
		if destroyErr := c.call(ctx, sessionID, "session.destroy", nil, nil); destroyErr != nil {
			err = errors.Join(err, fmt.Errorf("destroying the session it made: %w", destroyErr))
		}
	}
	return started, err
}

// Blocks made by session.create keep this connection as owner after it
// exits, so the app may never size them; session.new_window's are let go.
func (c *Client) createSession(ctx context.Context, label string) (string, error) {
	args := map[string]any{}
	if label != "" {
		args["label"] = label
	}
	var out struct {
		SessionID string `json:"session_id"`
	}
	if err := c.call(ctx, "", "session.create", args, &out); err != nil {
		return "", err
	}
	return out.SessionID, nil
}

func (c *Client) newWindow(ctx context.Context, sessionID string, opts StartOptions) (Started, error) {
	layout := shellLayout(shellBlock{command: opts.Command, dir: opts.Dir, label: opts.BlockLabel})
	args := map[string]any{"focus": opts.Focus, "layout": layout}
	if opts.WindowLabel != "" {
		args["window_label"] = opts.WindowLabel
	}
	var out struct {
		WindowID string   `json:"window_id"`
		BlockIDs []string `json:"block_ids"`
	}
	if err := c.call(ctx, sessionID, "session.new_window", args, &out); err != nil {
		return Started{}, err
	}
	blockID, err := singleBlock("session.new_window", out.BlockIDs)
	if err != nil {
		return Started{}, err
	}
	return Started{SessionID: sessionID, WindowID: out.WindowID, BlockID: blockID}, nil
}

// OpenLayer runs a command in a new floating layer at the front of a window,
// focused. The layer closes with its block when the command exits.
func (c *Client) OpenLayer(ctx context.Context, opts LayerOptions) (Layer, error) {
	// The block is this call's until the CLI exits, which lets it go, so
	// the app sizes it as soon as the call returns.
	args := map[string]any{
		"window_id": opts.WindowID,
		"bounds":    opts.Bounds,
		"focus":     true,
		"layout":    shellLayout(shellBlock{command: opts.Command, dir: opts.Dir, direct: true}),
	}
	var out struct {
		LayerID  string   `json:"layer_id"`
		BlockIDs []string `json:"block_ids"`
	}
	if err := c.call(ctx, opts.SessionID, "session.new_layer", args, &out); err != nil {
		return Layer{}, err
	}
	blockID, err := singleBlock("session.new_layer", out.BlockIDs)
	if err != nil {
		return Layer{}, err
	}
	return Layer{ID: out.LayerID, BlockID: blockID}, nil
}

// Park runs a command in a pane split off the left of a block, without taking focus.
func (c *Client) Park(ctx context.Context, opts ParkOptions) (string, error) {
	args := map[string]any{
		"anchor_id": opts.BlockID,
		"direction": "horizontal",
		"side":      "before",
		"ratio":     opts.WidthFraction,
		"focus":     false,
		"layout":    shellLayout(shellBlock{command: opts.Command, label: ParkedLabel, direct: true}),
	}
	var out struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := c.call(ctx, opts.SessionID, "session.new_split", args, &out); err != nil {
		return "", err
	}
	return singleBlock("session.new_split", out.BlockIDs)
}

type shellBlock struct {
	command []string
	dir     string
	label   string
	// direct skips the user's shell and login(1), for agent-inbox's own UI
	// blocks so they open without waiting on ~/.zshrc.
	direct bool
}

func shellLayout(b shellBlock) map[string]any {
	options := map[string]any{}
	if len(b.command) > 0 {
		options["command"] = b.command
		if b.direct {
			options["shell"] = "none"
			options["login"] = false
		} else {
			// Agent windows need PATH and env vars set in ~/.zshrc, where
			// installers such as Claude Code's and version managers put theirs.
			options["interactive"] = true
		}
	}
	if b.dir != "" {
		options["cwd"] = b.dir
	}
	block := map[string]any{"flavor": "com.superlogical.terminal.shell", "options": options}
	if b.label != "" {
		block["label"] = b.label
	}
	return map[string]any{"block": block}
}

func singleBlock(method string, ids []string) (string, error) {
	if len(ids) != 1 {
		return "", fmt.Errorf("rex %s: made %d blocks, want 1", method, len(ids))
	}
	return ids[0], nil
}

// CloseBlock closes a block, ending its program. Rex closes the window too
// when it was the window's last block.
func (c *Client) CloseBlock(ctx context.Context, sessionID, blockID string) error {
	return c.call(ctx, sessionID, "block.close", map[string]string{"block_id": blockID}, nil)
}

// CloseWindow closes a window and every block in it.
func (c *Client) CloseWindow(ctx context.Context, sessionID, windowID string) error {
	return c.call(ctx, sessionID, "session.close_window", map[string]string{"window_id": windowID}, nil)
}

// SetWindowLabel relabels a window, which is its tab's title.
func (c *Client) SetWindowLabel(ctx context.Context, sessionID, windowID, label string) error {
	args := map[string]string{"window_id": windowID, "label": label}
	return c.call(ctx, sessionID, "session.set_window_label", args, nil)
}

// FocusBlock focuses a block on the server and makes its window active.
func (c *Client) FocusBlock(ctx context.Context, sessionID, blockID string) error {
	return c.call(ctx, sessionID, "session.focus_block", map[string]string{"block_id": blockID}, nil)
}

// Show focuses a block on the server and asks every app attached to its
// session to select its window. The server's focus alone doesn't move an
// app. An app with Remote Control off refuses with ErrRemoteControlOff.
func (c *Client) Show(ctx context.Context, sessionID, blockID string) error {
	var described struct {
		Block struct {
			WindowID string `json:"window_id"`
		} `json:"block"`
	}
	if err := c.call(ctx, sessionID, "session.describe_block", map[string]string{"block_id": blockID}, &described); err != nil {
		return err
	}
	windowID := described.Block.WindowID
	if windowID == "" {
		return fmt.Errorf("showing block %s: it is not in a window", blockID)
	}
	if err := c.FocusBlock(ctx, sessionID, blockID); err != nil {
		return err
	}
	apps, err := c.Apps(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, app := range apps {
		if !slices.Contains(app.SessionIDs, sessionID) {
			continue
		}
		args := map[string]any{
			"client_id": app.ClientID,
			"action":    "session.select",
			"args":      map[string]string{"session_id": sessionID, "window_id": windowID},
		}
		if err := c.call(ctx, "", "client.perform", args, nil); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Capture returns a block's screen and scrollback as text, with
// soft-wrapped lines joined so a long link comes back whole.
func (c *Client) Capture(ctx context.Context, sessionID, blockID string) (string, error) {
	out, err := c.run(ctx, "capture", "capture", "-s", sessionID, "-b", blockID, "--trim", "--unwrap")
	return string(out), err
}

// Send types text into a block as if from the keyboard. It presses no
// Enter, so text left at a prompt waits there for you to send it.
func (c *Client) Send(ctx context.Context, sessionID, blockID, text string) error {
	_, err := c.run(ctx, "send", "send", "-s", sessionID, "-b", blockID, "--", text)
	return err
}

func (c *Client) blockMethod(ctx context.Context, sessionID, blockID, method string, out any) error {
	args := map[string]string{"block_id": blockID, "method": method}
	return c.call(ctx, sessionID, "block.method", args, out)
}

// call runs `rex api call`. With a session, the CLI attaches to it first,
// which every session method needs, and fills in session_id.
func (c *Client) call(ctx context.Context, sessionID, method string, args, out any) error {
	argv := []string{"api", "call"}
	if sessionID != "" {
		argv = append(argv, "-s", sessionID)
	}
	argv = append(argv, method)
	if args != nil {
		encoded, err := json.Marshal(args)
		if err != nil {
			return fmt.Errorf("encoding the arguments to %s: %w", method, err)
		}
		argv = append(argv, string(encoded))
	}
	stdout, err := c.run(ctx, method, argv...)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(stdout, out); err != nil {
		return fmt.Errorf("decoding the result of %s: %w", method, err)
	}
	return nil
}

func (c *Client) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.bin, append([]string{noAutostart}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("rex %s: %w", name, ctxErr)
	}
	if _, exited := errors.AsType[*exec.ExitError](err); exited {
		return nil, parseError(name, stderr.String())
	}
	if err != nil {
		return nil, fmt.Errorf("running rex %s: %w", name, err)
	}
	return stdout.Bytes(), nil
}

// The CLI starts a missing local server by default. A watcher asking whether
// Rex is still there must not be the thing that brings it back.
const noAutostart = "--autostart=false"
