package newagent_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
)

func usedBefore(s *screen) {
	s.opts.Runners = []newagent.Runner{
		{Harness: "codex", Model: "gpt-6-luna", Effort: "high"},
		{Harness: "gone", Model: "x"},
		{Harness: "claude", Model: "not-a-model", Effort: "high"},
		{Harness: "claude", Model: "default", Effort: "default"},
		{Harness: "claude", Model: "opus", Effort: "max"},
	}
}

func TestLeftAndRightStepThroughTheRunnersUsedBefore(t *testing.T) {
	s := newScreen(t, 100, 30, usedBefore).typing("do it").to("Runner")
	require.Contains(t, s.footer(), "← → recent")
	require.Contains(t, s.lineWith("▸ Runner"), "✳ default · default   ◎ gpt-6-luna · high   ✳ opus · max", "the drawer lists them")

	s.press("right")
	require.Contains(t, s.sentence(), "start ◎ codex gpt-6-luna · high effort as")
	s.press("right")
	require.Contains(t, s.sentence(), "start ✳ claude opus · max effort as", "one it can't offer is passed over, and the start isn't repeated")
	s.press("right")
	require.Contains(t, s.sentence(), "start ✳ claude default model · default effort as", "it wraps to where it started")
	s.press("left", "left")
	require.Equal(t, "Runner", s.focusedLabel(), "stepping never opens the drawer")

	s.press("ctrl+s")
	require.Equal(t, newagent.Result{
		Prompt: "do it", Harness: "codex", Dir: s.dir, Session: "s1",
		Model: "gpt-6-luna", Effort: "high", Permissions: "default", Worktree: true,
	}, s.result())
}

func TestTheRunnerDrawer(t *testing.T) {
	open := func(t *testing.T) *screen {
		t.Helper()
		return newScreen(t, 100, 30).typing("do it").to("Runner").press("enter")
	}

	t.Run("opens on the model, the part changed most after the directory", func(t *testing.T) {
		s := open(t).press("down", "ctrl+s")
		require.Equal(t, "fable", s.result().Model)
	})

	t.Run("moves between the parts and changes the one it is on", func(t *testing.T) {
		s := open(t).press("right", "up", "left", "up", "right", "right", "down")
		require.Contains(t, s.sentence(), "✳ claude haiku · default effort", "Right stops at the last part")
		s.press("ctrl+s")
		require.Equal(t, "haiku", s.result().Model)
		require.Equal(t, "default", s.result().Effort, "max, then down wraps to default")
	})

	t.Run("changing harness keeps only what the new one offers", func(t *testing.T) {
		s := open(t).press("down", "down", "right", "down", "down", "down", "left", "left", "down", "ctrl+s")
		require.Equal(t, "codex", s.result().Harness)
		require.Equal(t, "default", s.result().Model, "opus is not a Codex model")
		require.Equal(t, "high", s.result().Effort, "Codex offers high too")
	})

	t.Run("a harness with no effort loses its column", func(t *testing.T) {
		s := open(t).press("left", "up")
		require.Contains(t, s.sentence(), "start ◆ cursor as", "cursor offers one model and no effort")
		require.NotContains(t, s.lineWith("▸ Runner"), "effort")
		s.press("right")
		require.Contains(t, s.lineWith("▸ Runner"), "harness", "with nothing else to choose it stays on the harness")
	})

	cases := []struct {
		key  string
		want string
	}{
		{"enter", "Runner"},
		{"esc", "Runner"},
		{"tab", "Name"},
		{"shift+tab", "Directory"},
	}
	for _, tc := range cases {
		t.Run(tc.key+" closes it", func(t *testing.T) {
			s := open(t)
			require.NotEmpty(t, s.lineWith("sonnet"))
			s.press(tc.key)
			require.Empty(t, s.lineWith("sonnet"))
			require.False(t, s.quit)
			require.Equal(t, tc.want, s.focusedLabel())
		})
	}

	t.Run("Ctrl-S starts from it", func(t *testing.T) {
		s := open(t).press("down", "ctrl+s")
		require.True(t, s.quit)
		require.Equal(t, "fable", s.result().Model)
	})
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func (s *screen) drawnBold(text string) bool {
	s.t.Helper()
	raw := s.model.View().Content
	at := strings.Index(raw, text)
	require.GreaterOrEqual(s.t, at, 0, "no %q drawn", text)
	codes := sgr.FindAllStringSubmatch(raw[:at], -1)
	require.NotEmpty(s.t, codes)
	last := codes[len(codes)-1][1]
	return last == "1" || strings.HasPrefix(last, "1;")
}

func TestTheRunnerLightsOnlyThePartsChanged(t *testing.T) {
	s := newScreen(t, 100, 30).typing("do it")
	require.False(t, s.drawnBold("default model"))
	require.False(t, s.drawnBold("default effort"))

	s.to("Runner").press("enter", "right", "down", "down", "down", "enter", "tab")
	require.Contains(t, s.sentence(), "✳ claude default model · high effort")
	require.False(t, s.drawnBold("default model"), "the model is still the default")
	require.True(t, s.drawnBold("high effort"))
}

// named knows what claude starts on: opus, which last ran as opus 5.5, at
// medium effort; in ~/code/site its settings say sonnet. Codex's effort
// can't be told.
func named(s *screen) {
	s.opts.ModelIDs = map[string]map[string]string{"claude": {"opus": "claude-opus-5-5", "fable": "claude-fable-5-2"}}
	site := filepath.Join(s.home, "code", "site")
	s.opts.Defaults = func(r harness.Harness, dir string) harness.Default {
		switch {
		case r.Name == "claude" && dir == site:
			return harness.Default{Model: "sonnet", Effort: "high"}
		case r.Name == "claude":
			return harness.Default{Model: "opus", Effort: "medium"}
		case r.Name == "codex":
			return harness.Default{Model: "gpt-6-luna"}
		}
		return harness.Default{}
	}
}

func TestTheRunnerNamesWhatTheDefaultsStandFor(t *testing.T) {
	s := newScreen(t, 100, 30, named).typing("do it")
	require.Contains(t, s.sentence(), "start ✳ claude opus 5.5 · medium effort as")
	require.False(t, s.drawnBold("opus 5.5"), "a default is dim")

	s.to("Runner").press("enter")
	require.NotEmpty(t, s.lineWith("default (opus 5.5)"))
	require.NotEmpty(t, s.lineWith("fable 5.2"), "a pick by name shows its version too")
	require.NotEmpty(t, s.lineWith("default (medium)"))
	s.press("down", "enter", "tab")
	require.Contains(t, s.sentence(), "start ✳ claude fable 5.2 · medium effort as")
	require.True(t, s.drawnBold("fable 5.2"))
	require.False(t, s.drawnBold("medium effort"))

	s.press("ctrl+s")
	require.Equal(t, "fable", s.result().Model, "the form still passes the alias")
	require.Equal(t, "default", s.result().Effort)
}

func TestAPartThatCantBeToldKeepsItsWord(t *testing.T) {
	s := newScreen(t, 100, 30, named).typing("do it").to("Runner").press("enter", "left", "down", "enter")
	require.Contains(t, s.sentence(), "start ◎ codex gpt-6-luna · default effort as")
	s.press("enter", "down")
	require.NotEmpty(t, s.lineWith("default (gpt-6-luna)"))
	require.Empty(t, s.lineWith("default ("+"medium"), "codex's effort is not claude's")
}

func TestAHarnessWithoutChoicesStillNamesItsDefaults(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) {
		s.opts.Defaults = func(r harness.Harness, _ string) harness.Default {
			if r.Name == "cursor" {
				return harness.Default{Model: "gemini-4-neon", Effort: "high"}
			}
			return harness.Default{}
		}
	}).typing("do it").to("Runner").press("enter", "left", "up", "enter", "tab")
	require.Contains(t, s.sentence(), "start ◆ cursor gemini-4-neon · high effort as")
	require.False(t, s.drawnBold("gemini-4-neon"), "the default model is dim")
	require.False(t, s.drawnBold("high effort"), "the default effort is dim")
}

