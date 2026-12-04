package rexconfig_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/rexconfig"
)

// fakeRex stands in for the rex binary and its server. It finds init.lua
// where the test put it and calls a file broken if it holds "BROKEN".
type fakeRex struct {
	init string
	// onCheck runs as a copy of the new init.lua is checked.
	onCheck   func()
	reloadErr error

	mu      sync.Mutex
	checked []string
	reloads int
}

func (f *fakeRex) CheckConfig(_ context.Context, path string) (rex.Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if path == "" {
		path = f.init
	} else {
		f.checked = append(f.checked, filepath.Dir(path))
		if f.onCheck != nil {
			f.onCheck()
		}
	}
	config := rex.Config{Path: path}
	data, err := os.ReadFile(path)
	config.Exists = err == nil
	if strings.Contains(string(data), "BROKEN") {
		config.Errors = []string{filepath.Base(path) + ":1: syntax error"}
	}
	return config, nil
}

func (f *fakeRex) ReloadConfig(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloads++
	return nil, f.reloadErr
}

// home is a config directory of a Rex with agent-inbox installed outside
// any temporary directory, as far as Throwaway can tell.
type home struct {
	t      *testing.T
	dir    string
	init   string
	module string
	bin    string
	rex    *fakeRex
}

func newHome(t *testing.T) *home {
	t.Helper()
	root := t.TempDir()
	// The tests' own files are in the temporary directory, which would
	// make every binary in them a throwaway one.
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	h := &home{t: t, dir: filepath.Join(root, "config", "rex"), bin: filepath.Join(root, "bin", "agent-inbox")}
	h.init, h.module = filepath.Join(h.dir, "init.lua"), filepath.Join(h.dir, "agent_inbox.lua")
	h.rex = &fakeRex{init: h.init}
	h.write(h.bin, "binary")
	return h
}

func (h *home) installer() rexconfig.Installer {
	return rexconfig.Installer{Rex: h.rex, Bin: h.bin}
}

