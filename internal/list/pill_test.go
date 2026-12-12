package list_test

import (
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
)

// upgraded is the list running v0.2.0 with whatever installed reports on
// the binary's path.
func upgraded(t *testing.T, width, height int, installed *string) *screen {
	t.Helper()
	return released(t, width, height, "", installed, nil)
}

// released is the list running v0.2.0 with a snapshot that says latest is
// the newest release, and upgrade to install it.
func released(t *testing.T, width, height int, latest string, installed *string, upgrade func() error) *screen {
	t.Helper()
	snap := fixture(t)
	snap.Latest = latest
	s := &screen{t: t, actions: &recorder{}, clock: now}
	s.model = list.New(list.Config{
		Load:      func() (snapshot.Snapshot, time.Time, error) { return snap, now, nil },
		Actions:   s.actions,
		Now:       func() time.Time { return s.clock },
		Version:   "v0.2.0",
		Installed: func() (string, error) { return *installed, nil },
		Upgrade:   upgrade,
	})
	return s.send(tea.WindowSizeMsg{Width: width, Height: height})
}

// check lets the next reload tick ask what is installed, and answers it.
func (s *screen) check() {
	s.clock = s.clock.Add(5 * time.Second)
	s.send(s.model.Init()().(tea.BatchMsg)[0]())
	s.send(s.last().(tea.BatchMsg)[1]())
}

func TestRelaunchOnInstall(t *testing.T) {
	installed := "v0.2.0"
	s := upgraded(t, 100, 30, &installed)

	t.Run("the running version stays", func(t *testing.T) {
		s.check()
		require.False(t, s.model.Relaunching())
	})

	t.Run("an empty version stays", func(t *testing.T) {
		installed = ""
		s.check()
		require.False(t, s.model.Relaunching())
	})

	t.Run("another one installed waits while a dialog is open", func(t *testing.T) {
		installed = "v0.3.0"
		s.press("?")
		s.check()
		require.False(t, s.model.Relaunching())
		s.press("esc")
	})

	t.Run("waits while the filter is open", func(t *testing.T) {
		s.press("/")
		s.check()
		require.False(t, s.model.Relaunching())
		s.press("esc")
	})

	t.Run("waits while an action is running", func(t *testing.T) {
		s.actions.gate = make(chan struct{})
		s.send(keyPress("t"))
		pin := s.last
		s.check()
		require.False(t, s.model.Relaunching())
		close(s.actions.gate)
		s.send(pin())
		s.actions.gate = nil
	})

	t.Run("then quits to relaunch once the list is idle", func(t *testing.T) {
		s.check()
		require.True(t, s.model.Relaunching())
		require.IsType(t, tea.QuitMsg{}, s.last())
	})
}

func TestReleasePill(t *testing.T) {
	installed := "v0.2.0"
	upgrades := 0
	var upgradeErr error
	upgrade := func() error {
		upgrades++
		if upgradeErr == nil {
			installed = "v0.3.0"
		}
		return upgradeErr
	}

	t.Run("the release running shows no pill, and U does nothing", func(t *testing.T) {
		s := released(t, 100, 30, "v0.2.0", &installed, upgrade)
		require.NotContains(t, s.frame(), "available")
		s.press("U")
		require.Zero(t, upgrades)
	})

	t.Run("without a way to upgrade, it only says so", func(t *testing.T) {
		s := released(t, 100, 30, "v0.3.0", &installed, nil)
		require.Contains(t, s.frame(), "↑ agent-inbox v0.3.0 available │")
		s.press("U")
		require.Nil(t, s.last)
	})

	s := released(t, 100, 30, "v0.3.0", &installed, upgrade)

	t.Run("a newer one offers an upgrade", func(t *testing.T) {
		require.Contains(t, s.frame(), "↑ agent-inbox v0.3.0 available   U upgrade")
	})

	t.Run("a failed upgrade says why and keeps the offer", func(t *testing.T) {
		upgradeErr = errors.New("brew upgrade: Error: no bottle available")
		s.press("U")
		require.Contains(t, s.header(), "no bottle available")
		require.Contains(t, s.frame(), "U upgrade")
		upgradeErr = nil
		s.clock = s.clock.Add(5 * time.Second)
	})

	t.Run("U upgrades, then relaunches at once", func(t *testing.T) {
		s.send(keyPress("U"))
		require.Contains(t, s.frame(), "↑ Upgrading agent-inbox to v0.3.0… │")
		require.NotContains(t, s.header(), "upgrading")
		require.NotContains(t, s.frame(), "U upgrade")
		s.send(s.last()) // the upgrade
		s.send(s.last()) // the check of what is installed
		require.Equal(t, 2, upgrades)
		require.True(t, s.model.Relaunching())
		require.IsType(t, tea.QuitMsg{}, s.last())
	})
}

func TestGoldenPill(t *testing.T) {
	installed := "v0.2.0"
	upgrade := func() error { return nil }
	golden.Require(t, "release_pill_100x30", released(t, 100, 30, "v0.3.0", &installed, upgrade).frame())
	golden.Require(t, "release_pill_40x30", released(t, 40, 30, "v0.3.0", &installed, upgrade).frame())
	golden.Require(t, "upgrading_pill_100x30", released(t, 100, 30, "v0.3.0", &installed, upgrade).send(keyPress("U")).frame())
	golden.Require(t, "upgrading_pill_40x30", released(t, 40, 30, "v0.3.0", &installed, upgrade).send(keyPress("U")).frame())
}

