package newagent_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
)

func TestMovingBetweenFields(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want string
	}{
		{"starts on the prompt", nil, "Prompt"},
		{"Tab moves to the directory, the field changed most", []string{"tab"}, "Directory"},
		{"Tab on a directory that needs no completing moves on to the runner", []string{"tab", "tab"}, "Runner"},
		{"Tab walks every field in order", repeat("tab", 6), "Worktree"},
		{"Tab moves from the last field to Start", repeat("tab", 7), "Start"},
		{"Tab wraps to the prompt", repeat("tab", 8), "Prompt"},
		{"Shift-Tab wraps backwards to Start", []string{"shift+tab"}, "Start"},
		{"enter moves on from the last field to Start", append(repeat("tab", 6), "enter"), "Start"},
		{"down stays on a field", []string{"tab", "tab", "tab", "down"}, "Name"},
		{"up stays on a field", []string{"tab", "tab", "tab", "tab", "up"}, "Rex"},
		{"down stays in a one-row prompt", []string{"down"}, "Prompt"},
		{"up stays in a one-row prompt", []string{"up"}, "Prompt"},
		{"enter moves on from a field", []string{"tab", "tab", "tab", "enter"}, "Rex"},
		{"enter on the runner opens its drawer in place", []string{"tab", "tab", "enter"}, "Runner"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, 100, 30).press(tc.keys...)
			require.Equal(t, tc.want, s.focusedLabel())
		})
	}
}

func repeat(key string, n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = key
	}
	return keys
}

func TestPromptTakesTypingAndNewlines(t *testing.T) {
	s := newScreen(t, 100, 30).typing("first").press("enter").typing("second").press("ctrl+s")
	require.Equal(t, "first\nsecond", s.result().Prompt)
	require.True(t, s.quit)
}

func TestUpNeverLeavesThePromptForStart(t *testing.T) {
	s := newScreen(t, 100, 30).typing("half of").press("enter").typing("a thought")
	s.press("up", "up", "up", "enter")
	require.Equal(t, "Prompt", s.focusedLabel())
	_, ok := s.model.Submitted()
	require.False(t, ok)
}

func TestUpAndDownMoveWithinAPromptOfSeveralRows(t *testing.T) {
	s := newScreen(t, 100, 30).typing("abc").press("enter").typing("de")
	s.press("up").typing("X")
	require.Equal(t, "Prompt", s.focusedLabel())
	s.press("down", "down")
	require.Equal(t, "Prompt", s.focusedLabel())
	s.press("ctrl+s")
	require.Equal(t, "abXc\nde", s.result().Prompt)
}

func TestChoicesCycle(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		want string
	}{
		{"l steps right", []string{"l"}, "acceptEdits"},
		{"right steps right", []string{"right"}, "acceptEdits"},
		{"space steps right", []string{"space"}, "acceptEdits"},
		{"h wraps around to the last", []string{"h"}, "bypassPermissions"},
		{"left steps left", []string{"l", "l", "left"}, "acceptEdits"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, 100, 30).typing("do it").to("Permissions")
			s.press(tc.keys...).press("ctrl+s")
			require.Equal(t, tc.want, s.result().Permissions)
		})
	}
}

func TestStartsWithTheDefaults(t *testing.T) {
	s := newScreen(t, 100, 30).typing("do it").press("ctrl+s")
	require.Equal(t, newagent.Result{
		Prompt: "do it", Harness: "claude", Dir: s.dir, Session: "s1",
		Model: "default", Effort: "default", Permissions: "default", Worktree: true,
	}, s.result())
}

func TestStartButton(t *testing.T) {
	t.Run("Enter on it starts the agent", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").press("shift+tab", "enter")
		require.Equal(t, "do it", s.result().Prompt)
		require.False(t, s.result().ShowTab)
		require.True(t, s.quit)
	})
	t.Run("refuses an empty prompt as Ctrl-S does", func(t *testing.T) {
		s := newScreen(t, 100, 30).press("shift+tab", "enter")
		_, ok := s.model.Submitted()
		require.False(t, ok)
		require.Equal(t, "Prompt", s.focusedLabel())
	})
	t.Run("ignores the keys that change a choice", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").press("shift+tab", "l", "space", "h")
		require.Equal(t, "Start", s.focusedLabel())
		_, ok := s.model.Submitted()
		require.False(t, ok)
	})
}