func (h *home) write(path, text string) {
	h.t.Helper()
	require.NoError(h.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(h.t, os.WriteFile(path, []byte(text), 0o644))
}

func (h *home) read(path string) string {
	h.t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	require.NoError(h.t, err)
	return string(data)
}

func (h *home) files() []string {
	h.t.Helper()
	entries, err := os.ReadDir(h.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	require.NoError(h.t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func crlf(text string) string {
	return strings.ReplaceAll(text, "\n", "\r\n")
}

const (
	mine  = "-- my own keys\nrex.bind(\"cmd+k\", \"pane.split\")\n"
	after = "require(\"rexdiff\")\n"
)

// pasted is the snippet an agent-inbox at commit printed, for a binary
// that is no longer there.
func pasted(t *testing.T, commit string) string {
	t.Helper()
	return pastedFor(t, commit, "/opt/gone/bin/agent-inbox")
}

func pastedFor(t *testing.T, commit, bin string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "pasted", commit+".lua"))
	require.NoError(t, err)
	return strings.Replace(string(data), "AGENT_INBOX", `"`+bin+`"`, 1)
}

// actionsOf is the part of a pasted snippet above its keys.
func actionsOf(snippet string) string {
	actions, _, _ := strings.Cut(snippet, "-- The keys are yours")
	return actions
}

func TestInstall(t *testing.T) {
	block := luasnippet.Block
	newest := pasted(t, "ab36949")
	cases := []struct {
		name string
		// init is init.lua before, and want what it must be after.
		init, want string
	}{
		{
			name: "no init.lua gets one, with the menu on its key",
			want: block + "\n" + luasnippet.Keys(true),
		},
		{
			name: "the block goes after what is there",
			init: mine,
			want: mine + "\n" + block + "\n" + luasnippet.Keys(true),
		},
		{
			name: "a last line with no newline is finished first",
			init: "local x = 1",
			want: "local x = 1\n\n" + block + "\n" + luasnippet.Keys(true),
		},
		{
			name: "a blank last line is not doubled",
			init: mine + "\n",
			want: mine + "\n" + block + "\n" + luasnippet.Keys(true),
		},
		{
			name: "a menu key already in use is only suggested",
			init: "rex.bind(\"cmd+i\", \"pane.zoom\")\n",
			want: "rex.bind(\"cmd+i\", \"pane.zoom\")\n\n" + block + "\n" + luasnippet.Keys(false),
		},
		{
			name: "CRLF line endings are kept",
			init: crlf(mine),
			want: crlf(mine + "\n" + block + "\n" + luasnippet.Keys(true)),
		},
		{
			name: "a block someone edited is put right, and nothing around it",
			init: mine + luasnippet.Open + "\nlocal agent_inbox = require(\"agent_inbox\")\n" + luasnippet.Close + "\n" + after,
			want: mine + block + after,
		},
		{
			name: "markers with something after the name still bound the block",
			init: luasnippet.OpenPrefix + " (an older wording)\nold\n  " + luasnippet.ClosePrefix + "\n" + after,
			want: block + after,
		},
		{
			name: "a CRLF block is put right in CRLF",
			init: crlf(mine + luasnippet.Open + "\nold\n" + luasnippet.Close + "\n" + after),
			want: crlf(mine + block + after),
		},
		{
			name: "keys left by an uninstall get the block ahead of them, and no new keys",
			init: mine + "-- my inbox key\nrex.bind(\"cmd+j\", \"agent_inbox_menu\")\n-- rex.bind(\"left\", agent_inbox.left_arrow)\n" + after,
			want: mine + block + "\n-- my inbox key\nrex.bind(\"cmd+j\", \"agent_inbox_menu\")\n-- rex.bind(\"left\", agent_inbox.left_arrow)\n" + after,
		},
		{
			name: "a pasted snippet gives way to the block, its keys kept",
			init: mine + newest + after,
			want: mine + block + "\n" +
				"-- The keys are yours to choose. One key for the command list:\n" +
				"-- rex.bind(\"cmd+i\", \"agent_inbox_menu\")\n" +
				"-- Or a key each:\n" +
				"-- rex.bind(\"cmd+shift+i\", \"agent_inbox_modal\")\n" +
				"-- rex.bind(\"cmd+shift+n\", \"agent_inbox_new\")\n\n" +
				luasnippet.LeftArrow(false) + after,
		},
		{
			name: "a pasted snippet's own keys and uncommented left arrow carry over",
			init: actionsOf(newest) +
				"-- The keys are yours to choose. One key for the command list:\n" +
				"rex.bind(\"cmd+j\", \"agent_inbox_menu\")\n" +
				"rex.bind(\"cmd+s\", \"agent_inbox_snooze\", { duration = \"1h\" })\n\n" +
				"-- The left arrow opens the inbox as a modal where Claude Code or Codex would\n" +
				"local agents_view_hints = {\n  codex = \"← for agents\",\n}\n\n" +
				"rex.bind(\"left\", function(ctx, ev)\n  toggle_modal(ctx)\n  return true\nend)\n" + after,
			want: block + "\n" +
				"-- The keys are yours to choose. One key for the command list:\n" +
				"rex.bind(\"cmd+j\", \"agent_inbox_menu\")\n" +
				"rex.bind(\"cmd+s\", \"agent_inbox_snooze\", { duration = \"1h\" })\n\n" +
				luasnippet.LeftArrow(true) + after,
		},
		{
			name: "a pasted snippet with its keys deleted leaves what follows alone",
			init: actionsOf(newest) + "local mine = function(ctx, ev)\n  return true\nend\n",
			want: block + "\n" + luasnippet.LeftArrow(false) + "\nlocal mine = function(ctx, ev)\n  return true\nend\n",
		},
		{
			name: "a pasted snippet saved with CRLF is still agent-inbox's",
			init: crlf(newest + after),
			want: crlf(block+"\n") + crlf(newest[strings.Index(newest, "-- The keys are yours"):strings.Index(newest, "\n-- The left arrow")]) +
				crlf("\n"+luasnippet.LeftArrow(false)+after),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t)
			if c.init != "" {
				h.write(h.init, c.init)
			}

			dry, err := h.installer().Install(t.Context(), true)
			require.NoError(t, err)
			require.Equal(t, c.want, dry.After)
			require.Equal(t, c.init, h.read(h.init), "a dry run wrote init.lua")
			require.Empty(t, h.read(h.module), "a dry run wrote the module")

			change, err := h.installer().Install(t.Context(), false)
			require.NoError(t, err)
			require.Equal(t, c.want, h.read(h.init))
			require.Equal(t, luasnippet.Module(h.bin), h.read(h.module))
			require.True(t, change.Reloaded)
			require.Equal(t, 1, h.rex.reloads)
			require.Equal(t, []string{h.dir}, h.rex.checked, "the new init.lua is checked from beside the old one")
			if c.init != "" {
				require.Equal(t, c.init, h.read(change.Backup))
			}

			again, err := h.installer().Install(t.Context(), false)
			require.NoError(t, err)
			require.False(t, again.Changed(), "a second install found something to do")
			require.Equal(t, 1, h.rex.reloads)

			status, err := h.installer().Status(t.Context())
			require.NoError(t, err)
			require.Equal(t, rexconfig.Status{
				Init: h.init, Module: h.module, State: rexconfig.Installed, Bin: h.bin, Current: true,
			}, status)
		})
	}
}

