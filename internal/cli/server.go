package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/shellpath"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

// server is the Rex server agent-inbox works with, and its state directory.
type server struct {
	rex *rex.Client
	dir string
}

// findRex is a client for this machine's Rex, found as rex.FindBinary finds it.
func findRex() (*rex.Client, error) {
	bin, err := rex.FindBinary(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("agent-inbox needs Rex: %w", err)
	}
	return rex.New(bin), nil
}

func findServer(ctx context.Context) (server, error) {
	client, err := findRex()
	if err != nil {
		return server{}, err
	}
	srv, err := client.Server(ctx)
	if err != nil {
		return server{}, fmt.Errorf("cannot reach the Rex server: %w", err)
	}
	dir, err := state.Dir(srv.StateID())
	if err != nil {
		return server{}, err
	}
	applyShellPath(ctx, dir)
	return server{rex: client, dir: dir}, nil
}

// applyShellPath merges the user's cached interactive login shell PATH into
// this process so UI blocks started with shell: "none" still find harnesses,
// git hook tools and gh. Probing failures are ignored so startup never fails.
func applyShellPath(ctx context.Context, stateDir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	probed, err := shellpath.Resolve(ctx, shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    os.Getenv("SHELL"),
	})
	if err != nil || probed == "" {
		return
	}
	current := os.Getenv("PATH")
	if merged := shellpath.Merge(current, probed); merged != current {
		_ = os.Setenv("PATH", merged)
	}
}

// ensureWatcher starts this binary's watcher for the server, unless one is
// already writing a fresh snapshot.
func ensureWatcher(ctx context.Context, srv server) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding this binary to start the watcher: %w", err)
	}
	return watcher.EnsureRunning(ctx, watcher.Launch{
		StateDir: srv.dir,
		Version:  version(),
		Command:  []string{exe, "watch"},
	})
}

// watchedServer finds the server and makes sure its watcher is running,
// for a command that reads what the watcher writes.
func watchedServer(ctx context.Context) (server, error) {
	srv, err := findServer(ctx)
	if err != nil {
		return server{}, err
	}
	if err := ensureWatcher(ctx, srv); err != nil {
		return server{}, err
	}
	return srv, nil
}