func TestCtrlOShowsTheTab(t *testing.T) {
	s := newScreen(t, 100, 30).typing("do it").press("ctrl+o")
	require.True(t, s.result().ShowTab)
	require.True(t, s.quit)
}

func TestChangingHarness(t *testing.T) {
	s := newScreen(t, 100, 30).typing("do it")
	s.to("Permissions").press("l")
	s.to("Runner").press("enter", "down", "down", "right", "down", "down", "down")
	require.Contains(t, s.sentence(), "✳ claude opus · high effort")
	s.press("left", "left", "down")
	require.Contains(t, s.sentence(), "◎ codex default model · high effort")
	// A drawer shows its other choices only while it has focus.
	require.NotEmpty(t, s.lineWith("gpt-6-luna"))
	s.press("enter")
	require.Empty(t, s.lineWith("gpt-6-luna"))
	s.to("Permissions")
	require.Contains(t, s.lineWith("Permissions"), "workspace-write")
	s.press("ctrl+s")
	r := s.result()
	require.Equal(t, "codex", r.Harness)
	require.Equal(t, "default", r.Model, "opus is not a Codex model, so Model starts over")
	require.Equal(t, "high", r.Effort, "Codex offers high too, so it is kept")
	require.Equal(t, "default", r.Permissions)
}

func TestHarnessHiddenWithOneHarness(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.Harnesses = harness.Builtins()[:1] })
	s.to("Runner").press("enter")
	require.NotContains(t, s.lineWith("▸ Runner"), "harness")
	require.Contains(t, s.lineWith("▸ Runner"), "model")
}

func TestRunnerHiddenWhenTheHarnessOffersNothing(t *testing.T) {
	bare := harness.Harness{Name: "bare", App: "bare", Start: []string{"bare"}, Resume: []string{"bare"}}
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.Harnesses = harness.Set{bare} })
	require.Contains(t, s.sentence(), "start ● bare as", "only the harness, with no separators")
	require.NotContains(t, s.sentence(), "·")
	s.typing("go").press("tab", "tab")
	require.Equal(t, "Name", s.focusedLabel(), "nothing to choose is no stop")
	s.press("ctrl+s")
	require.Empty(t, s.result().Model)
}

func TestCtrlWTogglesWorktreeWithoutMovingFocus(t *testing.T) {
	s := newScreen(t, 100, 30).typing("fix").press("ctrl+w")
	require.Contains(t, s.sentence(), "without a worktree")
	s.typing(" it").to("Name").press("ctrl+w").typing("login").press("ctrl+s")
	got := s.result()
	require.True(t, got.Worktree)
	require.Equal(t, "fix it", got.Prompt)
	require.Equal(t, "login", got.Name)
}

func TestWorktreeFollowsTheDirectory(t *testing.T) {
	s := newScreen(t, 100, 30).typing("do it").to("Directory")
	require.Contains(t, s.frame(), "on a new worktree")

	s.press("ctrl+u").typing("~/notes").press("enter")
	require.NotContains(t, s.frame(), "worktree", "~/notes is not a git repository")

	s.press("ctrl+u").typing("~/code/site").press("enter")
	require.Contains(t, s.frame(), "on a new worktree")
	s.to("Worktree").press("h")
	require.Contains(t, s.frame(), "without a worktree")

	s.press("ctrl+s")
	require.Equal(t, filepath.Join(s.home, "code", "site"), s.result().Dir)
	require.False(t, s.result().Worktree)
}

func TestWorktreeLeftOffInARepositoryUntilAsked(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.WorktreeDefault = false })
	require.Contains(t, s.frame(), "without a worktree")
	s.typing("do it").press("ctrl+s")
	require.False(t, s.result().Worktree)
}

func TestWorktreeNeverOutsideARepository(t *testing.T) {
	s := newScreen(t, 100, 30, notInRepo).typing("do it").press("ctrl+w", "ctrl+s")
	got := s.result()
	require.Equal(t, "do it", got.Prompt)
	require.False(t, got.Worktree)
}