func TestInstallReplacesEverySnippetEverPrinted(t *testing.T) {
	snippets, err := filepath.Glob(filepath.Join("testdata", "pasted", "*.lua"))
	require.NoError(t, err)
	require.Len(t, snippets, 8)
	for _, path := range snippets {
		commit := strings.TrimSuffix(filepath.Base(path), ".lua")
		t.Run(commit, func(t *testing.T) {
			h := newHome(t)
			h.write(h.init, mine+pasted(t, commit)+after)

			status, err := h.installer().Status(t.Context())
			require.NoError(t, err)
			require.Equal(t, rexconfig.Pasted, status.State)

			_, err = h.installer().Install(t.Context(), false)
			require.NoError(t, err)
			got := h.read(h.init)
			require.True(t, strings.HasPrefix(got, mine+luasnippet.Block))
			require.True(t, strings.HasSuffix(got, luasnippet.LeftArrow(false)+after))
			outside := strings.Replace(got, luasnippet.Block, "", 1)
			require.NotContains(t, outside, "rex.action")
			require.NotContains(t, outside, "local ")
		})
	}
}

func TestInstallLeavesAlone(t *testing.T) {
	newest := pasted(t, "ab36949")
	cases := []struct {
		name, init, why string
	}{
		{
			name: "a block with its closing marker deleted",
			init: mine + luasnippet.Open + "\nlocal ok = 1\n" + after,
			why:  "block is damaged: it opens on line 3 and closes on no line",
		},
		{
			name: "a block with its opening marker deleted",
			init: "local ok = 1\n" + luasnippet.Close + "\n",
			why:  "it opens on no line and closes on line 2",
		},
		{
			name: "markers the wrong way round",
			init: luasnippet.Close + "\n" + luasnippet.Open + "\n",
			why:  "it opens on line 2 and closes on line 1",
		},
		{
			name: "two blocks",
			init: luasnippet.Block + luasnippet.Block,
			why:  "it opens on lines 1, 12 and closes on lines 11, 22",
		},
		{
			name: "a pasted snippet with a line changed",
			init: mine + strings.Replace(newest, "parked_width = 0.16", "parked_width = 0.3", 1),
			why:  "the agent-inbox snippet pasted at line 3 has been edited",
		},
		{
			name: "a pasted snippet cut short",
			init: strings.Join(strings.SplitAfter(newest, "\n")[:100], ""),
			why:  "the agent-inbox snippet pasted at line 1 has been edited",
		},
		{
			name: "the snippet `agent-inbox lua` prints now",
			init: mine + luasnippet.Inline("/opt/homebrew/bin/agent-inbox"),
			why:  "defines agent-inbox's actions by hand",
		},
		{
			name: "a module required by hand",
			init: "local inbox = require(\"agent_inbox\")\n",
			why:  "line 1 defines agent-inbox's actions by hand",
		},
		{
			name: "a block and a pasted snippet together",
			init: luasnippet.Block + newest,
			why:  "line 177 defines agent-inbox's actions a second time, outside lines 1 to 11",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t)
			h.write(h.init, c.init)

			for _, dryRun := range []bool{true, false} {
				_, err := h.installer().Install(t.Context(), dryRun)
				require.ErrorContains(t, err, "leaving "+h.init+" alone: ")
				require.ErrorContains(t, err, c.why)
				_, isHandsOff := errors.AsType[*rexconfig.HandsOffError](err)
				require.True(t, isHandsOff)
			}
			_, err := h.installer().Uninstall(t.Context(), false)
			require.ErrorContains(t, err, c.why)
			change, err := h.installer().Update(t.Context())
			require.NoError(t, err)
			require.False(t, change.Changed())

			require.Equal(t, c.init, h.read(h.init))
			require.Equal(t, []string{"init.lua"}, h.files())
			require.Zero(t, h.rex.reloads)

			status, err := h.installer().Status(t.Context())
			require.NoError(t, err)
			require.Contains(t, status.HandsOff, c.why)
		})
	}
}

