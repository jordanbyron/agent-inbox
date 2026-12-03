package shellpath_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/shellpath"
)

type fakeProber struct {
	calls int
	last  string
	path  string
	err   error
}

func (f *fakeProber) Probe(_ context.Context, shell string) (string, error) {
	f.calls++
	f.last = shell
	return f.path, f.err
}

func TestMerge(t *testing.T) {
	cases := []struct {
		name    string
		current string
		shell   string
		want    string
	}{
		{
			name:    "empty shell keeps current",
			current: "/usr/bin:/bin",
			shell:   "",
			want:    "/usr/bin:/bin",
		},
		{
			name:    "empty current uses deduplicated shell",
			current: "",
			shell:   "/home/me/.local/bin:/opt/homebrew/bin:/home/me/.local/bin:/usr/bin",
			want:    "/home/me/.local/bin:/opt/homebrew/bin:/usr/bin",
		},
		{
			name:    "minimal Rex path puts shell first and keeps REX_BIN_DIR",
			current: "/Rex Server.app/Contents/MacOS:/usr/bin:/bin:/usr/sbin:/sbin",
			shell:   "/home/me/.local/bin:/home/me/.asdf/shims:/opt/homebrew/bin:/usr/bin:/bin",
			want:    "/home/me/.local/bin:/home/me/.asdf/shims:/opt/homebrew/bin:/usr/bin:/bin:/Rex Server.app/Contents/MacOS:/usr/sbin:/sbin",
		},
		{
			name:    "login path missing ~/.local/bin takes shell order",
			current: "/opt/homebrew/bin:/usr/bin:/bin:/Rex Server.app/Contents/MacOS",
			shell:   "/home/me/.local/bin:/home/me/.asdf/shims:/opt/homebrew/bin:/usr/bin:/bin",
			want:    "/home/me/.local/bin:/home/me/.asdf/shims:/opt/homebrew/bin:/usr/bin:/bin:/Rex Server.app/Contents/MacOS",
		},
		{
			name:    "interactive terminal with prepended override is left alone",
			current: "/tmp/override:/home/me/.local/bin:/opt/homebrew/bin:/usr/bin:/bin",
			shell:   "/home/me/.local/bin:/opt/homebrew/bin:/usr/bin:/bin",
			want:    "/tmp/override:/home/me/.local/bin:/opt/homebrew/bin:/usr/bin:/bin",
		},
		{
			name:    "trailing slashes match during superset check",
			current: "/tmp/override:/home/me/.local/bin/:/usr/bin",
			shell:   "/home/me/.local/bin:/usr/bin/",
			want:    "/tmp/override:/home/me/.local/bin/:/usr/bin",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, shellpath.Merge(c.current, c.shell))
		})
	}
}

func TestResolveCachesByStartupFiles(t *testing.T) {
	stateDir := t.TempDir()
	home := t.TempDir()
	zshrc := filepath.Join(home, ".zshrc")
	require.NoError(t, os.WriteFile(zshrc, []byte("export PATH=$HOME/.local/bin:$PATH\n"), 0o600))

	prober := &fakeProber{path: "/home/me/.local/bin:/usr/bin"}
	opts := shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "/bin/zsh",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	}

	got, err := shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/home/me/.local/bin:/usr/bin", got)
	require.Equal(t, 1, prober.calls)

	// Unchanged rc files hit the cache without running the shell.
	prober.path = "/should/not/be/called"
	got, err = shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/home/me/.local/bin:/usr/bin", got)
	require.Equal(t, 1, prober.calls)

	// Editing ~/.zshrc invalidates the cache and probes again.
	prober.path = "/home/me/.asdf/shims:/home/me/.local/bin:/usr/bin"
	require.NoError(t, os.WriteFile(zshrc, []byte("export PATH=$HOME/.asdf/shims:$HOME/.local/bin:$PATH\n"), 0o600))
	later := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(zshrc, later, later))

	got, err = shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/home/me/.asdf/shims:/home/me/.local/bin:/usr/bin", got)
	require.Equal(t, 2, prober.calls)

	// Creating ~/.zshrc.local also invalidates the cache.
	prober.path = "/extra:/home/me/.asdf/shims:/home/me/.local/bin:/usr/bin"
	require.NoError(t, os.WriteFile(filepath.Join(home, ".zshrc.local"), []byte("export PATH=/extra:$PATH\n"), 0o600))

	got, err = shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/extra:/home/me/.asdf/shims:/home/me/.local/bin:/usr/bin", got)
	require.Equal(t, 3, prober.calls)
}