func TestGHMissingPill(t *testing.T) {
	snap := fixture(t)
	snap.Latest = "v0.3.0"
	snap.GHMissing = true
	s := &screen{t: t, actions: &recorder{}, clock: now}
	s.model = list.New(list.Config{
		Load:    func() (snapshot.Snapshot, time.Time, error) { return snap, now, nil },
		Actions: s.actions,
		Now:     func() time.Time { return s.clock },
		Version: "v0.2.0",
	})
	s.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	require.Contains(t, s.frame(), "! Can't find gh on PATH, so pull requests aren't updating")
	require.NotContains(t, s.frame(), "available", "it outranks news of a release")
}

// rexActions is the list, 30 rows high, told how Rex's config stands by
// state, with install and dismiss counting their calls.
type rexActions struct {
	*screen
	state               list.RexActions
	installs, dismissed int
	installErr          error
}

func withRexActions(t *testing.T, width int, state list.RexActions) *rexActions {
	t.Helper()
	snap := fixture(t)
	r := &rexActions{screen: &screen{t: t, actions: &recorder{}, clock: now}, state: state}
	r.model = list.New(list.Config{
		Load:       func() (snapshot.Snapshot, time.Time, error) { return snap, now, nil },
		Actions:    r.actions,
		Now:        func() time.Time { return r.clock },
		RexActions: func() list.RexActions { return r.state },
		InstallRexActions: func() error {
			r.installs++
			return r.installErr
		},
		DismissRexActions: func() error {
			r.dismissed++
			return nil
		},
	})
	r.send(tea.WindowSizeMsg{Width: width, Height: 30})
	asked := r.model.Init()().(tea.BatchMsg)
	r.send(asked[len(asked)-1]())
	return r
}

// recheck lets the next reload tick ask about Rex's config again.
func (r *rexActions) recheck() {
	r.clock = r.clock.Add(5 * time.Second)
	r.send(r.model.Init()().(tea.BatchMsg)[0]())
	asked := r.last().(tea.BatchMsg)
	r.send(asked[len(asked)-1]())
}

func TestRexActionsPill(t *testing.T) {
	t.Run("a config with nothing to say shows no pill, and I does nothing", func(t *testing.T) {
		r := withRexActions(t, 100, list.RexActions{})
		require.NotContains(t, r.frame(), "Rex")
		r.press("I")
		require.Zero(t, r.installs+r.dismissed)
	})

	t.Run("an install the watcher makes after the list opened is told, until dismissed", func(t *testing.T) {
		r := withRexActions(t, 100, list.RexActions{})
		r.state = list.RexActions{State: list.RexActionsInstalled}
		r.recheck()
		require.Contains(t, r.frame(), "✓ Rex actions installed in init.lua   I dismiss")
		r.press("I")
		require.Equal(t, 1, r.dismissed)
		require.Zero(t, r.installs)
		require.NotContains(t, r.frame(), "dismiss")
	})

	t.Run("a migration names the backup", func(t *testing.T) {
		r := withRexActions(t, 100, list.RexActions{
			State: list.RexActionsInstalled, Migrated: true, Backup: "/home/dev/.config/rex/init.lua.agent-inbox.bak",
		})
		require.Contains(t, r.frame(),
			"✓ Pasted Rex actions replaced in init.lua, old one kept as init.lua.agent-inbox.bak   I dismiss")
	})

	t.Run("an init.lua agent-inbox won't edit points at the reason, with no key", func(t *testing.T) {
		r := withRexActions(t, 100, list.RexActions{State: list.RexActionsDamaged})
		require.Contains(t, r.frame(), "! Can't install Rex actions: `agent-inbox lua status` says why │")
		r.press("I")
		require.Zero(t, r.installs+r.dismissed)
	})

	t.Run("a pasted snippet the watcher left is offered a replacement", func(t *testing.T) {
		r := withRexActions(t, 100, list.RexActions{State: list.RexActionsPasted})
		require.Contains(t, r.frame(), "+ Rex's init.lua has agent-inbox's actions pasted by hand   I keep them current")
	})

	r := withRexActions(t, 100, list.RexActions{State: list.RexActionsMissing})

	t.Run("a config the watcher left without them offers to install", func(t *testing.T) {
		require.Contains(t, r.frame(), "+ Rex's init.lua has no agent-inbox actions   I install")
	})

	t.Run("a refused install says why and keeps the offer", func(t *testing.T) {
		r.installErr = errors.New("leaving init.lua alone: its agent-inbox block is damaged")
		r.press("I")
		require.Contains(t, r.header(), "block is damaged")
		require.Contains(t, r.frame(), "I install")
		r.installErr = nil
	})

	t.Run("I installs, and the offer goes", func(t *testing.T) {
		r.press("I")
		require.Equal(t, 2, r.installs)
		require.Contains(t, r.header(), "Rex has agent-inbox's actions")
		require.NotContains(t, r.frame(), "I install")
	})
}

func TestGoldenRexActionsPill(t *testing.T) {
	installed := list.RexActions{State: list.RexActionsInstalled, Backup: "/home/dev/.config/rex/init.lua.agent-inbox.bak"}
	golden.Require(t, "rex_actions_pill_100x30", withRexActions(t, 100, installed).frame())
	golden.Require(t, "rex_actions_pill_40x30", withRexActions(t, 40, installed).frame())
}
