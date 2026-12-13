package newagent_test

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
)

func skills(s *screen) {
	for _, name := range []string{"unslop", "unsplit", "babysit", "code-review"} {
		s.write(".claude/skills/"+name+"/SKILL.md", "---\ndescription: "+name+" does things\n---\n")
	}
	s.write("code/app/.claude/commands/deploy.md", "---\ndescription: Ship it to production\n---\n")
}

func projects(s *screen) {
	s.mkdir("code/agent-inbox", "code/tria", "code/Notebook", "code/.cache", "code/app/src", "code/app/docs")
	s.repos[filepath.Join(s.home, "code", "agent-inbox")] = true
}

func recents(s *screen) {
	projects(s)
	s.opts.RecentDirs = []string{
		filepath.Join(s.home, "code", "agent-inbox"), filepath.Join(s.home, "gone"), filepath.Join(s.home, "notes"),
	}
}

func toDirectory(s *screen) { s.typing("fix it").to("Directory") }

func untrustedRoot(s *screen) {
	s.opts.UntrustedRoot = func(r harness.Harness, dir string) string {
		if r.Name != "agy" {
			return ""
		}
		return dir
	}
}

func usage(s *screen) {
	const week = 7 * 24 * time.Hour
	// As AgyUsage reads agy's /usage, with both groups drawn on.
	gemini := []string{"Gemini 4 Neon", "Gemini 4 Carbon", "Gemini 4 Hydrogen", "Orchestrator (Neon)"}
	thirdParty := []string{"Claude Opus 5.5", "Claude Sonnet 5.5"}
	s.opts.Usage = map[string][]harness.Window{
		"claude": {
			{Span: 5 * time.Hour, UsedPercent: 12, Resets: now.Add(4*time.Hour + 54*time.Minute)},
			{Span: week, UsedPercent: 78, Resets: now.Add(2*24*time.Hour + time.Hour)},
			{Span: week, UsedPercent: 92, Resets: now.Add(6 * 24 * time.Hour), Scope: "Fable", Models: []string{"Fable"}},
		},
		"codex": {{Span: 30 * 24 * time.Hour, UsedPercent: 6, Resets: now.Add(12 * time.Minute)}},
		"agy": {
			{Span: week, UsedPercent: 24, Resets: now.Add(6*24*time.Hour + 6*time.Hour), Scope: "Gemini", Models: gemini},
			{Span: 5 * time.Hour, UsedPercent: 7, Resets: now.Add(4*time.Hour + 55*time.Minute), Scope: "Gemini", Models: gemini},
			{Span: 5 * time.Hour, UsedPercent: 3, Resets: now.Add(2*time.Hour + 10*time.Minute), Scope: "Claude and GPT", Models: thirdParty},
			{Span: week, UsedPercent: 1, Resets: now.Add(5 * 24 * time.Hour), Scope: "Claude and GPT", Models: thirdParty},
		},
	}
}

func notInRepo(s *screen) {
	s.repos = map[string]bool{}
}

func longNames(s *screen) {
	s.dir = filepath.Join(s.home, "src", "github.com", "jordanbyron", "agent-inbox-with-a-long-name")
	s.mkdir("src/github.com/jordanbyron/agent-inbox-with-a-long-name")
	s.repos[s.dir] = true
	s.opts.Dir = s.dir
}

func failedStart(s *screen) {
	s.opts.Again = &newagent.Result{
		Prompt: "fix the flaky login spec in the billing worker", Harness: "claude", Dir: s.dir,
		Session: "s1", Model: "opus", Effort: "high", Permissions: "default", Worktree: true,
	}
	s.opts.Problem = "starting the agent: making the worktree: git worktree add -b fix-flaky-login-spec-billing: " +
		"exit status 128: fatal: a branch named fix-flaky-login-spec-billing already exists"
}