func TestWorktreeHiddenForAHarnessThatMakesItsOwnCheckout(t *testing.T) {
	no := false
	reviewer := harness.Harness{Name: "reviewer", App: "reviewer", Start: []string{"reviewer"}, Resume: []string{"reviewer"}, Worktree: &no}
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.Harnesses = harness.Set{reviewer} })
	require.NotContains(t, s.frame(), "worktree")
	require.Empty(t, s.lineWith("Worktree"))
	s.typing("review it").press("ctrl+s")
	require.False(t, s.result().Worktree)
}

func TestFocusStaysOnTheFormWhenWorktreeGoes(t *testing.T) {
	s := newScreen(t, 100, 30).press("shift+tab", "shift+tab")
	require.Equal(t, "Worktree", s.focusedLabel())
	s.repos[s.dir] = false
	s.press("shift+tab", "shift+tab", "shift+tab", "shift+tab", "shift+tab")
	require.Equal(t, "Directory", s.focusedLabel())
	s.press("enter", "esc", "shift+tab")
	require.Equal(t, "Prompt", s.focusedLabel())
}

func TestDirectory(t *testing.T) {
	cases := []struct {
		name  string
		typed string
		want  func(s *screen) string
	}{
		{"expands ~", "~/notes", func(s *screen) string { return filepath.Join(s.home, "notes") }},
		{"takes ~ alone as home", "~", func(s *screen) string { return s.home }},
		{"takes a relative path from the starting directory", "../site", func(s *screen) string {
			return filepath.Join(s.home, "code", "site")
		}},
		{"takes an absolute path", "/", func(*screen) string { return "/" }},
		{"takes empty as the starting directory", "", func(s *screen) string { return s.dir }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, 100, 30).typing("do it").to("Directory").press("ctrl+u").typing(tc.typed)
			s.press("enter", "ctrl+s")
			require.Equal(t, tc.want(s), s.result().Dir)
		})
	}
}

func TestDirectoryPicker(t *testing.T) {
	const title = "choose a directory"

	t.Run("opens on Enter and Esc closes it on the directory it had", func(t *testing.T) {
		s := newScreen(t, 100, 30).to("Directory")
		require.NotContains(t, s.frame(), title)
		require.Contains(t, s.footer(), "⏎ browse")
		s.press("enter")
		require.Contains(t, s.frame(), title)
		s.press("left", "esc")
		require.NotContains(t, s.frame(), title)
		require.Equal(t, "Directory", s.focusedLabel())
		require.Contains(t, s.lineWith("Directory"), "~/code/app")
	})

	t.Run("typing a path on the field opens it on that path", func(t *testing.T) {
		for _, path := range []string{"/", "~/no", "./s"} {
			s := newScreen(t, 100, 30).to("Directory").typing(path)
			require.Contains(t, s.frame(), title, path)
			require.Equal(t, "▸ Directory   "+path, strings.TrimSpace(s.lineWith("▸ Directory")), path)
		}
	})

	t.Run("arrow keys pass over the field without opening it", func(t *testing.T) {
		s := newScreen(t, 100, 30).to("Directory").press("left", "right")
		require.NotContains(t, s.frame(), title)
		s.press("down")
		require.Equal(t, "Directory", s.focusedLabel())
	})

	t.Run("Enter takes the highlighted directory, and Worktree follows it", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Directory")
		s.press("enter", "left", "up", "enter")
		require.NotContains(t, s.frame(), title)
		require.Contains(t, s.lineWith("Directory"), "~/code")
		require.NotContains(t, s.frame(), "worktree", "~/code is not a git repository")
		s.press("enter", "down", "down", "enter")
		require.Contains(t, s.lineWith("Directory"), "~/code/site")
		require.Contains(t, s.frame(), "on a new worktree")
		s.press("ctrl+s")
		require.Equal(t, filepath.Join(s.home, "code", "site"), s.result().Dir)
	})

	t.Run("Left and Right step through the recents without opening it", func(t *testing.T) {
		s := newScreen(t, 100, 30, recents).typing("do it").to("Directory")
		require.Contains(t, s.footer(), "← → recent")
		s.press("right")
		require.NotContains(t, s.frame(), title)
		require.Contains(t, s.lineWith("Directory"), "~/code/agent-inbox")
		s.press("ctrl+s")
		require.Equal(t, filepath.Join(s.home, "code", "agent-inbox"), s.result().Dir)
	})

	t.Run("Enter on a recent takes it", func(t *testing.T) {
		s := newScreen(t, 100, 30, recents).typing("do it").to("Directory").press("enter", "down", "down", "enter")
		s.press("ctrl+s")
		require.Equal(t, filepath.Join(s.home, "notes"), s.result().Dir)
	})

	t.Run("Esc and Ctrl-S stay in the picker", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("h").to("Directory").press("enter", "ctrl+s")
		require.False(t, s.quit)
		s.press("esc")
		require.Contains(t, s.frame(), "New agent")
		s.press("esc")
		require.Contains(t, s.frame(), "Discard this prompt? (y/n)")
	})

	t.Run("Ctrl-C quits from the picker", func(t *testing.T) {
		s := newScreen(t, 100, 30).to("Directory").press("enter", "ctrl+c")
		require.True(t, s.quit)
	})

	t.Run("Ctrl-C asks first from the picker with a prompt to lose", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Directory").press("enter", "ctrl+c")
		require.False(t, s.quit)
		require.Contains(t, s.frame(), "Discard this prompt? (y/n)")
	})
}