func TestInstallOnDisk(t *testing.T) {
	t.Run("a symlinked init.lua stays a link, and its file is the one written", func(t *testing.T) {
		h := newHome(t)
		dotfiles := filepath.Join(t.TempDir(), "dotfiles", "init.lua")
		h.write(dotfiles, mine)
		require.NoError(t, os.MkdirAll(h.dir, 0o755))
		require.NoError(t, os.Symlink(dotfiles, h.init))

		change, err := h.installer().Install(t.Context(), false)
		require.NoError(t, err)
		info, err := os.Lstat(h.init)
		require.NoError(t, err)
		require.NotZero(t, info.Mode()&os.ModeSymlink)
		require.Contains(t, h.read(dotfiles), luasnippet.Block)
		require.Equal(t, []string{"agent_inbox.lua", "init.lua", "init.lua.agent-inbox.bak"}, h.files())
		require.Equal(t, mine, h.read(change.Backup))
		entries, err := os.ReadDir(filepath.Dir(dotfiles))
		require.NoError(t, err)
		require.Len(t, entries, 1, "something was left beside the linked file")
	})

	t.Run("a symlink to nothing is not replaced with a file", func(t *testing.T) {
		h := newHome(t)
		require.NoError(t, os.MkdirAll(h.dir, 0o755))
		require.NoError(t, os.Symlink(filepath.Join(h.dir, "gone.lua"), h.init))

		_, err := h.installer().Install(t.Context(), false)
		require.ErrorContains(t, err, "it is a symlink to a file that isn't there")
		require.Equal(t, []string{"init.lua"}, h.files())
	})

	t.Run("init.lua keeps its mode", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)
		require.NoError(t, os.Chmod(h.init, 0o600))

		_, err := h.installer().Install(t.Context(), false)
		require.NoError(t, err)
		info, err := os.Stat(h.init)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})

	t.Run("a change Rex would not load is not made", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)
		h.rex.onCheck = func() {
			candidates, err := filepath.Glob(filepath.Join(h.dir, "init.agent-inbox-check-*.lua"))
			require.NoError(t, err)
			require.Len(t, candidates, 1)
			require.Equal(t, luasnippet.Module(h.bin), h.read(h.module), "the module wasn't there for the check to load")
			h.write(candidates[0], "BROKEN")
		}

		_, err := h.installer().Install(t.Context(), false)
		require.ErrorContains(t, err, "Rex would not load it with the change: init.lua:1: syntax error")
		require.Equal(t, mine, h.read(h.init))
		require.Equal(t, []string{"init.lua"}, h.files())
		require.Zero(t, h.rex.reloads)
	})

	t.Run("an init.lua that was already broken is not checked, since any change would fail", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, "BROKEN\n")

		_, err := h.installer().Install(t.Context(), false)
		require.NoError(t, err)
		require.Empty(t, h.rex.checked)
		require.Contains(t, h.read(h.init), luasnippet.Block)
	})

	t.Run("an init.lua saved by someone else meanwhile is not overwritten", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)
		h.rex.onCheck = func() { h.write(h.init, mine+"-- saved from an editor\n") }

		_, err := h.installer().Install(t.Context(), false)
		require.ErrorContains(t, err, "changed while agent-inbox was working on it")
		require.Equal(t, mine+"-- saved from an editor\n", h.read(h.init))
		require.Equal(t, []string{"init.lua"}, h.files())
	})

	t.Run("a server that can't reload is a warning, with the files written", func(t *testing.T) {
		h := newHome(t)
		h.rex.reloadErr = errors.New("rex server.config_reload: no server")

		change, err := h.installer().Install(t.Context(), false)
		require.NoError(t, err)
		require.False(t, change.Reloaded)
		require.ErrorContains(t, change.ReloadErr, "run `rex config reload`")
		require.Contains(t, h.read(h.init), luasnippet.Block)
	})

	t.Run("installs racing each other leave one block", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				_, err := h.installer().Install(context.Background(), false)
				require.NoError(t, err)
			})
		}
		wg.Wait()
		require.Equal(t, mine+"\n"+luasnippet.Block+"\n"+luasnippet.Keys(true), h.read(h.init))
		require.Equal(t, 1, h.rex.reloads)
	})

	t.Run("a dry run makes no directory", func(t *testing.T) {
		h := newHome(t)
		_, err := h.installer().Install(t.Context(), true)
		require.NoError(t, err)
		require.NoDirExists(t, h.dir)
	})
}

