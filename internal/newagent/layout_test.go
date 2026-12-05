package newagent_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTheSentenceShortensOnANarrowLayer(t *testing.T) {
	wide := newScreen(t, 100, 30).typing("fix the flaky login spec")
	require.Equal(t,
		"In ~/code/app, start ✳ claude default model · default effort as “Fix the flaky login spec” "+
			"in this session, with default permissions, on a new worktree fix-flaky-login-spec. [ Start ] ^S",
		wide.sentence())

	for _, size := range []struct{ width, height int }{{64, 19}, {50, 16}} {
		s := newScreen(t, size.width, size.height).typing("fix the flaky login spec in the billing worker")
		require.Contains(t, s.sentence(), "here,", "this session is here")
		require.GreaterOrEqual(t, strings.Count(s.frame(), "┃"), 3, "the prompt keeps its rows")
		require.NotContains(t, s.sentence(), "permissions", "default permissions fold away")
		require.Contains(t, s.sentence(), "on a new worktree. [ Start ]", "the branch is left to the drawer")
		require.Contains(t, s.sentence(), "default model · default effort", "the token stays whole")
		require.Less(t, s.lineIndex("[ Start ]")-s.lineIndex("In ~/code/app"), 4, "four rows at most")
		s.to("Permissions")
		require.Contains(t, s.sentence(), "with default permissions", "until they have focus")
	}
}

func TestLongNamesAreCutAtABoundary(t *testing.T) {
	s := newScreen(t, 100, 30, longNames).typing("rework the billing worker's retry queue so it backs off")
	require.Contains(t, s.sentence(), "In …/agent-inbox-with-a-long-name,", "a path keeps its last segment")
	require.Contains(t, s.sentence(), "as “Rework the billing…”", "a name ends on a whole word")

	s = newScreen(t, 50, 16, longNames).typing("fix it")
	require.Contains(t, s.sentence(), "In …/agent-inbox-with-a-long-name,")
	s.to("Directory")
	require.Contains(t, s.lineWith("▸ Directory"), "…/agent-inbox-with-a-long-name")
}

func TestTheFormKeepsAColumnOnAWideLayer(t *testing.T) {
	s := newScreen(t, 160, 45).typing("fix it")
	left, right := 160, 0
	for _, line := range s.lines() {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			start := len([]rune(line)) - len([]rune(strings.TrimLeft(line, " ")))
			left = min(left, start)
			right = max(right, len([]rune(strings.TrimRight(line, " "))))
		}
	}
	require.LessOrEqual(t, right-left, 88)
	require.InDelta(t, 160-right, left, 2, "centered")
	require.Equal(t, 1, s.lineIndex("New agent"), "a row from the top, the layer being sized to the form")
}

func TestThePromptIsSizedToItsText(t *testing.T) {
	s := newScreen(t, 100, 30)
	require.Equal(t, 3, strings.Count(s.frame(), "┃"), "an empty prompt keeps its placeholder's rows")
	s.typing("one")
	require.Equal(t, 3, strings.Count(s.frame(), "┃"))
	for _, line := range []string{"two", "three", "four", "five"} {
		s.press("enter").typing(line)
	}
	require.Equal(t, 5, strings.Count(s.frame(), "┃"), "it grows a row a line")
	require.Equal(t, s.lineIndex("┃  five")+2, s.lineIndex("In ~/code/app"), "the sentence follows it")
}

func TestThePickerOpensUnderItsField(t *testing.T) {
	s := newScreen(t, 100, 30, projects).typing("fix it").to("Directory").press("enter")
	require.Contains(t, s.lineWith("New agent"), "choose a directory")
	require.NotEmpty(t, s.lineWith("fix it"), "the prompt stays")
	require.Less(t, s.lineIndex("In ~/code/app"), s.lineIndex("▸ Directory"))
	require.Contains(t, s.lineWith("▸ Directory"), "~/code/app/")
	require.Equal(t, s.lineIndex("▸ Directory")+1, s.lineIndex("▶ ."), "the rows follow the path")
	require.Equal(t, filepath.Join(s.home, "code", "app"), s.dir)
}