var frames = []struct {
	name      string
	configure func(s *screen)
	drive     func(s *screen)
}{
	{name: "empty"},
	{name: "filled", drive: func(s *screen) {
		s.clip.image = true
		s.typing("fix the login redirect loop that sends people back to the sign-in page after their session expires, see ")
		s.press("ctrl+v")
		s.to("Runner").press("enter", "down", "down", "right", "down", "down", "down", "down", "enter")
		s.to("Rex").press("l", "tab", "l")
	}},
	{name: "refused", drive: func(s *screen) { s.press("ctrl+s") }},
	{name: "dir_refused", configure: func(s *screen) { s.opts.Dir = filepath.Join(s.home, "code", "gone") }, drive: func(s *screen) {
		s.typing("fix it").press("ctrl+s")
	}},
	{name: "failed_start", configure: failedStart},
	{name: "long_names", configure: longNames, drive: func(s *screen) {
		s.typing("fix it").to("Name").typing("rework the billing worker's retry queue so it backs off")
	}},
	{name: "start_button", drive: func(s *screen) { s.typing("fix it").press("shift+tab") }},
	{name: "slash_menu", configure: skills, drive: func(s *screen) { s.typing("/un") }},
	{name: "long_prompt", drive: func(s *screen) {
		for i := 1; i <= 14; i++ {
			s.typing("step " + strconv.Itoa(i) + ": " + strings.Repeat("and then some more words ", 2))
			s.press("enter")
		}
		s.typing("done")
	}},
	{name: "not_a_repo", configure: notInRepo},
	{name: "usage", configure: usage, drive: func(s *screen) { s.typing("fix it") }},
	{name: "usage_codex", configure: usage, drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "left", "down") }},
	{name: "usage_agy", configure: usage, drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "left", "down", "down") }},
	{name: "usage_opus", configure: usage, drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "down", "down", "enter") }},
	{name: "usage_none", configure: usage, drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "left", "up", "enter") }},
	{name: "runner", drive: func(s *screen) { s.typing("fix it").to("Runner") }},
	{name: "runner_changed", drive: func(s *screen) {
		s.typing("fix it").to("Runner").press("enter", "right", "down", "down", "down", "enter", "tab")
	}},
	{name: "runner_drawer", drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "down", "down") }},
	{name: "runner_codex", drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "left", "down") }},
	{name: "runner_cursor", drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "left", "up", "enter") }},
	{name: "named", configure: named, drive: func(s *screen) { s.typing("fix the flaky login spec").to("Runner") }},
	{name: "named_drawer", configure: named, drive: func(s *screen) { s.typing("fix it").to("Runner").press("enter", "down") }},
	{name: "dir_find", configure: pickedBefore, drive: func(s *screen) { toDirectory(s); s.typing("si") }},
	{name: "runner_find", configure: named, drive: func(s *screen) { s.typing("fix it").to("Runner").typing("op hi") }},
	{name: "trust_root", configure: untrustedRoot, drive: func(s *screen) {
		s.typing("fix it").to("Runner").press("enter", "left", "down", "down", "enter", "ctrl+s")
	}},
	{name: "dir_browse", configure: projects, drive: func(s *screen) {
		toDirectory(s)
		s.press("enter", "left")
	}},
	{name: "dir_closed", configure: projects, drive: toDirectory},
	{name: "dir_recents", configure: recents, drive: func(s *screen) {
		toDirectory(s)
		s.press("enter")
	}},
	{name: "dir_filter", configure: projects, drive: func(s *screen) {
		toDirectory(s)
		s.press("ctrl+u").typing("~/code/t")
	}},
	{name: "dir_missing", configure: projects, drive: func(s *screen) {
		toDirectory(s)
		s.press("ctrl+u").typing("~/code/nope/deeper")
	}},
}

func TestGoldenFrames(t *testing.T) {
	sizes := []struct{ width, height int }{{100, 30}, {60, 20}, {50, 16}}
	for _, frame := range frames {
		for _, size := range sizes {
			name := frame.name + "_" + strconv.Itoa(size.width) + "x" + strconv.Itoa(size.height)
			t.Run(name, func(t *testing.T) {
				var configure []func(*screen)
				if frame.configure != nil {
					configure = append(configure, frame.configure)
				}
				s := newScreen(t, size.width, size.height, configure...)
				if frame.drive != nil {
					frame.drive(s)
				}
				golden.Require(t, name, s.frame())
			})
		}
	}
}

func TestUsageOutOfRange(t *testing.T) {
	s := newScreen(t, 100, 30, func(s *screen) {
		s.opts.Usage = map[string][]harness.Window{"claude": {
			{Span: 5 * time.Hour, UsedPercent: 1500},
			{Span: 7 * 24 * time.Hour, UsedPercent: -5},
		}}
	})
	require.Contains(t, s.frame(), "1500%")
	require.Contains(t, s.frame(), "-5%")
}