func TestUpdate(t *testing.T) {
	installed := mine + luasnippet.Block + after
	cases := []struct {
		name string
		init string
		// module is the file before, made by a function of the home so it
		// can name the home's binaries.
		module func(h *home) string
		// bin is the binary running the update, the home's own if empty.
		bin  func(h *home) string
		want func(h *home) string
	}{
		{
			name:   "a module from an older agent-inbox at this path is rewritten",
			init:   installed,
			module: func(h *home) string { return luasnippet.Module(h.bin) + "-- from an older release\n" },
			want:   func(h *home) string { return luasnippet.Module(h.bin) },
		},
		{
			name: "the path the module has is kept when it reaches this binary by a link",
			init: installed,
			module: func(h *home) string {
				require.NoError(h.t, os.Symlink(h.bin, h.bin+"-link"))
				return "-- old\n" + luasnippet.Module(h.bin+"-link")
			},
			want: func(h *home) string { return luasnippet.Module(h.bin + "-link") },
		},
		{
			name: "a module that runs another agent-inbox is not this one's to rewrite",
			init: installed,
			module: func(h *home) string {
				h.write(h.bin+"-brew", "another binary")
				return "-- old\n" + luasnippet.Module(h.bin+"-brew")
			},
			want: func(h *home) string { return "-- old\n" + luasnippet.Module(h.bin+"-brew") },
		},
		{
			name:   "a module whose binary is gone is pointed at this one",
			init:   installed,
			module: func(h *home) string { return luasnippet.Module(h.bin + "-gone") },
			want:   func(h *home) string { return luasnippet.Module(h.bin) },
		},
		{
			name:   "but not at a build in a temporary directory",
			init:   installed,
			module: func(h *home) string { return luasnippet.Module(h.bin + "-gone") },
			bin: func(h *home) string {
				scratch := filepath.Join(os.TempDir(), "agent-inbox")
				h.write(scratch, "a scratch build")
				return scratch
			},
			want: func(h *home) string { return luasnippet.Module(h.bin + "-gone") },
		},
		{
			name: "nor at one `go run` built",
			init: installed,
			bin: func(h *home) string {
				built := filepath.Join(filepath.Dir(h.bin), "go-build123", "b001", "exe", "agent-inbox")
				h.write(built, "a go run build")
				return built
			},
			want: func(*home) string { return "" },
		},
		{
			name: "a missing module is written",
			init: installed,
			want: func(h *home) string { return luasnippet.Module(h.bin) },
		},
		{
			name:   "a file that isn't a module is replaced",
			init:   installed,
			module: func(*home) string { return "return {}\n" },
			want:   func(h *home) string { return luasnippet.Module(h.bin) },
		},
		{
			name: "an init.lua with no block is none of an update's business",
			init: mine,
			want: func(*home) string { return "" },
		},
		{
			name: "nor is a pasted snippet",
			init: pasted(t, "ab36949"),
			want: func(*home) string { return "" },
		},
		{
			name: "nor is no init.lua",
			want: func(*home) string { return "" },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t)
			if c.init != "" {
				h.write(h.init, c.init)
			}
			before := ""
			if c.module != nil {
				before = c.module(h)
				h.write(h.module, before)
			}
			installer := h.installer()
			if c.bin != nil {
				installer.Bin = c.bin(h)
			}

			change, err := installer.Update(t.Context())
			require.NoError(t, err)
			require.Equal(t, c.want(h), h.read(h.module))
			require.Equal(t, c.init, h.read(h.init))
			require.Equal(t, before != c.want(h), change.Changed())
			require.Equal(t, change.Changed(), change.Reloaded)
			require.Empty(t, h.rex.checked, "init.lua didn't change, so there was nothing to check")
		})
	}

	t.Run("a block from an older agent-inbox is rewritten too, with a backup", func(t *testing.T) {
		h := newHome(t)
		old := mine + luasnippet.Open + "\nrequire(\"agent_inbox\")\n" + luasnippet.Close + "\n" + after
		h.write(h.init, old)
		h.write(h.module, luasnippet.Module(h.bin))

		change, err := h.installer().Update(t.Context())
		require.NoError(t, err)
		require.Equal(t, mine+luasnippet.Block+after, h.read(h.init))
		require.Equal(t, old, h.read(change.Backup))
		require.True(t, change.Reloaded)
	})
}

