package newagent

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// The form takes its accent from the harness chosen, so switching harness
// recolors the screen.
type identity struct {
	glyph       string
	dark, light string
}

var identities = map[string]identity{
	"claude-code": {glyph: "✳", dark: "#E07B5A", light: "#B4502C"},
	"codex":       {glyph: "◎", dark: "#7AA2F7", light: "#2F5DC0"},
	"antigravity": {glyph: "▲", dark: "#C59AF0", light: "#7A3FC0"},
	"cursor":      {glyph: "◆", dark: "#6FCFB5", light: "#1C7F66"},
}

var houseIdentity = identity{glyph: "●", dark: "#56B6C2", light: "#1F7D8A"}

func identityOf(app string) identity {
	if id, ok := identities[app]; ok {
		return id
	}
	return houseIdentity
}

func (id identity) color(dark bool) color.Color {
	return lipgloss.LightDark(dark)(lipgloss.Color(id.light), lipgloss.Color(id.dark))
}

type palette struct {
	accent color.Color
	chipBg color.Color
	start  color.Color
	text   color.Color
	quiet  color.Color
	rule   color.Color
}

func paletteFor(id identity, dark bool) palette {
	ld := lipgloss.LightDark(dark)
	return palette{
		accent: id.color(dark),
		chipBg: ld(lipgloss.Color("#E8EAEE"), lipgloss.Color("#2A2E35")),
		start:  ld(lipgloss.Color("#2E7D4F"), lipgloss.Color("#8CC79A")),
		quiet:  ld(lipgloss.Color("#5A5F69"), lipgloss.Color("#AEB3BC")),
	}
}
