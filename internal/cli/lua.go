package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rexconfig"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/upgrade"
)

func newLuaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lua",
		Short: "Print Rex actions that run this binary, for an init.lua kept by hand",
		Long: "Print Rex actions that run this binary, for an init.lua kept by hand.\n\n" +
			"`agent-inbox lua install` puts them in Rex's config for you, and from then on\n" +
			"agent-inbox keeps them current as it upgrades.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("finding this binary: %w", err)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), luasnippet.Inline(exe))
			return err
		},
	}
	var dryRun bool
	install := &cobra.Command{
		Use:   "install",
		Short: "Put the actions in Rex's config, or bring them up to date",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			installer, err := newInstaller()
			if err != nil {
				return err
			}
			change, err := installer.Install(cmd.Context(), dryRun)
			if err != nil {
				return err
			}
			return reportChange(cmd.OutOrStdout(), change, dryRun, "already installed and current")
		},
	}
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Take the actions out of Rex's config, leaving your keys",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			installer, err := newInstaller()
			if err != nil {
				return err
			}
			change, err := installer.Uninstall(cmd.Context(), dryRun)
			if err != nil {
				return err
			}
			return reportChange(cmd.OutOrStdout(), change, dryRun, "not installed")
		},
	}
	for _, c := range []*cobra.Command{install, uninstall} {
		c.Flags().BoolVar(&dryRun, "dry-run", false, "show the change to init.lua and make none")
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Say whether Rex's config has the actions, and whether they are current",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			installer, err := newInstaller()
			if err != nil {
				return err
			}
			status, err := installer.Status(cmd.Context())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), describeStatus(status))
			return err
		},
	}
	cmd.AddCommand(install, uninstall, status)
	return cmd
}

func newInstaller() (rexconfig.Installer, error) {
	bin, err := findRexBinary()
	if err != nil {
		return rexconfig.Installer{}, err
	}
	return installerFor(rex.New(bin))
}

// installerFor is the installer of this binary's actions into r's config.
func installerFor(r rexconfig.Rex) (rexconfig.Installer, error) {
	exe, err := os.Executable()
	if err != nil {
		return rexconfig.Installer{}, fmt.Errorf("finding this binary: %w", err)
	}
	root, err := state.Root()
	if err != nil {
		return rexconfig.Installer{}, err
	}
	home, _ := os.UserHomeDir()
	return rexconfig.Installer{
		Rex:        r,
		Bin:        exe,
		Unattended: looksInstalled(exe, os.Getenv, home),
		Record:     filepath.Join(root, "rex-actions.json"),
	}, nil
}

// looksInstalled reports whether exe is where Homebrew or `go install`
// puts a binary, as opposed to a build in a checkout, which should not
// point a machine's Rex at itself unasked.
func looksInstalled(exe string, getenv func(string) string, home string) bool {
	if _, _, brewed := upgrade.Homebrew(exe); brewed {
		return true
	}
	bins := []string{getenv("GOBIN")}
	gopath := getenv("GOPATH")
	if gopath == "" && home != "" {
		gopath = filepath.Join(home, "go")
	}
	for _, dir := range filepath.SplitList(gopath) {
		bins = append(bins, filepath.Join(dir, "bin"))
	}
	return slices.Contains(bins, filepath.Dir(exe))
}

func describeStatus(s rexconfig.Status) string {
	switch {
	case s.HandsOff != "":
		return s.Init + ": " + s.HandsOff
	case s.Declined && s.State != rexconfig.Installed:
		return s.Init + ": has no agent-inbox actions since `agent-inbox lua uninstall`; `agent-inbox lua install` puts them back"
	case s.State == rexconfig.Pasted:
		return s.Init + ": has a snippet pasted from `agent-inbox lua`; `agent-inbox lua install` replaces it with one agent-inbox keeps current"
	case s.State == rexconfig.Absent:
		return s.Init + ": has no agent-inbox actions; `agent-inbox lua install` adds them"
	case s.Bin == "":
		return s.Init + ": installed, but " + s.Module + " is missing or not agent-inbox's; `agent-inbox lua install` rewrites it"
	case s.Foreign:
		return s.Init + ": installed, running another agent-inbox, " + s.Bin + "; `agent-inbox lua install` points it at this one"
	case !s.Current:
		return s.Init + ": installed and out of date, running " + s.Bin
	}
	return s.Init + ": installed and current, running " + s.Bin
}