func TestUninstall(t *testing.T) {
	keys := "-- my inbox key\nrex.bind(\"cmd+j\", \"agent_inbox_menu\")\n"
	cases := []struct {
		name, init, want string
	}{
		{
			name: "the block goes, and the blank line that set it off",
			init: mine + "\n" + luasnippet.Block + "\n" + keys + after,
			want: mine + "\n" + keys + after,
		},
		{
			name: "what install wrote for a new init.lua leaves only its keys",
			init: luasnippet.Block + "\n" + luasnippet.Keys(true),
			want: luasnippet.Keys(true),
		},
		{
			name: "a bound left arrow is commented out, since it needs the module",
			init: luasnippet.Block + keys + "  rex.bind(\"left\", agent_inbox.left_arrow)\n" + after,
			want: keys + "  -- rex.bind(\"left\", agent_inbox.left_arrow)\n" + after,
		},
		{
			name: "CRLF line endings are kept",
			init: crlf(mine + luasnippet.Block + "rex.bind(\"left\", agent_inbox.left_arrow)\n" + after),
			want: crlf(mine + "-- rex.bind(\"left\", agent_inbox.left_arrow)\n" + after),
		},
		{
			name: "a block that was all of init.lua leaves it empty",
			init: luasnippet.Block,
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t)
			h.write(h.init, c.init)
			h.write(h.module, luasnippet.Module(h.bin))

			dry, err := h.installer().Uninstall(t.Context(), true)
			require.NoError(t, err)
			require.Equal(t, c.want, dry.After)
			require.Equal(t, c.init, h.read(h.init))

			change, err := h.installer().Uninstall(t.Context(), false)
			require.NoError(t, err)
			require.Equal(t, c.want, h.read(h.init))
			require.NoFileExists(t, h.module)
			require.Equal(t, c.init, h.read(change.Backup))
			require.True(t, change.Reloaded)

			status, err := h.installer().Status(t.Context())
			require.NoError(t, err)
			require.Equal(t, rexconfig.Absent, status.State)
		})
	}

	t.Run("a pasted snippet is the user's to delete", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine+pasted(t, "ab36949"))

		_, err := h.installer().Uninstall(t.Context(), false)
		require.ErrorContains(t, err, "pasted in by hand, at line 3")
		require.Equal(t, mine+pasted(t, "ab36949"), h.read(h.init))
	})

	t.Run("with nothing installed there is nothing to do", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)

		change, err := h.installer().Uninstall(t.Context(), false)
		require.NoError(t, err)
		require.False(t, change.Changed())
		require.Equal(t, []string{"init.lua"}, h.files())
		require.Zero(t, h.rex.reloads)
	})

	t.Run("a module left with no block is removed, with nothing to reload", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, mine)
		h.write(h.module, luasnippet.Module(h.bin))

		_, err := h.installer().Uninstall(t.Context(), false)
		require.NoError(t, err)
		require.Equal(t, []string{"init.lua"}, h.files())
		require.Zero(t, h.rex.reloads)
	})
}