func TestResolveTracksShellSpecificFiles(t *testing.T) {
	t.Run("zsh uses ZDOTDIR", func(t *testing.T) {
		stateDir := t.TempDir()
		home := t.TempDir()
		zdotdir := t.TempDir()
		prober := &fakeProber{path: "/a:/usr/bin"}
		opts := shellpath.Options{
			StateDir: stateDir,
			Home:     home,
			Shell:    "/bin/zsh",
			Getenv: func(k string) string {
				if k == "ZDOTDIR" {
					return zdotdir
				}
				return ""
			},
			Prober: prober,
		}
		got, err := shellpath.Resolve(t.Context(), opts)
		require.NoError(t, err)
		require.Equal(t, "/a:/usr/bin", got)

		prober.path = "/b:/usr/bin"
		require.NoError(t, os.WriteFile(filepath.Join(zdotdir, ".zshrc"), []byte("export PATH=/b:$PATH\n"), 0o600))
		got, err = shellpath.Resolve(t.Context(), opts)
		require.NoError(t, err)
		require.Equal(t, "/b:/usr/bin", got)
		require.Equal(t, 2, prober.calls)
	})

	t.Run("fish tracks fish_variables under XDG_CONFIG_HOME", func(t *testing.T) {
		stateDir := t.TempDir()
		home := t.TempDir()
		xdg := t.TempDir()
		prober := &fakeProber{path: "/a:/usr/bin"}
		opts := shellpath.Options{
			StateDir: stateDir,
			Home:     home,
			Shell:    "/opt/homebrew/bin/fish",
			Getenv: func(k string) string {
				if k == "XDG_CONFIG_HOME" {
					return xdg
				}
				return ""
			},
			Prober: prober,
		}
		got, err := shellpath.Resolve(t.Context(), opts)
		require.NoError(t, err)
		require.Equal(t, "/a:/usr/bin", got)

		prober.path = "/fish-added:/usr/bin"
		fishDir := filepath.Join(xdg, "fish")
		require.NoError(t, os.MkdirAll(fishDir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(fishDir, "fish_variables"), []byte("SETUVAR fish_user_paths:/fish-added\n"), 0o600))
		got, err = shellpath.Resolve(t.Context(), opts)
		require.NoError(t, err)
		require.Equal(t, "/fish-added:/usr/bin", got)
		require.Equal(t, 2, prober.calls)
	})
}

func TestResolveReusesCachedShellWhenUnset(t *testing.T) {
	stateDir := t.TempDir()
	home := t.TempDir()
	prober := &fakeProber{path: "/custom/bin:/usr/bin"}

	_, err := shellpath.Resolve(t.Context(), shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "/opt/homebrew/bin/fish",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	})
	require.NoError(t, err)

	got, err := shellpath.Resolve(t.Context(), shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	})
	require.NoError(t, err)
	require.Equal(t, "/custom/bin:/usr/bin", got)
	require.Equal(t, 1, prober.calls)
}

func TestResolveCachesFailureUntilRCChanges(t *testing.T) {
	stateDir := t.TempDir()
	home := t.TempDir()
	zshrc := filepath.Join(home, ".zshrc")
	require.NoError(t, os.WriteFile(zshrc, []byte("broken\n"), 0o600))

	prober := &fakeProber{err: errors.New("timed out")}
	opts := shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "/bin/zsh",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	}

	got, err := shellpath.Resolve(t.Context(), opts)
	require.Error(t, err)
	require.Empty(t, got)
	require.Equal(t, 1, prober.calls)

	// Next call sees the cached failure and skips probing.
	got, err = shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Empty(t, got)
	require.Equal(t, 1, prober.calls)

	// Fixing ~/.zshrc retries the probe.
	prober.err = nil
	prober.path = "/fixed:/usr/bin"
	require.NoError(t, os.WriteFile(zshrc, []byte("export PATH=/fixed:$PATH\n"), 0o600))
	later := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(zshrc, later, later))

	got, err = shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/fixed:/usr/bin", got)
	require.Equal(t, 2, prober.calls)
}

func TestResolveDoesNotCacheCancelledCaller(t *testing.T) {
	stateDir := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	prober := &fakeProber{err: context.Canceled}
	opts := shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "/bin/zsh",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	}

	_, err := shellpath.Resolve(ctx, opts)
	require.ErrorIs(t, err, context.Canceled)

	prober.err = nil
	prober.path = "/ok:/usr/bin"
	got, err := shellpath.Resolve(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, "/ok:/usr/bin", got)
	require.Equal(t, 2, prober.calls)
}

func TestResolveRecoversFromCorruptCache(t *testing.T) {
	stateDir := t.TempDir()
	home := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(stateDir, "shell-path.json"), []byte("{not json"), 0o600))

	prober := &fakeProber{path: "/fresh:/usr/bin"}
	got, err := shellpath.Resolve(t.Context(), shellpath.Options{
		StateDir: stateDir,
		Home:     home,
		Shell:    "/bin/zsh",
		Getenv:   func(string) string { return "" },
		Prober:   prober,
	})
	require.NoError(t, err)
	require.Equal(t, "/fresh:/usr/bin", got)
	require.Equal(t, 1, prober.calls)
}

func TestExecProber(t *testing.T) {
	writeFakeShell := func(t *testing.T, body string) string {
		t.Helper()
		bin := filepath.Join(t.TempDir(), "fake-shell")
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
		return bin
	}

	t.Run("extracts PATH across noisy banner output and ignores caller PATH", func(t *testing.T) {
		shell := writeFakeShell(t, `
echo "Welcome banner before"
if [ "$1" != "-l" ] || [ "$2" != "-i" ] || [ "$3" != "-c" ]; then
  echo "unexpected flags: $*" >&2
  exit 2
fi
PATH="/custom/bin:$PATH"
export PATH
eval "$4"
echo "Banner after"
`)
		got, err := (shellpath.ExecProber{
			Env: []string{"HOME=/tmp", "PATH=/caller/transient/dir:/usr/bin"},
		}).Probe(t.Context(), shell)
		require.NoError(t, err)
		require.Equal(t, "/custom/bin:/usr/bin:/bin:/usr/sbin:/sbin", got)
	})

	t.Run("times out a hanging shell", func(t *testing.T) {
		shell := writeFakeShell(t, `sleep 10`)
		_, err := (shellpath.ExecProber{
			Timeout: 100 * time.Millisecond,
		}).Probe(t.Context(), shell)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("fails when the shell exits non-zero", func(t *testing.T) {
		shell := writeFakeShell(t, `echo "rc error" >&2; exit 1`)
		_, err := (shellpath.ExecProber{}).Probe(t.Context(), shell)
		require.Error(t, err)
		require.ErrorContains(t, err, "rc error")
	})
}