func TestTheDefaultsFollowTheDirectory(t *testing.T) {
	s := newScreen(t, 100, 30, named).typing("do it").to("Directory")
	s.press("ctrl+u").typing("~/code/site").press("enter")
	require.Contains(t, s.sentence(), "start ✳ claude sonnet · high effort as", "an alias never started stays bare")
}

func TestTheDefaultAndTheModelItNamesAreOneStop(t *testing.T) {
	s := newScreen(t, 100, 30, named, func(s *screen) {
		s.opts.Runners = []newagent.Runner{
			{Harness: "claude", Model: "opus", Effort: "medium"},
			{Harness: "claude", Model: "fable", Effort: "high"},
		}
	}).typing("do it").to("Runner")
	row := s.lineWith("▸ Runner")
	require.Equal(t, 1, strings.Count(row, "✳ opus 5.5 · medium"), row)
	require.Contains(t, row, "✳ fable 5.2 · high")

	s.press("right")
	require.Contains(t, s.sentence(), "✳ claude fable 5.2 · high effort")
	s.press("right")
	require.Contains(t, s.sentence(), "✳ claude opus 5.5 · medium effort", "two stops, not three")
}

func TestANarrowSentenceKeepsTheVersion(t *testing.T) {
	s := newScreen(t, 50, 16, named).typing("fix the flaky login spec in the billing worker")
	require.Contains(t, s.sentence(), "opus 5.5 · medium effort")
	require.Less(t, s.lineIndex("[ Start ]")-s.lineIndex("In ~/code/app"), 4)
}

func (s *screen) underlined(text string) bool {
	s.t.Helper()
	styled := regexp.MustCompile(`\x1b\[([0-9;]*)m` + regexp.QuoteMeta(text))
	for _, m := range styled.FindAllStringSubmatch(s.model.View().Content, -1) {
		if slices.Contains(strings.Split(m[1], ";"), "4") {
			return true
		}
	}
	return false
}