func TestInstallKeepsAPathThatReachesThisBinary(t *testing.T) {
	cases := []struct {
		name string
		// write puts the Lua that names link in the home.
		write func(h *home, link string)
	}{
		{"in a pasted snippet", func(h *home, link string) { h.write(h.init, pastedFor(h.t, "ab36949", link)) }},
		{"in an installed module", func(h *home, link string) {
			h.write(h.init, luasnippet.Block)
			h.write(h.module, "-- old\n"+luasnippet.Module(link))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t)
			link := filepath.Join(filepath.Dir(h.bin), "stable-link")
			require.NoError(t, os.Symlink(h.bin, link))
			c.write(h, link)

			_, err := h.installer().Install(t.Context(), false)
			require.NoError(t, err)
			require.Equal(t, luasnippet.Module(link), h.read(h.module))
		})
	}
}

func TestStatus(t *testing.T) {
	t.Run("actions that run another agent-inbox are foreign, until it is gone", func(t *testing.T) {
		h := newHome(t)
		other := h.bin + "-other"
		h.write(other, "another binary")
		for name, write := range map[string]func(){
			"a pasted snippet": func() { h.write(h.init, pastedFor(t, "ab36949", other)) },
			"an install": func() {
				h.write(h.init, luasnippet.Block)
				h.write(h.module, luasnippet.Module(other))
			},
		} {
			h.write(other, "another binary")
			write()
			status, err := h.installer().Status(t.Context())
			require.NoError(t, err)
			require.Equal(t, other, status.Bin, name)
			require.True(t, status.Foreign, name)

			require.NoError(t, os.Remove(other))
			status, err = h.installer().Status(t.Context())
			require.NoError(t, err)
			require.False(t, status.Foreign, name)
		}
	})

	t.Run("an install from an older agent-inbox is not current", func(t *testing.T) {
		h := newHome(t)
		h.write(h.init, luasnippet.Block)
		h.write(h.module, luasnippet.Module(h.bin)+"-- old\n")

		status, err := h.installer().Status(t.Context())
		require.NoError(t, err)
		require.Equal(t, rexconfig.Status{Init: h.init, Module: h.module, State: rexconfig.Installed, Bin: h.bin}, status)
	})

	t.Run("no config directory is an absent install, and stays no directory", func(t *testing.T) {
		h := newHome(t)

		status, err := h.installer().Status(t.Context())
		require.NoError(t, err)
		require.Equal(t, rexconfig.Absent, status.State)
		require.NoDirExists(t, h.dir)
	})
}