func TestStartRefusesAnEmptyPrompt(t *testing.T) {
	s := newScreen(t, 100, 30).press("tab", "ctrl+s")
	require.False(t, s.quit)
	at := s.lineIndex("✗ a prompt is required")
	require.Contains(t, s.lines()[at-1], "┃", "the problem sits under the prompt")
	require.Equal(t, "Prompt", s.focusedLabel())
	_, ok := s.model.Submitted()
	require.False(t, ok)
}

func TestStartRefusesAMissingDirectory(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.Dir = "/nope/nowhere" }).typing("do it")
	s.press("ctrl+s")
	at := s.lineIndex("✗ no such directory: /nope/nowhere")
	token := s.lines()[at-1]
	require.Contains(t, token, "In /nope/nowhere,", "the problem sits under the token it is about")
	require.Equal(t, column(token, "/nope/nowhere"), column(s.lines()[at], "✗"))
	require.Equal(t, "Directory", s.focusedLabel())
	s.press("left")
	require.NotContains(t, s.frame(), "no such directory", "the next key clears it")
}

func TestEscape(t *testing.T) {
	t.Run("cancels at once when the prompt is empty", func(t *testing.T) {
		s := newScreen(t, 100, 30).press("esc")
		require.True(t, s.quit)
		_, ok := s.model.Submitted()
		require.False(t, ok)
	})

	t.Run("asks first once the prompt has text", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("h").press("esc")
		require.False(t, s.quit)
		require.Contains(t, s.frame(), "Discard this prompt? (y/n)")
		require.Contains(t, s.footer(), "y discard")
	})

	t.Run("keeps editing on n or esc", func(t *testing.T) {
		for _, key := range []string{"n", "esc", "q"} {
			s := newScreen(t, 100, 30).typing("h").press("esc", key)
			require.False(t, s.quit)
			require.Contains(t, s.frame(), "New agent")
			s.press("ctrl+s")
			require.Equal(t, "h", s.result().Prompt, "the prompt is untouched after %s", key)
		}
	})

	t.Run("discards on y", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("h").press("esc", "y")
		require.True(t, s.quit)
		_, ok := s.model.Submitted()
		require.False(t, ok)
	})
}

func TestOptionSlips(t *testing.T) {
	s := newScreen(t, 100, 30).typing("h").press("alt+s")
	require.Contains(t, s.lineWith("✗"), "ctrl-s starts it")
	s.press("alt+o")
	require.Contains(t, s.lineWith("✗"), "ctrl-o starts it")
	require.NotContains(t, s.frame(), "Discard")
	s.press("ctrl+s")
	require.Equal(t, "h", s.result().Prompt)
}

