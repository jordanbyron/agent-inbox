// Package rexconfig puts agent-inbox's actions into Rex's config and keeps
// them current: a module beside init.lua, which agent-inbox owns outright,
// and a marked block in init.lua that loads it.
package rexconfig

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jordanbyron/agent-inbox/internal/luasnippet"
	"github.com/jordanbyron/agent-inbox/internal/rex"
)

// Rex is what the installer asks of Rex.
type Rex interface {
	CheckConfig(ctx context.Context, path string) (rex.Config, error)
	ReloadConfig(ctx context.Context) ([]string, error)
}

// Installer edits the config of the Rex it is given.
type Installer struct {
	Rex Rex
	// Bin is this agent-inbox binary, which new actions run.
	Bin string
	// Unattended lets Auto make the first install, which it should for a
	// binary a package manager or `go install` put where it will stay.
	Unattended bool
	// Record is the file that remembers an uninstall, and an unasked
	// install the user is yet to hear of. Empty remembers nothing.
	Record string
}

// Status is how Rex's config stands with agent-inbox's actions.
type Status struct {
	// Init is init.lua, and Module agent-inbox's file beside it.
	Init, Module string
	State        State
	// HandsOff is why agent-inbox won't edit init.lua, when it won't.
	HandsOff string
	// Bin is the binary the installed module or the pasted snippet runs,
	// when there is one.
	Bin string
	// Foreign is whether Bin is some other agent-inbox than this one, and
	// still there, so that its actions are not this binary's to take over.
	Foreign bool
	// Current is whether an install is what this agent-inbox would write.
	Current bool
	// Declined is whether the user uninstalled, and has not installed since.
	Declined bool
}

// Change is what an install, update or uninstall did, or would do.
type Change struct {
	Init, Module string
	// Before and After are init.lua's text.
	Before, After string
	// ModuleBefore and ModuleAfter are the module's; empty is no file.
	ModuleBefore, ModuleAfter string
	// Backup is the copy of init.lua kept from before it changed.
	Backup string
	// Reloaded is whether the server has read the new config. ReloadErr
	// is why not, or what the server made of it.
	Reloaded  bool
	ReloadErr error
}

// Changed reports whether there was anything to do.
func (c Change) Changed() bool {
	return c.Before != c.After || c.ModuleBefore != c.ModuleAfter
}

// Diff is the change to init.lua as a unified diff, empty for none.
func (c Change) Diff() string {
	return unified(c.Init, c.Before, c.After)
}

// config is Rex's config as read under its lock.
type config struct {
	Change
	survey   survey
	handsOff error
	// loads is whether init.lua loaded cleanly before any change, so that
	// a change that breaks it can be told from one that found it broken.
	loads  bool
	unlock func()
}

// open finds init.lua, locks its directory against another agent-inbox and
// reads what is there. A directory that isn't there is made only on request.
func (i Installer) open(ctx context.Context, makeDir bool) (*config, error) {
	found, err := i.Rex.CheckConfig(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("asking Rex where its config is: %w", err)
	}
	dir := filepath.Dir(found.Path)
	c := &config{loads: len(found.Errors) == 0}
	c.Init, c.Module = found.Path, filepath.Join(dir, luasnippet.ModuleFile)
	if c.unlock, err = lock(dir, makeDir); err != nil {
		return nil, err
	}
	if c.Before, err = readText(c.Init); err == nil {
		c.ModuleBefore, err = readText(c.Module)
	}
	if err != nil {
		c.unlock()
		return nil, err
	}
	c.After, c.ModuleAfter = c.Before, c.ModuleBefore
	c.survey, c.handsOff = look(c.Before)
	return c, nil
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	return string(data), nil
}

// Status reads the config and changes nothing.
func (i Installer) Status(ctx context.Context) (Status, error) {
	c, err := i.open(ctx, false)
	if err != nil {
		return Status{}, err
	}
	defer c.unlock()
	s := Status{Init: c.Init, Module: c.Module, State: c.survey.state, Declined: i.remembered().Declined}
	if c.handsOff != nil {
		s.HandsOff = c.handsOff.Error()
		return s, nil
	}
	s.Bin, _ = luasnippet.ModuleBin(c.runs())
	_, mine := i.binToKeep(c.runs())
	s.Foreign = s.Bin != "" && !mine
	if s.State == Installed {
		c.installRunning(s.Bin)
		s.Current = !c.Changed()
	}
	return s, nil
}

