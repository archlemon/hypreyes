package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ── ASCII monitor layout diagram ─────────────────────────────────────────────
//
// Renders a to-scale, top-down picture of where each monitor sits in the
// virtual desktop. This is the difference between "Stacked ↑" being an opaque
// label and being something you can see before you commit to it.

type diagRect struct {
	name       string
	x, y, w, h int
	colorIdx   int
	disabled   bool
	mirrorOf   string
	label      string // secondary line, e.g. "2560x1440"
}

// diagramOptions tunes the rendered size. Zero values fall back to defaults.
type diagramOptions struct {
	MaxWidth  int // terminal cells available for the whole diagram
	MaxHeight int // terminal rows available
}

const (
	defaultDiagWidth  = 64
	defaultDiagHeight = 16
	minBoxWidth       = 6
	minBoxHeight      = 3
)

// profileDiagram renders a Profile as an ASCII layout picture. colorOf maps a
// monitor name to its palette index so colours stay consistent with the lists.
func profileDiagram(p Profile, colorOf func(string) int, opts diagramOptions) string {
	rects := make([]diagRect, 0, len(p.Monitors))
	for _, mc := range p.Monitors {
		w, h := monitorLogicalSize(mc)
		if w == 0 || h == 0 {
			w, h = 1920, 1080 // fall back so the monitor still appears
		}
		rects = append(rects, diagRect{
			name:     mc.Name,
			x:        mc.X,
			y:        mc.Y,
			w:        w,
			h:        h,
			colorIdx: colorOf(mc.Name),
			disabled: mc.Disabled,
			mirrorOf: mc.Mirror,
			label:    mc.Resolution,
		})
	}
	return renderDiagram(rects, opts)
}

// monitorsDiagram renders live monitor state as a layout picture.
func monitorsDiagram(mons []HyprMonitor, opts diagramOptions) string {
	rects := make([]diagRect, 0, len(mons))
	for i, m := range mons {
		w, h := scaledWidth(m), scaledHeight(m)
		if w == 0 || h == 0 {
			w, h = 1920, 1080
		}
		mirror := m.MirrorOf
		if mirror == "none" {
			mirror = ""
		}
		rects = append(rects, diagRect{
			name:     m.Name,
			x:        m.X,
			y:        m.Y,
			w:        w,
			h:        h,
			colorIdx: i,
			disabled: m.Disabled,
			mirrorOf: mirror,
			label:    fmt.Sprintf("%dx%d", m.Width, m.Height),
		})
	}
	return renderDiagram(rects, opts)
}

// renderDiagram paints the rects onto a character grid, scaled to fit.
// Disabled and mirrored monitors are listed beneath rather than drawn, since
// they occupy no space in the virtual desktop.
func renderDiagram(rects []diagRect, opts diagramOptions) string {
	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = defaultDiagWidth
	}
	maxH := opts.MaxHeight
	if maxH <= 0 {
		maxH = defaultDiagHeight
	}
	if maxW < minBoxWidth*2 {
		maxW = minBoxWidth * 2
	}
	if maxH < minBoxHeight*2 {
		maxH = minBoxHeight * 2
	}

	var active, inactive []diagRect
	for _, r := range rects {
		if r.disabled || r.mirrorOf != "" {
			inactive = append(inactive, r)
		} else {
			active = append(active, r)
		}
	}

	var out strings.Builder

	if len(active) > 0 {
		out.WriteString(paintGrid(active, maxW, maxH))
	}

	for _, r := range inactive {
		st := lipgloss.NewStyle().Foreground(colSubtle)
		note := "off"
		if r.mirrorOf != "" {
			note = "mirrors " + r.mirrorOf
		}
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString(st.Render(fmt.Sprintf("  ▫ %s — %s", r.name, note)))
	}

	return out.String()
}

