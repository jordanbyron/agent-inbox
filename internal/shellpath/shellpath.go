// Package shellpath learns the user's interactive login shell PATH and
// caches it in the state directory so blocks started without a shell still
// find harnesses, git hook tools and gh.
package shellpath

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	cacheFile         = "shell-path.json"
	defaultTimeout    = 3 * time.Second
	defaultSystemPath = "/usr/bin:/bin:/usr/sbin:/sbin"
	marker            = "__agent_inbox_shell_path__"
	probeScript       = `/bin/sh -c 'printf "` + marker + `%s` + marker + `" "$PATH"'`
)

// Prober returns the PATH a login interactive shell starts with.
type Prober interface {
	Probe(ctx context.Context, shell string) (string, error)
}

// Options says where to cache the probed PATH and what environment it runs in.
type Options struct {
	StateDir string
	Home     string
	Shell    string
	// Getenv reads environment variables such as ZDOTDIR and XDG_CONFIG_HOME.
	// Nil defaults to os.Getenv.
	Getenv func(string) string
	// Prober runs the shell when the cache is missing or stale.
	// Nil defaults to ExecProber{}.
	Prober Prober
}

type cacheEntry struct {
	Shell       string `json:"shell"`
	Fingerprint string `json:"fingerprint"`
	Path        string `json:"path"`
	Failed      bool   `json:"failed,omitempty"`
}

// Resolve returns the user's interactive login shell PATH, reading a cached
// result from opts.StateDir when the shell and its startup files are
// unchanged. When probing fails, the failure is cached for that fingerprint
// so later calls do not stall until a startup file changes.
func Resolve(ctx context.Context, opts Options) (string, error) {
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	prober := opts.Prober
	if prober == nil {
		prober = ExecProber{}
	}

	cachePath := filepath.Join(opts.StateDir, cacheFile)
	cached, hasCached := readCache(cachePath)

	shell := pickShell(opts.Shell, cached.Shell)
	if shell == "" {
		return "", nil
	}

	fp := fingerprint(shell, opts.Home, getenv)
	if hasCached && cached.Shell == shell && cached.Fingerprint == fp {
		if cached.Failed {
			return "", nil
		}
		return cached.Path, nil
	}

	probed, err := prober.Probe(ctx, shell)
	if err != nil {
		if ctx.Err() == nil && opts.StateDir != "" {
			_ = writeCache(cachePath, cacheEntry{Shell: shell, Fingerprint: fp, Failed: true})
		}
		return "", fmt.Errorf("probing %s PATH: %w", shell, err)
	}
	if probed == "" {
		if ctx.Err() == nil && opts.StateDir != "" {
			_ = writeCache(cachePath, cacheEntry{Shell: shell, Fingerprint: fp, Failed: true})
		}
		return "", nil
	}
	if opts.StateDir != "" {
		_ = writeCache(cachePath, cacheEntry{Shell: shell, Fingerprint: fp, Path: probed})
	}
	return probed, nil
}

func pickShell(requested, cached string) string {
	if s := cmp.Or(requested, cached); s != "" {
		return s
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/bin/zsh"); err == nil {
			return "/bin/zsh"
		}
	}
	return ""
}

// Merge returns current when it already contains every directory in shell, so
// overrides from an interactive terminal stay first. Otherwise it puts shell
// first and appends any extra directories from current, preserving entries
// such as REX_BIN_DIR.
func Merge(current, shell string) string {
	shellEntries := dedup(filepath.SplitList(shell))
	if len(shellEntries) == 0 {
		return current
	}
	currentEntries := filepath.SplitList(current)
	currentSet := make(map[string]bool, len(currentEntries))
	for _, dir := range currentEntries {
		if dir != "" {
			currentSet[filepath.Clean(dir)] = true
		}
	}
	superset := true
	for _, dir := range shellEntries {
		if !currentSet[filepath.Clean(dir)] {
			superset = false
			break
		}
	}
	if superset {
		return current
	}

	out := make([]string, 0, len(shellEntries)+len(currentEntries))
	seen := make(map[string]bool, len(shellEntries)+len(currentEntries))
	for _, dir := range shellEntries {
		seen[filepath.Clean(dir)] = true
		out = append(out, dir)
	}
	for _, dir := range currentEntries {
		if dir == "" {
			continue
		}
		clean := filepath.Clean(dir)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, dir)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func dedup(dirs []string) []string {
	out := make([]string, 0, len(dirs))
	seen := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		clean := filepath.Clean(dir)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, dir)
		}
	}
	return out
}

