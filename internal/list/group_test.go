package list_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/golden"
	"github.com/jordanbyron/agent-inbox/internal/list"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func piles(t *testing.T) snapshot.Snapshot {
	t.Helper()
	var snap snapshot.Snapshot
	_, err := state.ReadSnapshotFile("../snapshot/testdata/piles.json", &snap)
	require.NoError(t, err)
	return snap
}

// groupRows is two repositories and two harnesses across the sections, a
// worktree's agent among them, and one agent at work in Active.
func groupRows() map[triage.Section][]snapshot.Row {
	row := func(key, label, dir, harness string, status triage.Status) snapshot.Row {
		return snapshot.Row{Key: key, Label: label, Dir: dir, Harness: harness, Status: status, RexBlock: "b-" + key, Began: unixtime.At(now)}
	}
	tree := row("w2", "cache the feed", "/home/dev/code/web/.worktrees/cache", "claude", triage.StatusIdle)
	tree.Repo = "/home/dev/code/web"
	return map[triage.Section][]snapshot.Row{
		triage.SectionNeedsYou: {row("a0", "which region", "/home/dev/code/api", "claude", triage.StatusBlocked)},
		triage.SectionActive: {
			row("w1", "fix the login", "/home/dev/code/web", "codex", triage.StatusDone),
			row("a1", "rate limits", "/home/dev/code/api", "claude", triage.StatusDone),
			tree,
			row("a2", "migrate the queue", "/home/dev/code/api", "", triage.StatusWorking),
		},
		triage.SectionSettled: {row("w0", "old spike", "/home/dev/code/web", "claude", triage.StatusDone)},
	}
}

func groupScreen(t *testing.T, c list.Config) *screen {
	t.Helper()
	return openScreen(t, snapshot.New("v1", groupRows(), snapshot.SortDefault), 100, 40, c)
}

func TestGoldenGroupedByRepo(t *testing.T) {
	for _, size := range [][2]int{{100, 60}, {40, 50}} {
		s := newScreen(t, piles(t), size[0], size[1]).press("b", "r")
		golden.Require(t, "by_repo_"+sizeName(size), s.frame())
	}
}

func TestGoldenGroupMenu(t *testing.T) {
	golden.Require(t, "group_menu_100x30", newScreen(t, fixture(t), 100, 30).press("b").frame())
}

func TestGoldenOnlyOneRepo(t *testing.T) {
	s := newScreen(t, piles(t), 100, 60).press("f")
	golden.Require(t, "only_repo_100x60", s.frame())
}

func TestGroupBy(t *testing.T) {
	cases := []struct {
		name     string
		keys     []string
		sections []string
	}{
		{"next steps at first, with the agent at work under Working", nil, []string{"NEEDS YOU", "NO PR", "WORKING", "SETTLED"}},
		{"r groups by repository, a worktree under its checkout's name", []string{"b", "r"}, []string{"NEEDS YOU", "api", "web", "SETTLED"}},
		{"h groups by harness, claude where none is named", []string{"b", "h"}, []string{"NEEDS YOU", "claude", "codex", "SETTLED"}},
		{"n leaves Active whole", []string{"b", "n"}, []string{"NEEDS YOU", "ACTIVE", "SETTLED"}},
		{"s goes back to next steps", []string{"b", "r", "b", "s"}, []string{"NEEDS YOU", "NO PR", "WORKING", "SETTLED"}},
		{"Esc leaves the grouping alone", []string{"b", "r", "b", "esc"}, []string{"NEEDS YOU", "api", "web", "SETTLED"}},
		{"a key the menu doesn't offer leaves it up", []string{"b", "x"}, []string{"NEEDS YOU", "NO PR", "WORKING", "SETTLED"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := groupScreen(t, list.Config{}).press(tc.keys...)
			require.Equal(t, tc.sections, s.sections())
		})
	}
}

func TestGroupByStartsFromTheConfig(t *testing.T) {
	s := groupScreen(t, list.Config{GroupBy: list.GroupByRepo})
	require.Equal(t, []string{"NEEDS YOU", "api", "web", "SETTLED"}, s.sections())
}

func TestAGroupFoldsAndTabWalksIt(t *testing.T) {
	s := groupScreen(t, list.Config{}).press("b", "r")

	require.Contains(t, s.press("tab").selectedLine(), "migrate the queue", "Tab steps to the first group, where an agent at work stays with its repository")
	require.Contains(t, s.press("j").selectedLine(), "rate limits")
	require.Contains(t, s.press("tab").selectedLine(), "fix the login")
	require.Contains(t, s.press("z", "c").selectedLine(), "… 2 web", "a group folds like any section")
}

