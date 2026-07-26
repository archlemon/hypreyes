package main

import (
	"strings"
	"testing"
)

// stripANSI removes escape sequences so tests can assert on plain glyphs.
func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			inEsc = true
		case inEsc && r == 'm':
			inEsc = false
		case !inEsc:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func idxByName(names ...string) func(string) int {
	m := map[string]int{}
	for i, n := range names {
		m[n] = i
	}
	return func(n string) int { return m[n] }
}

func TestProfileDiagram_SideBySide(t *testing.T) {
	p := Profile{Name: "sbs", Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144, X: 0, Y: 0, Scale: 1},
		{Name: "DP-2", Resolution: "1920x1080", RefreshRate: 60, X: 2560, Y: 0, Scale: 1},
	}}
	out := stripANSI(profileDiagram(p, idxByName("DP-1", "DP-2"), diagramOptions{MaxWidth: 60, MaxHeight: 12}))

	if !strings.Contains(out, "DP-1") || !strings.Contains(out, "DP-2") {
		t.Fatalf("both monitor names should appear:\n%s", out)
	}
	if !strings.Contains(out, "╭") || !strings.Contains(out, "╯") {
		t.Fatalf("expected box-drawing borders:\n%s", out)
	}

	// DP-1 sits left of DP-2, so its name must appear at a smaller column.
	line1 := lineContaining(out, "DP-1")
	if line1 == "" {
		t.Fatal("no line contains DP-1")
	}
	if i1, i2 := strings.Index(line1, "DP-1"), strings.Index(line1, "DP-2"); i2 != -1 && i1 > i2 {
		t.Fatalf("DP-1 should render left of DP-2: %q", line1)
	}
}

func TestProfileDiagram_Stacked(t *testing.T) {
	p := Profile{Name: "stack", Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 0, Scale: 1},
		{Name: "DP-2", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 1080, Scale: 1},
	}}
	out := stripANSI(profileDiagram(p, idxByName("DP-1", "DP-2"), diagramOptions{MaxWidth: 60, MaxHeight: 16}))

	lines := strings.Split(out, "\n")
	row1, row2 := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "DP-1") && row1 == -1 {
			row1 = i
		}
		if strings.Contains(l, "DP-2") && row2 == -1 {
			row2 = i
		}
	}
	if row1 == -1 || row2 == -1 {
		t.Fatalf("both names should render:\n%s", out)
	}
	if row1 >= row2 {
		t.Fatalf("DP-1 (y=0) should render above DP-2 (y=1080):\n%s", out)
	}
}

func TestProfileDiagram_DisabledListedNotDrawn(t *testing.T) {
	p := Profile{Name: "primary", Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 0, Scale: 1},
		{Name: "DP-2", Resolution: "1920x1080", RefreshRate: 60, Disabled: true},
	}}
	out := stripANSI(profileDiagram(p, idxByName("DP-1", "DP-2"), diagramOptions{MaxWidth: 60, MaxHeight: 12}))

	if !strings.Contains(out, "DP-2 — off") {
		t.Fatalf("disabled monitor should be listed as off:\n%s", out)
	}
	// The disabled monitor must not get a drawn box, so it appears exactly once.
	if n := strings.Count(out, "DP-2"); n != 1 {
		t.Fatalf("disabled monitor should appear once, got %d:\n%s", n, out)
	}
}

func TestProfileDiagram_Mirror(t *testing.T) {
	p := Profile{Name: "mirror", Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 0, Scale: 1},
		{Name: "DP-2", Mirror: "DP-1"},
	}}
	out := stripANSI(profileDiagram(p, idxByName("DP-1", "DP-2"), diagramOptions{MaxWidth: 60, MaxHeight: 12}))
	if !strings.Contains(out, "DP-2 — mirrors DP-1") {
		t.Fatalf("mirror relationship should be spelled out:\n%s", out)
	}
}

func TestProfileDiagram_SingleMonitor(t *testing.T) {
	p := Profile{Name: "one", Monitors: []MonitorConfig{
		{Name: "eDP-1", Resolution: "2880x1800", RefreshRate: 90, X: 0, Y: 0, Scale: 2},
	}}
	out := stripANSI(profileDiagram(p, idxByName("eDP-1"), diagramOptions{MaxWidth: 40, MaxHeight: 10}))
	if !strings.Contains(out, "eDP-1") {
		t.Fatalf("expected monitor name:\n%s", out)
	}
	if strings.Contains(out, "╭") == false {
		t.Fatalf("expected a box:\n%s", out)
	}
}

func TestProfileDiagram_Empty(t *testing.T) {
	if got := profileDiagram(Profile{Name: "none"}, idxByName(), diagramOptions{}); got != "" {
		t.Fatalf("empty profile should render nothing, got %q", got)
	}
}