// runs is the Lua that names the binary the config's actions run now: the
// module, or a pasted snippet.
func (c *config) runs() string {
	if c.survey.state == Pasted {
		return strings.Join(c.survey.lines[c.survey.from:c.survey.to], "")
	}
	return c.ModuleBefore
}

// installRunning sets c to become an install whose module runs bin.
func (c *config) installRunning(bin string) {
	c.After, c.ModuleAfter = c.survey.installed(), luasnippet.Module(bin)
}

// Install puts the block in init.lua and writes the module to run this
// binary, replacing a pasted snippet or an older install. A dry run only
// reports the change.
func (i Installer) Install(ctx context.Context, dryRun bool) (Change, error) {
	c, err := i.open(ctx, !dryRun)
	if err != nil {
		return Change{}, err
	}
	defer c.unlock()
	if err := i.plan(c); err != nil {
		return c.Change, err
	}
	change, err := c.apply(ctx, i.Rex, dryRun)
	if err == nil && !dryRun {
		// The user asked, which takes back an uninstall, and needs no notice.
		err = i.remember(record{})
	}
	return change, err
}

// plan sets c to become an install that runs this binary.
func (i Installer) plan(c *config) error {
	if c.handsOff != nil {
		return fmt.Errorf("leaving %s alone: %w", c.Init, c.handsOff)
	}
	// A path already there that reaches this binary is kept: it may be a
	// stable link, such as Homebrew's, to a path that changes on upgrade.
	bin := i.Bin
	if installed, ok := luasnippet.ModuleBin(c.runs()); ok && sameFile(installed, i.Bin) {
		bin = installed
	}
	c.installRunning(bin)
	return nil
}

// Auto is what agent-inbox does to Rex's config unasked, each time its
// watcher starts. An install is brought up to date with this binary, unless
// its module runs some other agent-inbox that is still there, which a build
// from a checkout must not take over. With Unattended, an init.lua with
// nothing of agent-inbox's, or with a pasted snippet that runs this binary
// or one that is gone, gets its first install, and a Notice of it, unless
// the user has uninstalled. Anything else is left as it is.
func (i Installer) Auto(ctx context.Context) (Change, error) {
	c, err := i.open(ctx, false)
	if err != nil {
		return Change{}, err
	}
	defer c.unlock()
	if c.handsOff != nil {
		return c.Change, nil
	}
	bin, mine := i.binToKeep(c.runs())
	switch c.survey.state {
	case Installed:
		if !mine {
			return c.Change, nil
		}
		c.installRunning(bin)
		return c.apply(ctx, i.Rex, false)
	case Absent, Pasted:
		if !i.Unattended || i.remembered().Declined || c.survey.state == Pasted && !mine {
			return c.Change, nil
		}
		if err := i.plan(c); err != nil {
			return c.Change, err
		}
		change, err := c.apply(ctx, i.Rex, false)
		if err != nil {
			return change, err
		}
		return change, i.remember(record{Notice: &Notice{Migrated: c.survey.state == Pasted, Backup: change.Backup}})
	}
	return c.Change, nil
}

// binToKeep is the binary an update of lua should run: the path lua has,
// when that is this binary, or this binary's when lua has none or its own
// is gone. It is not ok when lua runs another agent-inbox.
func (i Installer) binToKeep(lua string) (string, bool) {
	installed, ok := luasnippet.ModuleBin(lua)
	if ok && sameFile(installed, i.Bin) {
		return installed, true
	}
	if ok {
		if _, err := os.Stat(installed); !errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
	}
	return i.Bin, !Throwaway(i.Bin)
}