func TestRexSession(t *testing.T) {
	t.Run("starts on the current session", func(t *testing.T) {
		s := newScreen(t, 100, 30, func(s *screen) { s.opts.CurrentSession = "s2" })
		require.Contains(t, s.sentence(), "in this session")
		s.typing("do it").to("Rex").press("h")
		require.Contains(t, s.sentence(), "in session work", "it started on side projects, after work")
		s.press("l", "ctrl+s")
		require.Equal(t, "s2", s.result().Session)
	})

	t.Run("offers a new session after the others", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Rex").press("l", "l")
		require.Contains(t, s.sentence(), "in a new session")
		s.press("ctrl+s")
		require.Empty(t, s.result().Session)
	})

	t.Run("starts on a new session with no current one", func(t *testing.T) {
		s := newScreen(t, 100, 30, func(s *screen) { s.opts.Sessions, s.opts.CurrentSession = nil, "" })
		require.Contains(t, s.sentence(), "in a new session")
	})
}

func TestName(t *testing.T) {
	t.Run("shows the name it would get from the prompt", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("Fix the flaky spec in billing")
		require.Contains(t, s.sentence(), "as “Fix the flaky spec in billing”")
		s.to("Name")
		require.Contains(t, s.lineWith("▸ Name"), "Fix the flaky spec in billing")
		s.press("ctrl+s")
		require.Empty(t, s.result().Name, "the caller fills an empty name")
	})

	t.Run("takes a typed name", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Name").typing("billing ").press("ctrl+s")
		require.Equal(t, "billing", s.result().Name)
	})
}

func TestPastingImages(t *testing.T) {
	t.Run("attaches the clipboard's image on an empty paste", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.clip.image = true
		s.typing("match ").paste("")
		require.Contains(t, s.lineWith("match"), "match  Image #1 ")
		s.press("ctrl+s")
		image := filepath.Join(s.home, "images", "20261123-093000.000.png")
		require.Equal(t, "match @"+image, s.result().Prompt)
		require.FileExists(t, image)
	})

	t.Run("attaches it on Ctrl-V too", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.clip.image = true
		s.press("ctrl+v")
		require.Contains(t, s.lineWith("┃"), " Image #1 ")
	})

	t.Run("pastes the clipboard's text when that is what it holds", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.clip.text = "fix it"
		s.press("ctrl+v", "ctrl+s")
		require.Equal(t, "fix it", s.result().Prompt)
	})

	t.Run("says when the clipboard is empty", func(t *testing.T) {
		s := newScreen(t, 100, 30).press("ctrl+v")
		require.Contains(t, s.lineWith("✗"), "nothing on the clipboard")
	})

	t.Run("keeps an image out of the one-line fields", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.clip.image = true
		s.typing("do it").to("Name").paste("")
		require.Contains(t, s.lineWith("✗"), "images go in the prompt")
		s.press("ctrl+s")
		require.Empty(t, s.result().Name)
	})
}

func TestMentionsFollowTheHarness(t *testing.T) {
	cases := []struct {
		harnessSteps int
		want         func(path string) string
	}{
		{0, func(path string) string { return "see @" + strings.ReplaceAll(path, " ", `\ `) }},
		{1, func(path string) string { return "see " + path }},
		{2, func(path string) string { return "see " + path }},
	}
	for _, tc := range cases {
		s := newScreen(t, 100, 30)
		s.write("shots/a b.png", "png")
		shot := filepath.Join(s.home, "shots", "a b.png")
		s.typing("see ").paste(strings.ReplaceAll(shot, " ", `\ `) + " ")
		s.to("Runner").press("enter", "left").press(repeat("down", tc.harnessSteps)...).press("enter", "ctrl+s")
		require.Equal(t, tc.want(shot), s.result().Prompt, s.result().Harness)
	}
}