func TestRenderDiagram_RespectsMaxWidth(t *testing.T) {
	p := Profile{Name: "wide", Monitors: []MonitorConfig{
		{Name: "A", Resolution: "3840x2160", RefreshRate: 60, X: 0, Y: 0, Scale: 1},
		{Name: "B", Resolution: "3840x2160", RefreshRate: 60, X: 3840, Y: 0, Scale: 1},
		{Name: "C", Resolution: "3840x2160", RefreshRate: 60, X: 7680, Y: 0, Scale: 1},
	}}
	const maxW = 50
	out := stripANSI(profileDiagram(p, idxByName("A", "B", "C"), diagramOptions{MaxWidth: maxW, MaxHeight: 12}))
	for _, l := range strings.Split(out, "\n") {
		if len([]rune(l)) > maxW {
			t.Fatalf("line exceeds MaxWidth %d (%d): %q", maxW, len([]rune(l)), l)
		}
	}
}

func TestRenderDiagram_RespectsMaxHeight(t *testing.T) {
	p := Profile{Name: "tall", Monitors: []MonitorConfig{
		{Name: "A", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 0, Scale: 1},
		{Name: "B", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 1080, Scale: 1},
		{Name: "C", Resolution: "1920x1080", RefreshRate: 60, X: 0, Y: 2160, Scale: 1},
	}}
	const maxH = 12
	out := stripANSI(profileDiagram(p, idxByName("A", "B", "C"), diagramOptions{MaxWidth: 60, MaxHeight: maxH}))
	if n := len(strings.Split(out, "\n")); n > maxH {
		t.Fatalf("diagram taller than MaxHeight %d: got %d lines:\n%s", maxH, n, out)
	}
}

func TestMonitorsDiagram_LiveState(t *testing.T) {
	mons := []HyprMonitor{
		{Name: "DP-1", Width: 2560, Height: 1440, RefreshRate: 144, X: 0, Y: 0, Scale: 1},
		{Name: "HDMI-A-1", Width: 1920, Height: 1080, RefreshRate: 60, X: 2560, Y: 0, Scale: 1, MirrorOf: "none"},
	}
	out := stripANSI(monitorsDiagram(mons, diagramOptions{MaxWidth: 60, MaxHeight: 12}))
	if !strings.Contains(out, "DP-1") {
		t.Fatalf("expected DP-1 in diagram:\n%s", out)
	}
	// MirrorOf "none" must be treated as not-mirroring.
	if strings.Contains(out, "mirrors none") {
		t.Fatalf(`"none" should not be reported as a mirror target:\n%s`, out)
	}
}

func TestMonitorsDiagram_NegativePositions(t *testing.T) {
	mons := []HyprMonitor{
		{Name: "L", Width: 1920, Height: 1080, RefreshRate: 60, X: -1920, Y: 0, Scale: 1},
		{Name: "R", Width: 1920, Height: 1080, RefreshRate: 60, X: 0, Y: 0, Scale: 1},
	}
	out := stripANSI(monitorsDiagram(mons, diagramOptions{MaxWidth: 60, MaxHeight: 12}))
	if !strings.Contains(out, "L") || !strings.Contains(out, "R") {
		t.Fatalf("negative origins should still render:\n%s", out)
	}
	line := lineContaining(out, "L")
	if i, j := strings.Index(line, "L"), strings.Index(line, "R"); j != -1 && i > j {
		t.Fatalf("L (x=-1920) should render left of R (x=0): %q", line)
	}
}

func TestMonitorsDiagram_ScaleAffectsLogicalSize(t *testing.T) {
	// A 3840-wide monitor at scale 2 is logically 1920 wide, the same as its
	// unscaled neighbour, so the two boxes should come out the same width.
	mons := []HyprMonitor{
		{Name: "AA", Width: 3840, Height: 2160, RefreshRate: 60, X: 0, Y: 0, Scale: 2},
		{Name: "BB", Width: 1920, Height: 1080, RefreshRate: 60, X: 1920, Y: 0, Scale: 1},
	}
	out := stripANSI(monitorsDiagram(mons, diagramOptions{MaxWidth: 60, MaxHeight: 12}))
	top := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.Count(l, "╭") == 2 {
			top = l
			break
		}
	}
	if top == "" {
		t.Fatalf("expected a row with both box tops:\n%s", out)
	}
	// Measure in runes, not bytes — the box glyphs are multi-byte.
	runes := []rune(top)
	var corners []int
	for i, r := range runes {
		if r == '╭' || r == '╮' {
			corners = append(corners, i)
		}
	}
	if len(corners) < 3 {
		t.Fatalf("expected at least three box corners in %q", top)
	}
	w1 := corners[1] - corners[0]
	w2 := corners[len(corners)-1] - corners[1]
	if diff := w1 - w2; diff > 2 || diff < -2 {
		t.Fatalf("equal logical widths should render equal boxes: %d vs %d in %q", w1, w2, top)
	}
}

func lineContaining(s, sub string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}
