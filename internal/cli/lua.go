package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rexconfig"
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
	exe, err := os.Executable()
	if err != nil {
		return rexconfig.Installer{}, fmt.Errorf("finding this binary: %w", err)
	}
	return rexconfig.Installer{Rex: rex.New(bin), Bin: exe}, nil
}

func describeStatus(s rexconfig.Status) string {
	switch {
	case s.HandsOff != "":
		return s.Init + ": " + s.HandsOff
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

// updateRexActions brings installed Rex actions up to date with this
// binary, as the watcher does each time it starts, which is what follows
// an upgrade.
func updateRexActions(ctx context.Context, r rexconfig.Rex, log *slog.Logger) {
	exe, err := os.Executable()
	if err != nil {
		log.Warn("rex actions: finding this binary", "err", err)
		return
	}
	change, err := rexconfig.Installer{Rex: r, Bin: exe}.Update(ctx)
	switch {
	case err != nil:
		log.Warn("rex actions: updating them", "err", err)
	case change.ReloadErr != nil:
		log.Warn("rex actions: updated", "module", change.Module, "err", change.ReloadErr)
	case change.Changed():
		log.Info("rex actions: updated and reloaded", "module", change.Module)
	}
}

// rexActionsOffer is what the list should offer to do to Rex's config.
func rexActionsOffer(ctx context.Context, installer rexconfig.Installer) (list.RexActions, error) {
	status, err := installer.Status(ctx)
	switch {
	case err != nil || status.HandsOff != "":
		return list.RexActionsSet, err
	case status.State == rexconfig.Absent:
		return list.RexActionsMissing, nil
	case status.State == rexconfig.Pasted && !status.Foreign:
		return list.RexActionsPasted, nil
	}
	return list.RexActionsSet, nil
}

func installRexActions(ctx context.Context, installer rexconfig.Installer) error {
	change, err := installer.Install(ctx, false)
	if err != nil {
		return err
	}
	return change.ReloadErr
}