// paintGrid does the actual rasterisation of active monitor rects.
func paintGrid(rects []diagRect, maxW, maxH int) string {
	// Virtual desktop bounds.
	minX, minY := rects[0].x, rects[0].y
	maxX, maxY := rects[0].x+rects[0].w, rects[0].y+rects[0].h
	for _, r := range rects[1:] {
		if r.x < minX {
			minX = r.x
		}
		if r.y < minY {
			minY = r.y
		}
		if r.x+r.w > maxX {
			maxX = r.x + r.w
		}
		if r.y+r.h > maxY {
			maxY = r.y + r.h
		}
	}
	spanX, spanY := maxX-minX, maxY-minY
	if spanX <= 0 || spanY <= 0 {
		return ""
	}

	// Terminal cells are roughly twice as tall as wide; the 2.0 factor keeps
	// a 16:9 monitor looking like a 16:9 monitor rather than a tall sliver.
	const cellAspect = 2.0
	scaleX := float64(maxW) / float64(spanX)
	scaleY := float64(maxH) / float64(spanY)
	// Use the tighter of the two so nothing overflows, then correct for aspect.
	s := scaleX
	if scaleY*cellAspect < s {
		s = scaleY * cellAspect
	}

	cols := int(float64(spanX)*s) + 1
	rows := int(float64(spanY)*s/cellAspect) + 1
	if cols > maxW {
		cols = maxW
	}
	if rows > maxH {
		rows = maxH
	}
	if cols < minBoxWidth || rows < minBoxHeight {
		cols, rows = maxW, maxH
	}

	// Each cell holds a rune plus the index of the rect that owns it (-1 = empty).
	type cell struct {
		r   rune
		own int
	}
	grid := make([][]cell, rows)
	for i := range grid {
		grid[i] = make([]cell, cols)
		for j := range grid[i] {
			grid[i][j] = cell{r: ' ', own: -1}
		}
	}

	project := func(vx, vy int) (int, int) {
		cx := int(float64(vx-minX) * float64(cols-1) / float64(spanX))
		cy := int(float64(vy-minY) * float64(rows-1) / float64(spanY))
		return clampInt(cx, 0, cols-1), clampInt(cy, 0, rows-1)
	}

	for idx, r := range rects {
		x0, y0 := project(r.x, r.y)
		x1, y1 := project(r.x+r.w, r.y+r.h)

		// Two monitors that touch in the virtual desktop project onto the same
		// column, which would draw one merged box. Pull the far edges in by a
		// cell so each monitor keeps its own visible border.
		if x1 > x0+minBoxWidth-1 {
			x1--
		}
		if y1 > y0+minBoxHeight-1 {
			y1--
		}

		// Guarantee a visible box even for tiny/degenerate monitors.
		if x1-x0 < minBoxWidth-1 {
			x1 = clampInt(x0+minBoxWidth-1, 0, cols-1)
			x0 = clampInt(x1-minBoxWidth+1, 0, cols-1)
		}
		if y1-y0 < minBoxHeight-1 {
			y1 = clampInt(y0+minBoxHeight-1, 0, rows-1)
			y0 = clampInt(y1-minBoxHeight+1, 0, rows-1)
		}

		drawBox(x0, y0, x1, y1, func(gx, gy int, ch rune) {
			grid[gy][gx] = cell{r: ch, own: idx}
		})

		// Centre the monitor name inside the box if it fits.
		inner := x1 - x0 - 1
		if inner > 0 && y1-y0 >= 2 {
			name := r.name
			if len(name) > inner {
				name = name[:inner]
			}
			ty := (y0 + y1) / 2
			tx := x0 + 1 + (inner-len(name))/2
			for i, ch := range name {
				if tx+i < x1 {
					grid[ty][tx+i] = cell{r: ch, own: idx}
				}
			}
			// Resolution on the line below, when there is room.
			if ty+1 < y1 && len(r.label) <= inner {
				lx := x0 + 1 + (inner-len(r.label))/2
				for i, ch := range r.label {
					if lx+i < x1 {
						grid[ty+1][lx+i] = cell{r: ch, own: idx}
					}
				}
			}
		}
	}

	// Emit, colouring runs of same-owner cells together to limit ANSI churn.
	var b strings.Builder
	for y := 0; y < rows; y++ {
		var line strings.Builder
		runOwner := -2
		var run strings.Builder
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if runOwner >= 0 {
				st := lipgloss.NewStyle().Foreground(monitorColor(rects[runOwner].colorIdx))
				line.WriteString(st.Render(run.String()))
			} else {
				line.WriteString(run.String())
			}
			run.Reset()
		}
		for x := 0; x < cols; x++ {
			c := grid[y][x]
			if c.own != runOwner {
				flush()
				runOwner = c.own
			}
			run.WriteRune(c.r)
		}
		flush()
		b.WriteString(strings.TrimRight(line.String(), " "))
		if y < rows-1 {
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// drawBox emits the border runes for a rectangle via the set callback.
// Overlapping monitors simply overwrite; the overlap warning covers that case.
func drawBox(x0, y0, x1, y1 int, set func(x, y int, ch rune)) {
	for x := x0; x <= x1; x++ {
		set(x, y0, '─')
		set(x, y1, '─')
	}
	for y := y0; y <= y1; y++ {
		set(x0, y, '│')
		set(x1, y, '│')
	}
	set(x0, y0, '╭')
	set(x1, y0, '╮')
	set(x0, y1, '╰')
	set(x1, y1, '╯')
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