func TestDroppingFiles(t *testing.T) {
	t.Run("attaches a dropped image and keeps any other text as text", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.write("a.png", "png")
		s.typing("see ").paste(filepath.Join(s.home, "a.png") + " ").paste(" not " + s.home + "/nope.txt")
		require.Contains(t, s.lineWith("see"), "see  Image #1  not ")
		s.press("ctrl+s")
		require.Equal(t, "see @"+s.home+"/a.png not "+s.home+"/nope.txt", s.result().Prompt)
	})

	t.Run("attaches any dropped file, several at once", func(t *testing.T) {
		s := newScreen(t, 100, 30)
		s.write("notes.md", "")
		s.write("b.png", "png")
		s.paste(s.home + "/notes.md " + s.home + "/b.png")
		require.Contains(t, s.lineWith("┃"), " notes.md   Image #1 ")
		s.press("ctrl+s")
		require.Equal(t, "@"+s.home+"/notes.md @"+s.home+"/b.png", s.result().Prompt)
	})

	t.Run("types a dropped path into a one-line field", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Directory").press("ctrl+u")
		s.paste(s.home + "/notes")
		s.press("enter", "ctrl+s")
		require.Equal(t, filepath.Join(s.home, "notes"), s.result().Dir)
	})
}

func TestPastingText(t *testing.T) {
	t.Run("keeps a multi-line paste in the prompt and flattens it in a one-line field", func(t *testing.T) {
		s := newScreen(t, 100, 30).paste("one\r\ntwo\rthree").to("Name").paste("my\nname").press("ctrl+s")
		require.Equal(t, "one\ntwo\nthree", s.result().Prompt)
		require.Equal(t, "my name", s.result().Name)
	})

	t.Run("folds a long paste into a token and starts with all of it", func(t *testing.T) {
		var log []string
		for i := range 40 {
			log = append(log, "error "+string(rune('a'+i%26)))
		}
		s := newScreen(t, 100, 30).typing("why ").paste(strings.Join(log, "\n"))
		require.Contains(t, s.lineWith("why"), " Pasted text #1 +39 lines ")
		s.press("ctrl+s")
		require.Equal(t, "why "+strings.Join(log, "\n"), s.result().Prompt)
	})

	t.Run("ignores a paste on a picker", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("do it").to("Runner").paste("codex").press("ctrl+s")
		require.Equal(t, "claude", s.result().Harness)
	})
}

func TestSlashMenu(t *testing.T) {
	open := func(t *testing.T) *screen {
		t.Helper()
		return newScreen(t, 100, 30, skills)
	}

	t.Run("opens on a slash and narrows as you type", func(t *testing.T) {
		s := open(t).typing("/")
		for _, name := range []string{"/babysit", "/code-review", "/deploy", "/unslop", "/unsplit"} {
			require.NotEmpty(t, s.lineWith(name), name)
		}
		require.Contains(t, s.footer(), "pick")
		s.typing("uns")
		require.Contains(t, s.lineWith("/unsplit"), "unsplit does things")
		require.Empty(t, s.lineWith("/deploy"))
		require.NotEmpty(t, s.lineWith("[ Start ]"), "the menu leaves the sentence in view")
		s.typing("zz")
		require.Empty(t, s.lineWith("/unslop"))
	})

	t.Run("picks with Tab or Enter, leaving a space after the command", func(t *testing.T) {
		s := open(t).typing("/unsl").press("tab")
		require.Equal(t, "Prompt", s.focusedLabel())
		require.Empty(t, s.lineWith("unslop does things"))
		s.typing("the readme").press("enter").typing("/dep").press("enter", "ctrl+s")
		require.Equal(t, "/unslop the readme\n/deploy", s.result().Prompt)
	})

	t.Run("moves the pick with the arrows, wrapping around", func(t *testing.T) {
		s := open(t).typing("/").press("down")
		require.Contains(t, s.lineWith("▶ /"), "/code-review")
		s.press("up", "up")
		require.Contains(t, s.lineWith("▶ /"), "/unsplit")
		s.press("enter", "ctrl+s")
		require.Equal(t, "/unsplit", s.result().Prompt)
	})

	t.Run("closes on Esc until the query changes", func(t *testing.T) {
		s := open(t).typing("/un").press("esc")
		require.Empty(t, s.lineWith("/unslop"))
		require.NotContains(t, s.frame(), "Discard")
		s.press("tab")
		require.Equal(t, "Directory", s.focusedLabel())
		s.press("shift+tab")
		require.Empty(t, s.lineWith("/unslop"))
		s.typing("s")
		require.NotEmpty(t, s.lineWith("/unslop"))
		s.press("esc", "esc")
		require.Contains(t, s.footer(), "discard")
	})

	t.Run("offers commands for a slash word anywhere, but not mid-word", func(t *testing.T) {
		s := open(t).typing("first do").press("enter").typing("then /uns")
		require.NotEmpty(t, s.lineWith("/unsplit"))
		s.press("tab").typing("a/b")
		require.Empty(t, s.lineWith("/unsplit"))
		s.press("ctrl+u").typing("/unslop x")
		require.Empty(t, s.lineWith("unslop does things"))
		s.press("left", "left")
		require.NotEmpty(t, s.lineWith("unslop does things"))
		s.press("tab", "ctrl+s")
		require.Equal(t, "first do\n/unslop  x", s.result().Prompt, "Ctrl-U kills back to the start of the line")
	})

	t.Run("keeps the pick in view and counts the rest on the last row", func(t *testing.T) {
		s := newScreen(t, 80, 24)
		for _, n := range "abcdefghij" {
			s.write(".claude/skills/cmd-"+string(n)+"/SKILL.md", "---\ndescription: "+string(n)+"\n---\n")
		}
		s.typing("/")
		require.Contains(t, s.lineWith("/cmd-f"), "+4 more")
		require.Empty(t, s.lineWith("/cmd-g"))
		s.press(repeat("down", 7)...)
		require.Empty(t, s.lineWith("/cmd-b"))
		require.NotEmpty(t, s.lineWith("/cmd-c"))
		require.Contains(t, s.lineWith("/cmd-h"), "+2 more")
	})

	t.Run("reads the chosen harness's own commands", func(t *testing.T) {
		s := open(t)
		s.write(".codex/prompts/explain.md", "---\ndescription: Explain it\n---\n")
		s.to("Runner").press("enter", "left", "down", "enter", "shift+tab", "shift+tab").typing("/")
		require.Contains(t, s.lineWith("/explain"), "Explain it")
		require.Empty(t, s.lineWith("/unslop"))
	})

	t.Run("stays shut with no commands", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("/")
		require.Contains(t, s.footer(), "newline")
	})
}

