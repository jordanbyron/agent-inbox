package list

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"github.com/jordanbyron/agent-inbox/internal/theme"

	"charm.land/lipgloss/v2"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

var sectionStyles = map[triage.Section]lipgloss.Style{
	sectionTab:             theme.Blue,
	triage.SectionPinned:   theme.Cyan,
	triage.SectionNeedsYou: theme.Red,
	triage.SectionActive:   theme.Yellow,
	triage.SectionWorking:  theme.Yellow,
	triage.SectionSnoozed:  theme.Purple,
	triage.SectionSettled:  theme.Faint,

	// A pile takes the hue its rows' badges already use where there is one.
	pileSection(triage.PileResolved): theme.Purple,
	pileSection(triage.PileReady):    theme.Green,
	pileSection(triage.PileAsking):   theme.Red,
	pileSection(triage.PileFix):      theme.Orange,
	pileSection(triage.PileDraft):    theme.Cyan,
	pileSection(triage.PileNoPR):     theme.Blue,
	pileSection(triage.PileInReview): theme.Faint,
}

var sectionTitles = map[triage.Section]string{
	sectionTab:             "THIS TAB",
	triage.SectionPinned:   "PINNED",
	triage.SectionNeedsYou: "NEEDS YOU",
	triage.SectionActive:   "ACTIVE",
	triage.SectionWorking:  "WORKING",
	triage.SectionSnoozed:  "SNOOZED",
	triage.SectionSettled:  "SETTLED",

	pileSection(triage.PileResolved): "MERGED OR CLOSED",
	pileSection(triage.PileReady):    "READY TO MERGE",
	pileSection(triage.PileAsking):   "BLOCKED OR FAILED",
	pileSection(triage.PileFix):      "PR TO FIX",
	pileSection(triage.PileDraft):    "DRAFT PR",
	pileSection(triage.PileNoPR):     "NO PR",
	pileSection(triage.PileInReview): "IN REVIEW",
}

var pileNext = map[triage.Section]string{
	pileSection(triage.PileResolved): "close the tab",
	pileSection(triage.PileReady):    "merge it",
	pileSection(triage.PileAsking):   "answer it or start it again",
	pileSection(triage.PileFix):      "send it back",
	pileSection(triage.PileDraft):    "read it and mark it ready",
	pileSection(triage.PileNoPR):     "look over the work",
	pileSection(triage.PileInReview): "waiting on reviewers or checks",
}

// A group is named for its rows' own repository or harness, so its title
// is that name as it is written, in the hue the rows show a project in.
func sectionTitle(section triage.Section) string {
	if name, ok := groupName(section); ok {
		return cmp.Or(name, "no directory")
	}
	return sectionTitles[section]
}

func sectionStyle(section triage.Section) lipgloss.Style {
	if _, ok := groupName(section); ok {
		return theme.Cyan
	}
	return sectionStyles[section]
}

var prStateStyles = map[state.PRState]lipgloss.Style{
	state.PRStateOpen:   theme.Green,
	state.PRStateDraft:  theme.Faint,
	state.PRStateMerged: theme.Purple,
	state.PRStateClosed: theme.Red,
}

func prHealthNote(h triage.Health) (string, bool) {
	switch h {
	case triage.HealthFailing:
		return theme.Red.Render("✗ checks"), true
	case triage.HealthChangesRequested:
		return theme.Red.Render("changes requested"), true
	case triage.HealthConflicting:
		// A conflict dims: it waits on a rebase, not on you.
		return theme.Faint.Render("conflicts"), true
	default:
		return "", false
	}
}

// healthGlyph is a pull request's health in one column, for a narrow row:
// what blocks it, else whether it is ready.
func healthGlyph(pr state.PullRequest) string {
	switch {
	case pr.Health == triage.HealthFailing:
		return theme.Red.Render("✗")
	case pr.Health == triage.HealthChangesRequested:
		return theme.Red.Render("±")
	case pr.Health == triage.HealthConflicting:
		return theme.Faint.Render("≠")
	case pr.Ready:
		return theme.Green.Render("✓")
	default:
		return ""
	}
}