func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// Throwaway reports whether bin is a build that won't be there for long,
// such as one `go run` made or one in a temporary directory, which
// init.lua should not be pointed at unasked.
func Throwaway(bin string) bool {
	if strings.Contains(bin, string(filepath.Separator)+"go-build") {
		return true
	}
	for _, tmp := range []string{os.TempDir(), "/tmp", "/private/tmp"} {
		if rel, err := filepath.Rel(tmp, bin); err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

// Uninstall takes the block out of init.lua and deletes the module. Keys
// the user bound stay, as they are theirs.
func (i Installer) Uninstall(ctx context.Context, dryRun bool) (Change, error) {
	c, err := i.open(ctx, false)
	if err != nil {
		return Change{}, err
	}
	defer c.unlock()
	switch {
	case c.handsOff != nil:
		return c.Change, fmt.Errorf("leaving %s alone: %w", c.Init, c.handsOff)
	case c.survey.state == Pasted:
		return c.Change, fmt.Errorf("leaving %s alone: its agent-inbox snippet was pasted in by hand, at line %d, "+
			"and is yours to delete", c.Init, c.survey.from+1)
	case c.survey.state == Installed:
		c.After = c.survey.uninstalled()
	}
	c.ModuleAfter = ""
	change, err := c.apply(ctx, i.Rex, dryRun)
	if err == nil && !dryRun {
		err = i.remember(record{Declined: true})
	}
	return change, err
}

// apply writes the change: the module first, which nothing loads until
// init.lua says so, then init.lua once Rex has loaded a copy of it without
// complaint, then a reload so the running server has it.
func (c *config) apply(ctx context.Context, r Rex, dryRun bool) (Change, error) {
	if dryRun || !c.Changed() {
		return c.Change, nil
	}
	if c.ModuleAfter != "" {
		if err := os.MkdirAll(filepath.Dir(c.Init), 0o755); err != nil { //nolint:gosec // G301: a config directory, as Rex makes it
			return c.Change, fmt.Errorf("making %s: %w", filepath.Dir(c.Init), err)
		}
	}
	if err := c.writeModule(c.ModuleAfter); err != nil {
		return c.Change, err
	}
	if c.After != c.Before {
		if err := c.writeInit(ctx, r); err != nil {
			_ = c.writeModule(c.ModuleBefore)
			return c.Change, err
		}
	} else if c.ModuleAfter == "" {
		// Nothing loads a module that init.lua never required.
		return c.Change, nil
	}
	complaints, err := r.ReloadConfig(ctx)
	switch {
	case err != nil:
		c.ReloadErr = fmt.Errorf("the Rex server has not read it yet (run `rex config reload`): %w", err)
	case len(complaints) > 0:
		c.ReloadErr = fmt.Errorf("the Rex server read it and kept its last good config: %s", strings.Join(complaints, "; "))
	default:
		c.Reloaded = true
	}
	return c.Change, nil
}

func (c *config) writeModule(text string) error {
	if text == "" {
		if err := os.Remove(c.Module); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", c.Module, err)
		}
		return nil
	}
	return replaceFile(c.Module, text)
}

func (c *config) writeInit(ctx context.Context, r Rex) error {
	if c.loads {
		if err := c.checkCandidate(ctx, r); err != nil {
			return err
		}
	}
	if now, err := readText(c.Init); err != nil {
		return err
	} else if now != c.Before {
		return fmt.Errorf("%s changed while agent-inbox was working on it; run this again", c.Init)
	}
	if c.Before != "" {
		c.Backup = c.Init + ".agent-inbox.bak"
		if err := replaceFile(c.Backup, c.Before); err != nil {
			return err
		}
	}
	return replaceFile(c.Init, c.After)
}

// checkCandidate has Rex load the new init.lua from a copy beside the real
// one, where its require calls find the same modules.
func (c *config) checkCandidate(ctx context.Context, r Rex) error {
	candidate, err := os.CreateTemp(filepath.Dir(c.Init), "init.agent-inbox-check-*.lua")
	if err != nil {
		return fmt.Errorf("writing a copy of %s to check: %w", c.Init, err)
	}
	defer func() { _ = os.Remove(candidate.Name()) }()
	_, err = candidate.WriteString(c.After)
	if closeErr := candidate.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("writing a copy of %s to check: %w", c.Init, err)
	}
	checked, err := r.CheckConfig(ctx, candidate.Name())
	if err != nil {
		return fmt.Errorf("checking the new %s: %w", c.Init, err)
	}
	if len(checked.Errors) > 0 {
		complaints := strings.ReplaceAll(strings.Join(checked.Errors, "; "), filepath.Base(candidate.Name()), filepath.Base(c.Init))
		return fmt.Errorf("leaving %s alone: Rex would not load it with the change: %s", c.Init, complaints)
	}
	return nil
}
