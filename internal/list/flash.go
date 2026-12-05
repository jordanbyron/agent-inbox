package list

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/theme"
	"github.com/jordanbyron/agent-inbox/internal/triage"
)

// A row that changes state lights up and fades over fadeFor, in
// fadeSteps shades, so a glance shows what just happened. The spinner's
// tick redraws the list several times a second already, so the fade
// needs no clock of its own.
const (
	fadeFor   = 3 * time.Second
	fadeSteps = 4
)

// rgb is a color the fade blends.
type rgb struct{ r, g, b int }

// background is the terminal's default background and whether it is dark.
type background struct {
	color rgb
	dark  bool
}

// darkBackground stands in until the terminal says, or when it never
// does, since most terminals that run agents are dark.
var darkBackground = background{color: rgb{0x1e, 0x21, 0x27}, dark: true}

func backgroundFrom(msg tea.BackgroundColorMsg) background {
	if msg.Color == nil {
		return darkBackground
	}
	r, g, b, _ := msg.RGBA()
	return background{color: rgb{int(r >> 8), int(g >> 8), int(b >> 8)}, dark: msg.IsDark()}
}

// The fade blends a hue into the terminal's own background, so it reads as
// a tint on a light theme as on a dark one. Bubble Tea brings the blend
// down to 256 colors, or drops it under NO_COLOR, where the gutter bar
// alone marks the row.
var (
	fadeRed   = rgb{0xe0, 0x6c, 0x75}
	fadeGreen = rgb{0x98, 0xc3, 0x79}
	fadeBlue  = rgb{0x61, 0xaf, 0xef}
	fadeMix   = [fadeSteps]float64{0.42, 0.28, 0.17, 0.08}
)

func (c rgb) mix(with rgb, f float64) rgb {
	blend := func(a, b int) int { return a + int(float64(b-a)*f) }
	return rgb{blend(c.r, with.r), blend(c.g, with.g), blend(c.b, with.b)}
}

// signature is what a row's change of state is a change of: where it is
// listed, its status, and a pull request waking it. Working and waiting
// on its own shells is not a change worth a flash.
func signature(section triage.Section, row snapshot.Row) string {
	return string(section) + "|" + string(row.Status) + "|" + strconv.FormatBool(row.PRWoke)
}

// noteChanges marks the rows whose state differs from the last snapshot's,
// and rows that are new. The first snapshot only sets what was seen, so
// nothing flashes as the list opens.
func (m *Model) noteChanges(snap snapshot.Snapshot) {
	now := m.now()
	seen := map[string]string{}
	for _, sec := range snap.Sections {
		for _, row := range sec.Rows {
			sig := signature(sec.Name, row)
			seen[row.Key] = sig
			if was, ok := m.seen[row.Key]; m.seen != nil && (!ok || was != sig) {
				m.changedAt[row.Key] = now
			}
		}
	}
	for key, at := range m.changedAt {
		if now.Sub(at) >= fadeFor {
			delete(m.changedAt, key)
		}
	}
	m.seen = seen
}

// flash tints a row's lines while it fades, in the hue of where it went.
func (m Model) flash(row snapshot.Row, section triage.Section, lines []string) []string {
	at, ok := m.changedAt[row.Key]
	since := m.now().Sub(at)
	if !ok || since < 0 || since >= fadeFor {
		return lines
	}
	step := int(since * fadeSteps / fadeFor)
	hue, bar := fadeBlue, theme.Blue
	switch {
	case section == triage.SectionNeedsYou || row.Status == triage.StatusBlocked || row.Status == triage.StatusError:
		hue, bar = fadeRed, theme.Red
	case row.Status == triage.StatusDone:
		hue, bar = fadeGreen, theme.Green
	}
	on := m.tintFor(hue, step)
	out := make([]string, len(lines))
	for i, line := range lines {
		// The gutter's blank column carries a bar for the first half of
		// the fade, which is all a terminal without color shows.
		if step < fadeSteps/2 {
			line = bar.Render("▎") + strings.TrimPrefix(line, " ")
		}
		out[i] = tint(theme.Pad(line, m.width), on)
	}
	return out
}

// fade256 are 256-color stand-ins for each hue's tint, on a dark
// background and a light one, then the greys the fade steps down through.
// Left to Bubble Tea, a blend comes down to its nearest grey and the hue
// is lost.
var fade256 = map[bool]map[rgb][fadeSteps]int{
	true:  {fadeRed: {52, 52, 236, 235}, fadeGreen: {22, 22, 236, 235}, fadeBlue: {17, 17, 236, 235}},
	false: {fadeRed: {224, 224, 255, 255}, fadeGreen: {194, 194, 255, 255}, fadeBlue: {189, 189, 255, 255}},
}

// tintFor is the SGR that lays the fade's step under a row: a blend into
// the terminal's background where it takes any color, a fixed 256-color
// shade where it takes those, and nothing with fewer, where the gutter bar
// marks the row alone.
func (m Model) tintFor(hue rgb, step int) string {
	switch m.profile {
	case colorprofile.TrueColor:
		bg := m.background.color.mix(hue, fadeMix[step])
		return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", bg.r, bg.g, bg.b)
	case colorprofile.ANSI256:
		return fmt.Sprintf("\x1b[48;5;%dm", fade256[m.background.dark][hue][step])
	default:
		return ""
	}
}

var reset = regexp.MustCompile(`\x1b\[0?m`)

// tint lays the background on sets under a styled line, setting it again
// after each reset inside it.
func tint(line, on string) string {
	if on == "" {
		return line
	}
	return on + reset.ReplaceAllStringFunc(line, func(r string) string { return r + on }) + "\x1b[m"
}