func TestOnlyOneRepository(t *testing.T) {
	t.Run("f keeps the cursor's repository in every section, and f again brings the rest back", func(t *testing.T) {
		s := groupScreen(t, list.Config{}).press("tab", "j")
		require.Contains(t, s.selectedLine(), "fix the login")

		frame := s.press("f").frame()
		require.Equal(t, []string{"NO PR", "SETTLED"}, s.sections())
		require.NotContains(t, frame, "which region")
		require.Contains(t, frame, "cache the feed", "a worktree's agent counts as its checkout's")
		require.Contains(t, s.footer(), "only web")

		require.Equal(t, []string{"NEEDS YOU", "NO PR", "WORKING", "SETTLED"}, s.press("f").sections())
	})

	t.Run("Esc brings the rest back, and only then closes a modal", func(t *testing.T) {
		s := groupScreen(t, list.Config{Modal: true}).press("f")
		require.Contains(t, s.footer(), "only api")

		s.press("esc")
		require.Nil(t, s.last, "the first Esc only widens the list")
		require.NotContains(t, s.footer(), "only")
	})

	t.Run("it narrows what the filter kept", func(t *testing.T) {
		s := groupScreen(t, list.Config{}).press("f", "/").typing("zzz").press("enter")
		require.Contains(t, s.frame(), "Nothing in api matches “zzz”.")
	})

	t.Run("it holds across a regrouping", func(t *testing.T) {
		s := groupScreen(t, list.Config{}).press("f", "b", "r")
		require.Equal(t, []string{"NEEDS YOU", "api"}, s.sections())
	})
}

func TestTwoRepositoriesOfOneNameStayApart(t *testing.T) {
	row := func(key, label, dir string) snapshot.Row {
		return snapshot.Row{Key: key, Label: label, Dir: dir, Status: triage.StatusDone, RexBlock: "b-" + key, Began: unixtime.At(now)}
	}
	snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{triage.SectionActive: {
		row("p", "personal site", "/home/dev/personal/web"),
		row("w", "work site", "/home/dev/work/web"),
	}}, snapshot.SortDefault)

	s := newScreen(t, snap, 100, 30).press("b", "r")
	require.Equal(t, []string{"web", "web"}, s.sections())

	frame := s.press("f").frame()
	require.Contains(t, frame, "personal site")
	require.NotContains(t, frame, "work site", "f keeps the one checkout, not every directory of its name")
	require.Contains(t, s.footer(), "only web")
}

func TestAFoldOfAHarnessIsNotOneOfARepositoryOfItsName(t *testing.T) {
	snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{triage.SectionActive: {
		{Key: "c", Label: "tidy the prompts", Dir: "/home/dev/code/claude", Harness: "claude", Status: triage.StatusDone, RexBlock: "b1", Began: unixtime.At(now)},
	}}, snapshot.SortDefault)

	s := newScreen(t, snap, 100, 30).press("b", "h", "z", "c")
	require.Contains(t, s.selectedLine(), "… 1 claude")

	require.Contains(t, s.press("b", "r").frame(), "tidy the prompts", "the repository's group starts open")
}

func TestALongGroupNameLeavesTheCountItsPlace(t *testing.T) {
	snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{triage.SectionActive: {
		{Key: "a", Label: "reconcile", Dir: "/home/dev/code/customer-billing-reconciliation-api", Status: triage.StatusDone, RexBlock: "b1", Began: unixtime.At(now)},
	}}, snapshot.SortDefault)

	frame := newScreen(t, snap, 40, 30).press("b", "r").frame()
	require.Contains(t, frame, " ▎ customer-billing-reconciliation-… 1  \n")
}

func TestAChildElsewhereStillSaysWhere(t *testing.T) {
	snap := snapshot.New("v1", map[triage.Section][]snapshot.Row{triage.SectionActive: {
		{Key: "root", Label: "ship payouts", Dir: "/home/dev/code/payments-api", Status: triage.StatusDone, RexBlock: "b1", Began: unixtime.At(now)},
		{Key: "kid", Label: "update the storefront", Dir: "/home/dev/code/shop-web", Parent: "root", Status: triage.StatusDone, RexBlock: "b2", Began: unixtime.At(now)},
	}}, snapshot.SortDefault)

	s := newScreen(t, snap, 100, 30).press("b", "r")
	require.Equal(t, []string{"payments-api"}, s.sections())
	require.NotContains(t, s.selectedLine(), "payments-api", "the root's project is its group's title")
	require.Contains(t, s.press("j").selectedLine(), "shop-web")
}

func TestEscInAnOpenFilterSaysItClearsOnlyTheFilter(t *testing.T) {
	s := groupScreen(t, list.Config{}).press("f", "/").typing("zzz")
	require.Contains(t, s.frame(), "Esc clears the filter.")

	s.press("esc")
	require.Contains(t, s.footer(), "only api", "and so it does")
}