func TestTheFrameFitsItsLayer(t *testing.T) {
	for _, size := range []struct{ width, height int }{{50, 16}, {60, 20}, {120, 40}} {
		s := newScreen(t, size.width, size.height, skills)
		s.typing(strings.Repeat("a long prompt that wraps ", 30))
		lines := s.lines()
		require.Len(t, lines, size.height)
		for _, line := range lines {
			require.LessOrEqual(t, len([]rune(line)), size.width)
		}
		require.Contains(t, s.footer(), "^S")
	}
}

func TestNoFrameBeforeTheSizeIsKnown(t *testing.T) {
	m := newagent.New(newagent.Options{Harnesses: harness.Builtins(), Dir: os.TempDir()})
	require.Empty(t, m.View().Content)
}

func TestAWrappedRowsTrailingSpaceIsNotCut(t *testing.T) {
	s := newScreen(t, 50, 16).typing("ten Xelevn twelve thirteen fourteen fifteen sixteen")
	at := s.lineIndex("┃  ten Xelevn twelve thirteen fourteen fifteen")
	require.Equal(t, "┃  sixteen", strings.TrimSpace(s.lines()[at+1]))
}

func TestNoHarnessesIsNoPanic(t *testing.T) {
	m := newagent.New(newagent.Options{Dir: os.TempDir()})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	require.Contains(t, ansi.Strip(next.View().Content), "New agent")
}

func TestStartAsksToTrustAnUntrustedRoot(t *testing.T) {
	cases := []struct {
		name      string
		keys      []string
		wantQuit  bool
		wantTrust bool
	}{
		{name: "y trusts the root and starts", keys: []string{"y"}, wantQuit: true, wantTrust: true},
		{name: "n starts without trusting", keys: []string{"n"}, wantQuit: true},
		{name: "esc goes back to the form", keys: []string{"esc"}},
		{name: "other keys wait for an answer", keys: []string{"x", "ctrl+s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, 100, 30, untrustedRoot).typing("fix it").to("Runner").press("enter", "left", "down", "down", "ctrl+s")
			require.Contains(t, s.frame(), "agy doesn't trust ~/code/app. Trust it? (y/n)")
			require.False(t, s.quit)

			s.press(tc.keys...)

			require.Equal(t, tc.wantQuit, s.quit)
			if !tc.wantQuit {
				return
			}
			got, ok := s.model.Submitted()
			require.True(t, ok)
			require.Equal(t, "agy", got.Harness)
			require.True(t, got.Worktree)
			if tc.wantTrust {
				require.Equal(t, s.dir, got.TrustRoot)
			} else {
				require.Empty(t, got.TrustRoot)
			}
		})
	}
}

