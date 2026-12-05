// Command release cuts an agent-inbox release on each channel; bin/release runs it. See CONTRIBUTING.md.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/release"
)

type shell struct{}

func (shell) Run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

type ci struct {
	ws       *release.GitWorkspace
	progress io.Writer
}

func (c ci) Check() (string, error) {
	head, err := c.ws.Head()
	if err != nil {
		return "", err
	}
	start := time.Now()
	_, _ = fmt.Fprintf(c.progress, "running bin/ci on %.7s... ", head)
	out, err := exec.Command(filepath.Join(c.ws.Dir(), "bin", "ci"), "--no-signoff").CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		_, _ = fmt.Fprintf(c.progress, "passed in %s\n", time.Since(start).Round(time.Second))
		return "", nil
	case !errors.As(err, &exit):
		return "", fmt.Errorf("running bin/ci: %w", err)
	}
	failed := release.FailedSteps(string(out))
	_, _ = fmt.Fprintf(c.progress, "failed: %s (log: %s)\n", failed, keepLog(out))
	return failed, nil
}

// mainCI runs bin/ci with signoff in the current checkout, printing its
// progress, for a stable release of a main nobody has signed off yet.
type mainCI struct{}

func (mainCI) SignOff() error {
	_, _ = fmt.Fprintln(os.Stderr, "main is not signed off; running bin/ci")
	cmd := exec.Command(filepath.Join("bin", "ci"))
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func keepLog(out []byte) string {
	log, err := os.CreateTemp("", "agent-inbox-ci-*.log")
	if err != nil {
		return "not kept: " + err.Error()
	}
	defer func() { _ = log.Close() }()
	if _, err := log.Write(out); err != nil {
		return "not kept: " + err.Error()
	}
	return log.Name()
}

func nightly(out io.Writer, dryRun bool) error {
	sh := shell{}
	ws, err := release.OpenWorkspace(sh)
	if err != nil {
		return err
	}
	defer ws.Close()
	tap := release.NewShellTap(sh)
	defer tap.Close()
	return release.Nightly(release.NightlyEnv{
		Candidates:    release.GitHubCandidates{Shell: sh},
		Workspace:     ws,
		Checker:       ci{ws: ws, progress: os.Stderr},
		Tap:           tap,
		Releases:      release.GitHubReleases{Shell: sh},
		Now:           time.Now,
		ArchiveSHA256: func(url string) (string, error) { return release.ArchiveSHA256(sh, url) },
	}, out, dryRun)
}

func main() {
	opts, err := release.ParseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	channels := map[string]release.Channel{
		"stable":  func(out io.Writer) error { return release.Cut(shell{}, mainCI{}, out, opts) },
		"nightly": func(out io.Writer) error { return nightly(out, opts.DryRun) },
	}
	if err := release.RunChannels(os.Stdout, opts.Channels, channels); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
