package newagent_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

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