func TestStartAsksNothingWhenTrustIsNotNeeded(t *testing.T) {
	cases := []struct {
		name string
		keys []string
	}{
		{name: "a harness that trusts the root", keys: []string{"tab", "tab", "ctrl+s"}},
		{name: "no worktree", keys: []string{"tab", "tab", "enter", "left", "down", "down", "enter", "tab", "tab", "tab", "tab", "h", "ctrl+s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newScreen(t, 100, 30, untrustedRoot).typing("fix it").press(tc.keys...)

			require.True(t, s.quit)
			require.Empty(t, s.result().TrustRoot)
		})
	}
}

func TestCtrlCAsksBeforeDiscardingAPrompt(t *testing.T) {
	t.Run("quits at once with nothing typed", func(t *testing.T) {
		require.True(t, newScreen(t, 100, 30).press("ctrl+c").quit)
	})

	t.Run("asks as Esc does once there is a prompt", func(t *testing.T) {
		s := newScreen(t, 100, 30).typing("a long thought").press("ctrl+c")
		require.False(t, s.quit)
		require.Contains(t, s.frame(), "Discard this prompt? (y/n)")
		s.press("n")
		require.Equal(t, "Prompt", s.focusedLabel())
	})

	t.Run("a second Ctrl-C quits", func(t *testing.T) {
		require.True(t, newScreen(t, 100, 30).typing("x").press("ctrl+c", "ctrl+c").quit)
	})
}

func TestAgainFillsTheFormInAsItWas(t *testing.T) {
	again := newagent.Result{
		Prompt: "fix it\nand test it", Harness: "codex", Name: "fixer",
		Session: "s2", Model: "gpt-6-luna", Effort: "high", Permissions: "default", Worktree: false,
	}
	s := newScreen(t, 100, 30, func(s *screen) {
		again.Dir = filepath.Join(s.home, "code", "site")
		s.opts.Again, s.opts.Problem = &again, "creating a worktree: git fetch --quiet origin: exit status 128"
	})
	require.Greater(t, s.lineIndex("exit status 128"), s.lineIndex("[ Start ]"), "the problem sits under the sentence")
	require.Equal(t, "Prompt", s.focusedLabel())
	s.press("ctrl+s")
	require.Equal(t, again, s.result())
}

func TestThePromptGrowsIntoTheRoomItHas(t *testing.T) {
	s := newScreen(t, 100, 40)
	for i := 1; i <= 14; i++ {
		s.typing("step " + strconv.Itoa(i)).press("enter")
	}
	require.NotContains(t, s.frame(), "more", "fourteen rows fit in forty")
	require.NotEmpty(t, s.lineWith("step 1"))
}

func TestWorktreeNamesItsBranch(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) { s.opts.WorktreeBranch = "agents/{name}" })
	s.typing("Fix the login redirect")
	require.Contains(t, s.sentence(), "on a new worktree agents/fix-login-redirect.")
	s.to("Worktree")
	require.Contains(t, s.lineWith("▸ Worktree"), "on branch agents/fix-login-redirect")
	s.to("Name").typing("Billing queue").to("Worktree")
	require.Contains(t, s.lineWith("▸ Worktree"), "on branch agents/billing-queue")
}

func TestALongProblemWrapsUnderTheSentence(t *testing.T) {
	problem := "creating a worktree: git fetch --quiet origin: exit status 128: fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights and the repository exists."
	s := newScreen(t, 64, 19, func(s *screen) { s.opts.Problem = problem })
	frame := s.frame()
	require.Contains(t, frame, "repository exists.", "its end, which says what went wrong, is shown")
	require.Contains(t, frame, "[ Start ]", "the fields keep their rows")
	require.Len(t, s.lines(), 19)
}
