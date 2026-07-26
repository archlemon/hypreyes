package main

import "github.com/charmbracelet/lipgloss"

// ── palette ──────────────────────────────────────────────────────────────────
//
// Adaptive colours so the TUI stays legible on light and dark terminals.
// Everything else in the app derives from these; change them here only.

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5A3DF5", Dark: "#B4A0FF"}
	colSubtle = lipgloss.AdaptiveColor{Light: "#7A7A8C", Dark: "#6C6C82"}
	colText   = lipgloss.AdaptiveColor{Light: "#1A1A22", Dark: "#E4E4EF"}
	colOK     = lipgloss.AdaptiveColor{Light: "#118844", Dark: "#4FD68A"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#A05A00", Dark: "#F0B341"}
	colErr    = lipgloss.AdaptiveColor{Light: "#C0244A", Dark: "#FF6B8A"}
	colBorder = lipgloss.AdaptiveColor{Light: "#C8C8D4", Dark: "#3A3A48"}
)

// monitorPalette colours each monitor consistently across the diagram, the
// monitor list and the layout preview, so the eye can match them up.
var monitorPalette = []lipgloss.AdaptiveColor{
	{Light: "#2563EB", Dark: "#7AA2F7"}, // blue
	{Light: "#059669", Dark: "#5FD7A7"}, // green
	{Light: "#C2410C", Dark: "#FF9E64"}, // orange
	{Light: "#7C3AED", Dark: "#BB9AF7"}, // violet
	{Light: "#0891B2", Dark: "#2AC3DE"}, // cyan
	{Light: "#BE123C", Dark: "#F7768E"}, // rose
}

// monitorColor returns a stable colour for the i-th monitor.
func monitorColor(i int) lipgloss.AdaptiveColor {
	if i < 0 {
		i = 0
	}
	return monitorPalette[i%len(monitorPalette)]
}

// ── styles ───────────────────────────────────────────────────────────────────

var (
	styleApp = lipgloss.NewStyle().Padding(0, 1)

	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(colAccent).
			Padding(0, 1)

	styleSubtitle = lipgloss.NewStyle().Foreground(colSubtle).Padding(0, 1)

	styleHeader = lipgloss.NewStyle().Bold(true).Foreground(colAccent)

	styleNormal = lipgloss.NewStyle().Foreground(colText)

	styleDim = lipgloss.NewStyle().Foreground(colSubtle)

	// styleSelected is applied to the *content* of a row; the cursor glyph and
	// left bar are rendered separately so selection reads clearly even on
	// terminals with weak reverse-video support.
	styleSelected = lipgloss.NewStyle().Bold(true).Foreground(colAccent)

	styleCursor = lipgloss.NewStyle().Bold(true).Foreground(colAccent)

	styleErr    = lipgloss.NewStyle().Bold(true).Foreground(colErr)
	styleWarn   = lipgloss.NewStyle().Foreground(colWarn)
	styleStatus = lipgloss.NewStyle().Bold(true).Foreground(colOK)

	styleBadge = lipgloss.NewStyle().
			Foreground(colSubtle).
			Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(colBorder).
			PaddingLeft(1)

	stylePanel = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colBorder).
			Padding(0, 1)

	styleKeyCap = lipgloss.NewStyle().Foreground(colAccent).Bold(true)

	styleButton = lipgloss.NewStyle().
			Padding(0, 3).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colBorder).
			Foreground(colSubtle)

	styleButtonSel = lipgloss.NewStyle().
			Padding(0, 3).
			Bold(true).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colAccent).
			Foreground(colAccent)

	styleButtonDanger = lipgloss.NewStyle().
				Padding(0, 3).
				Bold(true).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colErr).
				Foreground(colErr)
)

// cursorPrefix renders the leading gutter for a list row.
func cursorPrefix(selected bool) string {
	if selected {
		return styleCursor.Render("▸ ")
	}
	return "  "
}

// renderRow draws one list row with a selection gutter.
func renderRow(selected bool, content string) string {
	if selected {
		return cursorPrefix(true) + styleSelected.Render(content)
	}
	return cursorPrefix(false) + styleNormal.Render(content)
}