func prName(pr state.PullRequest) string {
	if pr.Number == 0 {
		return strings.TrimPrefix(strings.TrimPrefix(pr.URL, "https://"), "www.")
	}
	return "#" + strconv.Itoa(pr.Number)
}

func prRepo(pr state.PullRequest) string {
	rest, ok := strings.CutPrefix(pr.URL, "https://github.com/")
	if !ok {
		return ""
	}
	owner, rest, _ := strings.Cut(rest, "/")
	repo, _, _ := strings.Cut(rest, "/")
	return owner + "/" + repo
}

func prBadge(pr state.PullRequest, name string, quiet bool) string {
	hue, named := prStateStyles[pr.State]
	if quiet || !named {
		hue = theme.Faint
	}
	badge := hue.Underline(true).Hyperlink(pr.URL).Render(name)
	if !named {
		return badge
	}
	badge += hue.Render(" " + strings.ToLower(string(pr.State)))
	if !quiet {
		if note, ok := prHealthNote(pr.Health); ok {
			badge += theme.Dim(" · ") + note
		} else if pr.Ready {
			badge += theme.Dim(" · ") + theme.Green.Render("✓ ready")
		}
		if pr.UnresolvedThreads > 0 {
			word := "threads"
			if pr.UnresolvedThreads == 1 {
				word = "thread"
			}
			badge += theme.Dim(" · ") + theme.Yellow.Render(strconv.Itoa(pr.UnresolvedThreads)+" "+word)
		}
	}
	return badge
}

// The ages at which a wait on the human warms, then runs hot, then burns.
// Under five minutes is a glance away; half an hour is a meeting; two hours
// is an agent forgotten.
const (
	warmAfter = 5 * time.Minute
	hotAfter  = 30 * time.Minute
	burnAfter = 2 * time.Hour
)

// heat is the warm, hot and burning shades of a wait, for a dark
// background and a light one: the dark theme's pale yellow and orange
// wash out on white, so a light one gets deeper shades of each.
var heat = map[bool][3]lipgloss.Style{
	true:  {theme.Yellow, theme.Orange, theme.Red.Bold(true)},
	false: {lipgloss.NewStyle().Foreground(lipgloss.Color("136")), lipgloss.NewStyle().Foreground(lipgloss.Color("166")), lipgloss.NewStyle().Foreground(lipgloss.Color("160")).Bold(true)},
}

// waitAge draws how long a row has waited on the human, dim while fresh
// and hotter as it ages. The oldest is bold too, so it still stands out
// with no color.
func waitAge(d time.Duration, dark bool) string {
	text := age(d)
	shades := heat[dark]
	switch {
	case d >= burnAfter:
		return shades[2].Render(text)
	case d >= hotAfter:
		return shades[1].Render(text)
	case d >= warmAfter:
		return shades[0].Render(text)
	default:
		return theme.Dim(text)
	}
}

// waitsOnYou reports whether a row's age is time the human has kept it
// waiting: it asks, failed or finished for review. A working agent's age
// is its own business.
func waitsOnYou(row snapshot.Row, section triage.Section) bool {
	switch {
	case row.Closed || section == triage.SectionSnoozed || section == triage.SectionSettled:
		return false
	case row.PRWoke || row.Status == triage.StatusBlocked || row.Status == triage.StatusError:
		return true
	default:
		return section == triage.SectionNeedsYou && row.Status == triage.StatusDone
	}
}

func age(d time.Duration) string {
	s := int(d / time.Second)
	switch {
	case s <= 0:
		return "0s"
	case s < 60:
		return strconv.Itoa(s) + "s"
	case s < 3600:
		return strconv.Itoa(s/60) + "m"
	case s < 86400:
		return strconv.Itoa(s/3600) + "h"
	default:
		return strconv.Itoa(s/86400) + "d"
	}
}
