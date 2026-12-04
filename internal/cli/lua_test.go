package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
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
	})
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
