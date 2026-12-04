package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
)

// Config is what Rex made of a config file.
type Config struct {
	// Path is the file, which need not exist.
	Path   string
	Exists bool
	// Errors are what loading it complained about, warnings left out.
	Errors []string
}

type diagnostic struct {
	Severity string `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

func errorsIn(diagnostics []diagnostic) []string {
	var errs []string
	for _, d := range diagnostics {
		if d.Severity != "error" {
			continue
		}
		if d.Source != "" {
			d.Message = d.Source + ": " + d.Message
		}
		errs = append(errs, d.Message)
	}
	return errs
}

// CheckConfig loads the config file at path with this rex binary, without
// a server, and reports what it found. An empty path is the account's own
// init.lua, which is how to learn where that is.
func (c *Client) CheckConfig(ctx context.Context, path string) (Config, error) {
	args := []string{noAutostart, "config", "check", "--json"}
	if path != "" {
		args = append(args, path)
	}
	cmd := exec.CommandContext(ctx, c.bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// It exits 1 for a file with errors, having printed the same report.
	runErr := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Config{}, fmt.Errorf("rex config check: %w", ctxErr)
	}
	var out struct {
		Path        string       `json:"path"`
		Exists      bool         `json:"exists"`
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Path == "" {
		if runErr != nil {
			return Config{}, parseError("config check", stderr.String())
		}
		return Config{}, fmt.Errorf("decoding the result of rex config check: %w", err)
	}
	return Config{Path: out.Path, Exists: out.Exists, Errors: errorsIn(out.Diagnostics)}, nil
}

// ReloadConfig makes the server read its config file again and tells every
// app to fetch its keys. It returns what the file's loading complained
// about; a load with errors leaves the last good one in force.
func (c *Client) ReloadConfig(ctx context.Context) ([]string, error) {
	var out struct {
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if err := c.call(ctx, "", "server.config_reload", nil, &out); err != nil {
		return nil, err
	}
	return errorsIn(out.Diagnostics), nil
}
