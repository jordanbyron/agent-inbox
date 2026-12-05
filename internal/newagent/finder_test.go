package newagent_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/fuzzy"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
)

// pickedBefore has ~/code/app picked often and ~/notes once; ~/code also
// holds the repositories agent-inbox and site, never picked.
func pickedBefore(s *screen) {
	projects(s)
	s.repos[filepath.Join(s.home, "code", "site")] = true
	s.opts.RecentDirs = []string{filepath.Join(s.home, "notes"), s.dir}
	s.opts.DirUses = map[string]fuzzy.Use{
		s.dir:                          {Uses: 9, Last: now.Add(-time.Hour)},
		filepath.Join(s.home, "notes"): {Uses: 1, Last: now.Add(-30 * 24 * time.Hour)},
	}
}

func (s *screen) findRows() []string {
	var rows []string
	for _, l := range s.lines() {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "▶ ") || (strings.HasPrefix(l, "        ") && strings.Contains(t, "/")) {
			rows = append(rows, strings.Join(strings.Fields(strings.TrimPrefix(t, "▶ ")), " "))
		}
	}
	return rows
}

func TestTypingOnDirectoryFindsARepository(t *testing.T) {
	s := newScreen(t, 100, 30, pickedBefore).typing("do it").to("Directory").typing("si")
	require.Contains(t, s.lineWith("▸ Directory"), "si", "the query shows on the drawer's line")
	require.Equal(t, "~/code/site git", s.findRows()[0], "a repository beside one picked before is offered")
	require.Contains(t, s.footer(), "⏎ take")
	s.press("enter")
	require.Empty(t, s.lineWith("⏎ take"), "taking it closes the finder")
	require.Equal(t, "Directory", s.focusedLabel())
	require.Contains(t, s.sentence(), "In ~/code/site,")
	s.press("ctrl+s")
	require.Equal(t, filepath.Join(s.home, "code", "site"), s.result().Dir)
}

func TestTheDirectoryFinder(t *testing.T) {
	open := func(t *testing.T) *screen {
		t.Helper()
		return newScreen(t, 100, 30, pickedBefore).typing("do it").to("Directory")
	}

	t.Run("an empty query lists the past picks first, the most used first", func(t *testing.T) {
		s := open(t).typing("x").press("backspace")
		rows := s.findRows()
		require.Equal(t, []string{"~/code/app git", "~/notes"}, rows[:2], rows)
	})

	t.Run("the last segment counts most", func(t *testing.T) {
		s := open(t).typing("no")
		require.Equal(t, "~/notes", s.findRows()[0])
	})

	t.Run("up and down move the pick, and Enter takes it", func(t *testing.T) {
		s := open(t).typing("o").press("down", "enter", "ctrl+s")
		require.NotEqual(t, s.dir, s.result().Dir)
	})

	t.Run("Esc puts back what was there", func(t *testing.T) {
		s := open(t).typing("si").press("esc")
		require.Empty(t, s.lineWith("⏎ take"))
		require.Contains(t, s.sentence(), "In ~/code/app,")
		require.False(t, s.quit, "Esc leaves the finder, not the form")
	})

	t.Run("Tab takes the pick and moves on", func(t *testing.T) {
		s := open(t).typing("si").press("tab")
		require.Equal(t, "Runner", s.focusedLabel())
		require.Contains(t, s.sentence(), "In ~/code/site,")
	})

	t.Run("Ctrl-S takes the pick and starts", func(t *testing.T) {
		s := open(t).typing("ag").press("ctrl+s")
		require.Equal(t, filepath.Join(s.home, "code", "agent-inbox"), s.result().Dir)
	})

	t.Run("matched letters are marked", func(t *testing.T) {
		s := open(t).typing("si")
		require.True(t, s.underlined("s"), "the letters the query matched are underlined")
	})

	t.Run("left and right still step the recents", func(t *testing.T) {
		s := open(t).press("right")
		require.Empty(t, s.lineWith("⏎ take"))
		require.Contains(t, s.sentence(), "In ~/notes,")
	})

	t.Run("nothing matching says so", func(t *testing.T) {
		s := open(t).typing("zzq")
		require.NotEmpty(t, s.lineWith("nothing matches zzq"))
		s.press("enter")
		require.Contains(t, s.sentence(), "In ~/code/app,", "Enter with nothing to take changes nothing")
	})
}

func TestTypingOnTheRunnerFindsACombination(t *testing.T) {
	cases := []struct {
		query string
		want  newagent.Runner
	}{
		{"op hi", newagent.Runner{Harness: "claude", Model: "opus", Effort: "high"}},
		{"hi op", newagent.Runner{Harness: "claude", Model: "opus", Effort: "high"}},
		{"cod", newagent.Runner{Harness: "codex", Model: "default", Effort: "default"}},
		{"luna max", newagent.Runner{Harness: "codex", Model: "gpt-6-luna", Effort: "max"}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			s := newScreen(t, 100, 30).typing("do it").to("Runner").typing(tc.query).press("ctrl+s")
			r := s.result()
			require.Equal(t, tc.want, newagent.Runner{Harness: r.Harness, Model: r.Model, Effort: r.Effort})
		})
	}
}

func TestTheRunnerFinder(t *testing.T) {
	t.Run("the combinations started before rank first", func(t *testing.T) {
		s := newScreen(t, 100, 30, func(s *screen) {
			s.opts.RunnerUses = map[newagent.Runner]fuzzy.Use{{Harness: "claude", Model: "fable", Effort: "max"}: {Uses: 3, Last: now}}
		}).typing("do it").to("Runner").typing("x").press("backspace")
		require.Contains(t, s.lineWith("▶"), "✳ claude fable · max effort")
		s.typing("max").press("enter")
		require.Contains(t, s.sentence(), "✳ claude fable · max effort")
	})

	t.Run("h and l type rather than step", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Runner").typing("hl")
		require.Contains(t, s.lineWith("▸ Runner"), "hl")
	})

	t.Run("Enter with no query still opens the drawer", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Runner").press("enter")
		require.Contains(t, s.lineWith("▸ Runner"), "model")
	})
}

func TestANarrowFinderKeepsTheNameAndItsMark(t *testing.T) {
	s := newScreen(t, 50, 16, longNames, func(s *screen) {
		s.opts.DirUses = map[string]fuzzy.Use{s.dir: {Uses: 2, Last: now}}
	}).typing("fix it").to("Directory").typing("long")
	require.Equal(t, "▶ …/agent-inbox-with-a-long-name git", strings.Join(strings.Fields(s.lineWith("▶")), " "))
}