// ExecProber runs the user's shell as an interactive login shell to read its
// PATH, discarding any banner or prompt output around the result.
type ExecProber struct {
	// Timeout limits how long the shell may take. Non-positive defaults to 3s.
	Timeout time.Duration
	// Env overrides the base environment passed to the shell. Nil uses os.Environ.
	Env []string
}

// Probe runs shell with -l -i -c and returns the PATH it sets.
func (p ExecProber) Probe(ctx context.Context, shell string) (string, error) {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, shell, "-l", "-i", "-c", probeScript)
	cmd.Env = probeEnv(p.Env)
	// Detach from the caller's controlling terminal so an interactive shell
	// cannot steal the foreground process group (breaking raw mode in a TUI)
	// or prompt on /dev/tty.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// WaitDelay stops a background child spawned by rc files from holding
	// stdout open until the full timeout expires.
	cmd.WaitDelay = 200 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if probeCtx.Err() != nil {
			return "", probeCtx.Err()
		}
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	extracted, ok := extractMarked(stdout.String())
	if !ok {
		return "", errors.New("shell output did not contain the PATH marker")
	}
	return extracted, nil
}

func probeEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	out := make([]string, 0, len(base)+2)
	hasTerm := false
	for _, kv := range base {
		if strings.HasPrefix(kv, "PATH=") {
			continue
		}
		if strings.HasPrefix(kv, "TERM=") {
			hasTerm = true
		}
		out = append(out, kv)
	}
	// Start from a minimal PATH so temporary directories from one caller
	// never get baked into the shared cache.
	out = append(out, "PATH="+defaultSystemPath)
	if !hasTerm {
		// Some rc files return early on TERM=dumb.
		out = append(out, "TERM=xterm-256color")
	}
	return out
}

func extractMarked(out string) (string, bool) {
	_, rest, ok := strings.Cut(out, marker)
	if !ok {
		return "", false
	}
	value, _, ok := strings.Cut(rest, marker)
	if !ok {
		return "", false
	}
	return value, true
}

func fingerprint(shell, home string, getenv func(string) string) string {
	var b strings.Builder
	b.WriteString(shell)
	for _, path := range startupFiles(shell, home, getenv) {
		b.WriteByte('\n')
		b.WriteString(path)
		b.WriteByte('=')
		info, err := os.Stat(path)
		if err != nil {
			b.WriteString("missing")
			continue
		}
		b.WriteString(strconv.FormatInt(info.Size(), 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:16])
}

func startupFiles(shell, home string, getenv func(string) string) []string {
	if home == "" {
		return nil
	}
	switch filepath.Base(shell) {
	case "zsh":
		dir := cmp.Or(getenv("ZDOTDIR"), home)
		return []string{
			filepath.Join(dir, ".zshenv"),
			filepath.Join(dir, ".zprofile"),
			filepath.Join(dir, ".zshrc"),
			filepath.Join(dir, ".zshrc.local"),
			filepath.Join(dir, ".zlogin"),
		}
	case "bash":
		return []string{
			filepath.Join(home, ".bash_profile"),
			filepath.Join(home, ".bash_login"),
			filepath.Join(home, ".profile"),
			filepath.Join(home, ".bashrc"),
			filepath.Join(home, ".bashrc.local"),
		}
	case "fish":
		cfg := getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(cfg) {
			cfg = filepath.Join(home, ".config")
		}
		return []string{
			filepath.Join(cfg, "fish", "config.fish"),
			filepath.Join(cfg, "fish", "fish_variables"),
		}
	default:
		return []string{filepath.Join(home, ".profile")}
	}
}

func readCache(path string) (cacheEntry, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, false
	}
	var entry cacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return cacheEntry{}, false
	}
	return entry, true
}

func writeCache(path string, entry cacheEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