func TestThrowaway(t *testing.T) {
	cases := []struct {
		bin  string
		want bool
	}{
		{"/opt/homebrew/bin/agent-inbox", false},
		{"/Users/me/go/bin/agent-inbox", false},
		{"/Users/me/code/agent-inbox/agent-inbox", false},
		{"/tmp/agent-inbox", true},
		{"/private/tmp/build/agent-inbox", true},
		{filepath.Join(os.TempDir(), "agent-inbox"), true},
		{"/Users/me/Library/Caches/go-build/ab/exe/agent-inbox", true},
		{"/tmpfiles/agent-inbox", false},
	}
	for _, c := range cases {
		t.Run(c.bin, func(t *testing.T) {
			require.Equal(t, c.want, rexconfig.Throwaway(c.bin))
		})
	}
}

func TestDiff(t *testing.T) {
	h := newHome(t)
	h.write(h.init, "one\ntwo\nthree\nfour\nfive\n"+luasnippet.Open+"\nold\n"+luasnippet.Close+"\nsix\n")

	change, err := h.installer().Install(t.Context(), true)
	require.NoError(t, err)
	diff := change.Diff()
	require.True(t, strings.HasPrefix(diff, "--- "+h.init+"\n+++ "+h.init+"\n@@ -4,6 +4,14 @@\n four\n five\n "+luasnippet.Open+"\n-old\n+-- agent-inbox owns"), diff)
	require.True(t, strings.HasSuffix(diff, "+end\n "+luasnippet.Close+"\n six\n"), diff)

	h.write(h.init, change.After)
	same, err := h.installer().Install(t.Context(), true)
	require.NoError(t, err)
	require.Empty(t, same.Diff())
}

// liveRex checks files with the real rex binary, which needs no server,
// and keeps the install away from the real config and server.
type liveRex struct {
	*rex.Client
	init string
}

func (l liveRex) CheckConfig(ctx context.Context, path string) (rex.Config, error) {
	if path == "" {
		path = l.init
	}
	return l.Client.CheckConfig(ctx, path)
}

func (liveRex) ReloadConfig(context.Context) ([]string, error) {
	return nil, nil
}

func TestLive(t *testing.T) {
	if os.Getenv("AGENT_INBOX_LIVE_REX") != "1" {
		t.Skip("set AGENT_INBOX_LIVE_REX=1 to load the install with the real rex")
	}
	bin, err := rex.FindBinary(os.Getenv)
	require.NoError(t, err)
	h := newHome(t)
	live := liveRex{Client: rex.New(bin), init: h.init}
	installer := rexconfig.Installer{Rex: live, Bin: h.bin}
	h.write(h.init, mine+pasted(t, "ab36949")+"rex.bind(\"left\", agent_inbox.left_arrow)\n")

	_, err = installer.Install(t.Context(), false)
	require.NoError(t, err)
	loaded, err := live.CheckConfig(t.Context(), "")
	require.NoError(t, err)
	require.Empty(t, loaded.Errors)

	t.Run("without the module, init.lua still loads", func(t *testing.T) {
		require.NoError(t, os.Remove(h.module))
		loaded, err := live.CheckConfig(t.Context(), "")
		require.NoError(t, err)
		require.Empty(t, loaded.Errors)
	})

	t.Run("a block put after a return is refused", func(t *testing.T) {
		h.write(h.init, "return 1\n")
		_, err := installer.Install(t.Context(), false)
		require.ErrorContains(t, err, "Rex would not load it with the change")
		require.Equal(t, "return 1\n", h.read(h.init))
	})
}