func reportChange(out io.Writer, c rexconfig.Change, dryRun bool, nothing string) error {
	var lines []string
	if !c.Changed() {
		lines = append(lines, c.Init+": "+nothing)
	}
	if dryRun {
		lines = append(lines, c.Diff())
	} else if c.After != c.Before {
		line := "Wrote " + c.Init
		if c.Backup != "" {
			line += ", keeping the old one as " + c.Backup
		}
		lines = append(lines, line)
	}
	would := map[bool]string{true: "Would write ", false: "Wrote "}
	switch c.ModuleAfter {
	case c.ModuleBefore:
	case "":
		lines = append(lines, map[bool]string{true: "Would remove ", false: "Removed "}[dryRun]+c.Module)
	default:
		bin, _ := luasnippet.ModuleBin(c.ModuleAfter)
		lines = append(lines, would[dryRun]+c.Module+", whose actions run "+bin)
	}
	switch {
	case c.Reloaded:
		lines = append(lines, "Rex has reloaded its config.")
	case c.ReloadErr != nil:
		lines = append(lines, "Warning: "+c.ReloadErr.Error())
	}
	for _, line := range lines {
		line = strings.TrimRight(line, "\n")
		if line == "" {
			continue
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// maintainRexActions installs the Rex actions or brings them up to date
// with this binary, as the watcher does each time it starts, which is
// what follows an install or an upgrade.
func maintainRexActions(ctx context.Context, r rexconfig.Rex, log *slog.Logger) {
	installer, err := installerFor(r)
	if err != nil {
		log.Warn("rex actions", "err", err)
		return
	}
	change, err := installer.Auto(ctx)
	switch {
	case err != nil:
		log.Warn("rex actions: installing or updating them", "err", err)
	case change.ReloadErr != nil:
		log.Warn("rex actions: written", "init", change.Init, "err", change.ReloadErr)
	case change.Changed():
		log.Info("rex actions: written and reloaded", "init", change.Init, "backup", change.Backup)
	}
}

// rexActions answers the list's questions about Rex's config. It asks Rex
// once, since that loads init.lua, and after that only reads the record,
// where the watcher leaves word of an install it made.
type rexActions struct {
	installer rexconfig.Installer

	mu     sync.Mutex
	asked  bool
	status rexconfig.Status
}

func (a *rexActions) state(ctx context.Context) list.RexActions {
	if notice, ok := a.installer.Notice(); ok {
		return list.RexActions{State: list.RexActionsInstalled, Migrated: notice.Migrated, Backup: notice.Backup}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.asked {
		// A config that can't be read is one to say nothing about.
		a.status, _ = a.installer.Status(ctx)
		a.asked = true
	}
	return list.RexActions{State: offer(a.status, a.installer)}
}

// offer is what the list should say of a config the watcher has not
// installed into: nothing where it will, or where the user chose that.
func offer(s rexconfig.Status, installer rexconfig.Installer) list.RexActionsState {
	offerable := !s.Declined && !s.Foreign && !installer.Unattended && !rexconfig.Throwaway(installer.Bin)
	switch {
	case s.State == rexconfig.Damaged && !s.Declined:
		return list.RexActionsDamaged
	case s.State == rexconfig.Absent && s.Init != "" && offerable:
		return list.RexActionsMissing
	case s.State == rexconfig.Pasted && offerable:
		return list.RexActionsPasted
	}
	return list.RexActionsSet
}

func (a *rexActions) install(ctx context.Context) error {
	change, err := a.installer.Install(ctx, false)
	a.mu.Lock()
	a.asked = false
	a.mu.Unlock()
	if err != nil {
		return err
	}
	return change.ReloadErr
}
