package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
	"github.com/jordanbyron/agent-inbox/internal/rexconfig"
)

// rexWithConfig puts a rex on REX_BIN_DIR that names init as its config
// file, loads anything without complaint and logs each reload.
func rexWithConfig(t *testing.T, init string) (reloads func() int) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "reloads")
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
  *"config check"*) printf '{"path": "%s", "exists": true, "diagnostics": []}\n' ;;
  *server.config_reload*) echo reload >> '%s'; printf '{"generation": 2, "diagnostics": []}\n' ;;
  *) echo "Error: no reply for $*" >&2; exit 1 ;;
esac
`, init, log)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755))
	t.Setenv("REX_BIN_DIR", dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	return func() int {
		data, _ := os.ReadFile(log)
		return bytes.Count(data, []byte("reload"))
	}
}

func runLua(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"lua"}, args...))
	require.NoError(t, cmd.Execute(), out.String())
	return out.String()
}

func TestLuaPrintsASnippetToKeepByHand(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	require.Equal(t, luasnippet.Inline(exe), runLua(t))
}

func TestLuaInstallsAndUninstalls(t *testing.T) {
	init := filepath.Join(t.TempDir(), "rex", "init.lua")
	module := filepath.Join(filepath.Dir(init), "agent_inbox.lua")
	reloads := rexWithConfig(t, init)
	mine := "rex.bind(\"cmd+k\", \"pane.split\")\n"
	require.NoError(t, os.MkdirAll(filepath.Dir(init), 0o755))
	require.NoError(t, os.WriteFile(init, []byte(mine), 0o644))
	exe, err := os.Executable()
	require.NoError(t, err)
	read := func(path string) string {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}

	require.Equal(t, init+": has no agent-inbox actions; `agent-inbox lua install` adds them\n", runLua(t, "status"))

	t.Run("a dry run shows the diff and writes nothing", func(t *testing.T) {
		out := runLua(t, "install", "--dry-run")
		require.Contains(t, out, "@@ -1,1 +1,23 @@\n rex.bind(\"cmd+k\", \"pane.split\")\n+\n+"+luasnippet.Open+"\n")
		require.Contains(t, out, "Would write "+module+", whose actions run "+exe+"\n")
		require.Equal(t, mine, read(init))
		require.NoFileExists(t, module)
		require.Zero(t, reloads())
	})

	t.Run("install writes both files and reloads Rex", func(t *testing.T) {
		require.Equal(t, "Wrote "+init+", keeping the old one as "+init+".agent-inbox.bak\n"+
			"Wrote "+module+", whose actions run "+exe+"\n"+
			"Rex has reloaded its config.\n", runLua(t, "install"))
		require.Equal(t, mine+"\n"+luasnippet.Block+"\n"+luasnippet.Keys(true), read(init))
		require.Equal(t, luasnippet.Module(exe), read(module))
		require.Equal(t, 1, reloads())
		require.Equal(t, init+": installed and current, running "+exe+"\n", runLua(t, "status"))
	})

	t.Run("a second install has nothing to do", func(t *testing.T) {
		require.Equal(t, init+": already installed and current\n", runLua(t, "install"))
		require.Equal(t, 1, reloads())
	})

	t.Run("uninstall takes them out and leaves the keys", func(t *testing.T) {
		require.Contains(t, runLua(t, "uninstall", "--dry-run"), "Would remove "+module+"\n")
		require.Contains(t, runLua(t, "uninstall"), "Removed "+module+"\nRex has reloaded its config.\n")
		require.Equal(t, mine+"\n"+luasnippet.Keys(true), read(init))
		require.NoFileExists(t, module)
		require.Equal(t, init+": not installed\n", runLua(t, "uninstall"))
		require.Equal(t, init+": has no agent-inbox actions since `agent-inbox lua uninstall`; "+
			"`agent-inbox lua install` puts them back\n", runLua(t, "status"))
	})
}

func TestLooksInstalled(t *testing.T) {
	prefix := t.TempDir()
	keg := filepath.Join(prefix, "Cellar", "agent-inbox", "0.2.0", "bin", "agent-inbox")
	require.NoError(t, os.MkdirAll(filepath.Dir(keg), 0o755))
	require.NoError(t, os.WriteFile(keg, nil, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(prefix, "bin"), 0o755))
	brewed := filepath.Join(prefix, "bin", "agent-inbox")
	require.NoError(t, os.Symlink(keg, brewed))

	cases := []struct {
		name, exe string
		env       map[string]string
		want      bool
	}{
		{name: "Homebrew's link into its keg", exe: brewed, want: true},
		{name: "the default GOPATH's bin", exe: "/Users/me/go/bin/agent-inbox", want: true},
		{name: "GOBIN", exe: "/Users/me/bin/agent-inbox", env: map[string]string{"GOBIN": "/Users/me/bin"}, want: true},
		{name: "a GOPATH's bin", exe: "/work/go/bin/agent-inbox", env: map[string]string{"GOPATH": "/other:/work/go"}, want: true},
		{name: "the default GOPATH once another is set", exe: "/Users/me/go/bin/agent-inbox", env: map[string]string{"GOPATH": "/work/go"}},
		{name: "a build in a checkout", exe: "/Users/me/code/agent-inbox/agent-inbox"},
		{name: "a build in a temporary directory", exe: "/tmp/agent-inbox"},
		{name: "a directory under GOPATH's bin", exe: "/Users/me/go/bin/tools/agent-inbox"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(key string) string { return c.env[key] }
			require.Equal(t, c.want, cli.LooksInstalled(c.exe, getenv, "/Users/me"))
		})
	}
}

func TestRexActionsOffer(t *testing.T) {
	checkout := rexconfig.Installer{Bin: "/Users/me/code/agent-inbox/agent-inbox"}
	brewed := rexconfig.Installer{Bin: "/opt/homebrew/bin/agent-inbox", Unattended: true}
	scratch := rexconfig.Installer{Bin: "/tmp/agent-inbox"}
	const init = "/Users/me/.config/rex/init.lua"
	cases := []struct {
		name      string
		status    rexconfig.Status
		installer rexconfig.Installer
		want      list.RexActionsState
	}{
		{"a checkout build offers what it won't do unasked", rexconfig.Status{Init: init}, checkout, list.RexActionsMissing},
		{"and to replace a paste", rexconfig.Status{Init: init, State: rexconfig.Pasted}, checkout, list.RexActionsPasted},
		{"an installed binary leaves it to its watcher", rexconfig.Status{Init: init}, brewed, list.RexActionsSet},
		{"a scratch build offers nothing", rexconfig.Status{Init: init}, scratch, list.RexActionsSet},
		{"an uninstall is not second-guessed", rexconfig.Status{Init: init, Declined: true}, checkout, list.RexActionsSet},
		{"another agent-inbox's paste is left", rexconfig.Status{Init: init, State: rexconfig.Pasted, Foreign: true}, checkout, list.RexActionsSet},
		{"a damaged init.lua is pointed out, whatever the binary", rexconfig.Status{Init: init, State: rexconfig.Damaged, HandsOff: "why"}, brewed, list.RexActionsDamaged},
		{"but not after an uninstall", rexconfig.Status{Init: init, State: rexconfig.Damaged, Declined: true}, brewed, list.RexActionsSet},
		{"actions kept by hand are the user's choice", rexconfig.Status{Init: init, State: rexconfig.ByHand, HandsOff: "why"}, checkout, list.RexActionsSet},
		{"an install is nothing to mention", rexconfig.Status{Init: init, State: rexconfig.Installed}, checkout, list.RexActionsSet},
		{"a config Rex couldn't name says nothing", rexconfig.Status{}, checkout, list.RexActionsSet},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, cli.RexActionsOffer(c.status, c.installer))
		})
	}
}

func TestLuaInstallSaysWhyItLeavesAFileAlone(t *testing.T) {
	init := filepath.Join(t.TempDir(), "init.lua")
	rexWithConfig(t, init)
	require.NoError(t, os.WriteFile(init, []byte(luasnippet.Open+"\n"), 0o644))

	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"lua", "install"})
	require.ErrorContains(t, cmd.Execute(), "leaving "+init+" alone: its agent-inbox block is damaged")
	require.Contains(t, runLua(t, "status"), "block is damaged")
}
