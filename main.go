package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"gopkg.in/yaml.v3"
)

// ── types ────────────────────────────────────────────────────────────────────

type HyprMonitor struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	RefreshRate float64  `json:"refreshRate"`
	X           int      `json:"x"`
	Y           int      `json:"y"`
	Scale       float64  `json:"scale"`
	Transform   int      `json:"transform"`
	Disabled    bool     `json:"disabled"`
	MirrorOf    string   `json:"mirrorOf"`
	AvailModes  []string `json:"availableModes"`
}

type MonitorConfig struct {
	Name        string  `yaml:"name"`
	Resolution  string  `yaml:"resolution"`
	RefreshRate float64 `yaml:"refresh_rate"`
	X           int     `yaml:"x"`
	Y           int     `yaml:"y"`
	Scale       float64 `yaml:"scale"`
	Transform   int     `yaml:"transform"`
	Disabled    bool    `yaml:"disabled"`
	Mirror      string  `yaml:"mirror,omitempty"`
}

type Profile struct {
	Name     string          `yaml:"name"`
	Monitors []MonitorConfig `yaml:"monitors"`
}

type Config struct {
	Profiles []Profile `yaml:"profiles"`
}

// ── hyprctl helpers ──────────────────────────────────────────────────────────

// getAllMonitors uses 'monitors all' so mirrored/disabled monitors are always included.
func getAllMonitors() ([]HyprMonitor, error) {
	out, err := exec.Command("hyprctl", "monitors", "all", "-j").Output()
	if err != nil {
		return nil, err
	}
	var monitors []HyprMonitor
	if err := json.Unmarshal(out, &monitors); err != nil {
		return nil, err
	}
	return monitors, nil
}

func applyProfile(p Profile) error {
	// Step 1: clear mirrors best-effort one at a time (must precede mode/position calls).
	for _, m := range p.Monitors {
		if m.Mirror == "" && !m.Disabled {
			clear := fmt.Sprintf(`hl.monitor({output=%q, mirror=""})`, m.Name)
			exec.Command("hyprctl", "eval", clear).CombinedOutput() //nolint:errcheck
		}
	}

	// Step 2: apply all monitors in a single eval call so Hyprland sees the
	// complete layout atomically and doesn't fire overlap warnings mid-apply.
	var stmts []string
	for _, m := range p.Monitors {
		stmts = append(stmts, buildLuaMonitorCall(m))
	}
	out, err := exec.Command("hyprctl", "eval", strings.Join(stmts, "; ")).CombinedOutput()
	if err != nil {
		return fmt.Errorf("apply: %w: %s", err, out)
	}
	result := strings.TrimSpace(string(out))
	if result != "ok" && !strings.HasPrefix(result, "ok") {
		return fmt.Errorf("apply: %s", result)
	}
	return nil
}

func buildLuaMonitorCall(m MonitorConfig) string {
	if m.Disabled {
		return fmt.Sprintf(`hl.monitor({output=%q, disabled=true})`, m.Name)
	}
	if m.Mirror != "" {
		return fmt.Sprintf(`hl.monitor({output=%q, mirror=%q})`, m.Name, m.Mirror)
	}
	res := m.Resolution
	if res == "" {
		res = "preferred"
	}
	scale := m.Scale
	if scale == 0 {
		scale = 1.0
	}
	mode := fmt.Sprintf("%s@%.2f", res, m.RefreshRate)
	pos := fmt.Sprintf("%dx%d", m.X, m.Y)
	return fmt.Sprintf(`hl.monitor({output=%q, mode=%q, position=%q, scale=%.6g, transform=%d, disabled=false})`,
		m.Name, mode, pos, scale, m.Transform)
}

// ── config file ──────────────────────────────────────────────────────────────

func configPath() string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".config", "hypreyes", "profiles.yaml"),
		filepath.Join(home, "hypreyes-profiles.yaml"),
		"hypreyes-profiles.yaml",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return candidates[0]
}

func ensureConfigDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0755)
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{}, nil
		}
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func saveConfig(path string, cfg *Config) error {
	if err := ensureConfigDir(path); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func monitorsToProfile(name string, monitors []HyprMonitor) Profile {
	p := Profile{Name: name}
	for _, m := range monitors {
		res := fmt.Sprintf("%dx%d", m.Width, m.Height)
		p.Monitors = append(p.Monitors, MonitorConfig{
			Name:        m.Name,
			Resolution:  res,
			RefreshRate: m.RefreshRate,
			X:           m.X,
			Y:           m.Y,
			Scale:       m.Scale,
			Transform:   m.Transform,
			Disabled:    m.Disabled,
		})
	}
	return p
}

// ── quick layouts ────────────────────────────────────────────────────────────

type QuickLayout struct {
	Name    string
	Key     string // CLI-safe identifier: lowercase, no symbols
	Desc    string
	Profile Profile
}

// layoutKey derives a shell-friendly key from a display name.
// Arrows become directions, colons/spaces become hyphens, non-alphanum stripped.
func layoutKey(name string) string {
	r := strings.NewReplacer(
		"→", "right",
		"←", "left",
		"↑", "up",
		"↓", "down",
		":", "",
		" ", "-",
	)
	s := r.Replace(name)
	var b strings.Builder
	prev := '-'
	for _, c := range strings.ToLower(s) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			if c == '-' && prev == '-' {
				continue // collapse repeated hyphens
			}
			b.WriteRune(c)
			prev = c
		}
	}
	return strings.Trim(b.String(), "-")
}

func generateQuickLayouts(monitors []HyprMonitor) []QuickLayout {
	n := len(monitors)
	if n == 0 {
		return nil
	}

	// Sort monitors by current X position for consistent ordering
	sorted := make([]HyprMonitor, n)
	copy(sorted, monitors)
	// bubble sort by X (small n, fine)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if sorted[j].X < sorted[i].X {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}

	var layouts []QuickLayout

	ql := func(name, desc string, profile Profile) QuickLayout {
		return QuickLayout{Name: name, Key: layoutKey(name), Desc: desc, Profile: profile}
	}

	if n == 1 {
		layouts = append(layouts, ql("Single", "Monitor at origin",
			makeProfile("Single", []monitorPlacement{{m: sorted[0], x: 0, y: 0}})))
		return layouts
	}

	if n == 2 {
		a, b := sorted[0], sorted[1]

		// side-by-side: center monitors vertically within the taller one's height
		maxH := scaledHeight(a)
		if scaledHeight(b) > maxH {
			maxH = scaledHeight(b)
		}
		aYcenter := (maxH - scaledHeight(a)) / 2
		bYcenter := (maxH - scaledHeight(b)) / 2

		layouts = append(layouts, ql("Side-by-Side →", fmt.Sprintf("%s | %s", a.Name, b.Name),
			makeProfile("Side-by-Side →", []monitorPlacement{
				{m: a, x: 0, y: aYcenter},
				{m: b, x: scaledWidth(a), y: bYcenter},
			})))

		layouts = append(layouts, ql("Side-by-Side ←", fmt.Sprintf("%s | %s", b.Name, a.Name),
			makeProfile("Side-by-Side ←", []monitorPlacement{
				{m: b, x: 0, y: bYcenter},
				{m: a, x: scaledWidth(b), y: aYcenter},
			})))

		// stacked: center monitors horizontally within the wider one's width
		maxW := scaledWidth(a)
		if scaledWidth(b) > maxW {
			maxW = scaledWidth(b)
		}
		aXcenter := (maxW - scaledWidth(a)) / 2
		bXcenter := (maxW - scaledWidth(b)) / 2

		layouts = append(layouts, ql("Stacked ↓", fmt.Sprintf("%s above %s", a.Name, b.Name),
			makeProfile("Stacked ↓", []monitorPlacement{
				{m: a, x: aXcenter, y: 0},
				{m: b, x: bXcenter, y: scaledHeight(a)},
			})))

		layouts = append(layouts, ql("Stacked ↑", fmt.Sprintf("%s above %s", b.Name, a.Name),
			makeProfile("Stacked ↑", []monitorPlacement{
				{m: b, x: bXcenter, y: 0},
				{m: a, x: aXcenter, y: scaledHeight(b)},
			})))

		layouts = append(layouts, ql(
			fmt.Sprintf("Primary: %s", a.Name),
			fmt.Sprintf("%s active, %s disabled", a.Name, b.Name),
			makeProfile(fmt.Sprintf("Primary: %s", a.Name), []monitorPlacement{
				{m: a, x: 0, y: 0},
				{m: b, x: 0, y: 0, disabled: true},
			})))

		layouts = append(layouts, ql(
			fmt.Sprintf("Primary: %s", b.Name),
			fmt.Sprintf("%s active, %s disabled", b.Name, a.Name),
			makeProfile(fmt.Sprintf("Primary: %s", b.Name), []monitorPlacement{
				{m: b, x: 0, y: 0},
				{m: a, x: 0, y: 0, disabled: true},
			})))

		layouts = append(layouts, ql(
			fmt.Sprintf("Mirror: %s → %s", a.Name, b.Name),
			fmt.Sprintf("%s mirrors %s", b.Name, a.Name),
			makeProfile(fmt.Sprintf("Mirror: %s → %s", a.Name, b.Name), []monitorPlacement{
				{m: a, x: 0, y: 0},
				{m: b, mirror: a.Name},
			})))

		layouts = append(layouts, ql(
			fmt.Sprintf("Mirror: %s → %s", b.Name, a.Name),
			fmt.Sprintf("%s mirrors %s", a.Name, b.Name),
			makeProfile(fmt.Sprintf("Mirror: %s → %s", b.Name, a.Name), []monitorPlacement{
				{m: b, x: 0, y: 0},
				{m: a, mirror: b.Name},
			})))

		return layouts
	}

	// 3+ monitors

	// find max height for row centering, max width for column centering
	maxRowH := 0
	maxColW := 0
	for _, m := range sorted {
		if scaledHeight(m) > maxRowH {
			maxRowH = scaledHeight(m)
		}
		if scaledWidth(m) > maxColW {
			maxColW = scaledWidth(m)
		}
	}

	// Row: all side-by-side left→right, centered vertically
	placements := make([]monitorPlacement, n)
	x := 0
	for i, m := range sorted {
		placements[i] = monitorPlacement{m: m, x: x, y: (maxRowH - scaledHeight(m)) / 2}
		x += scaledWidth(m)
	}
	layouts = append(layouts, ql("Row →", "All monitors side-by-side", makeProfile("Row →", placements)))

	// Row reversed, centered vertically
	placements = make([]monitorPlacement, n)
	x = 0
	for i := n - 1; i >= 0; i-- {
		placements[i] = monitorPlacement{m: sorted[i], x: x, y: (maxRowH - scaledHeight(sorted[i])) / 2}
		x += scaledWidth(sorted[i])
	}
	layouts = append(layouts, ql("Row ←", "All monitors side-by-side (reversed)", makeProfile("Row ←", placements)))

	// Column: all stacked top→bottom, centered horizontally
	placements = make([]monitorPlacement, n)
	y := 0
	for i, m := range sorted {
		placements[i] = monitorPlacement{m: m, x: (maxColW - scaledWidth(m)) / 2, y: y}
		y += scaledHeight(m)
	}
	layouts = append(layouts, ql("Column ↓", "All monitors stacked vertically", makeProfile("Column ↓", placements)))

	// Grid: √n cols, rows fill down
	cols := gridCols(n)
	placements = make([]monitorPlacement, n)
	rowHeights := make([]int, (n+cols-1)/cols)
	colWidths := make([]int, cols)
	for i, m := range sorted {
		row, col := i/cols, i%cols
		if scaledHeight(m) > rowHeights[row] {
			rowHeights[row] = scaledHeight(m)
		}
		if scaledWidth(m) > colWidths[col] {
			colWidths[col] = scaledWidth(m)
		}
	}
	rowOffsets := make([]int, len(rowHeights))
	colOffsets := make([]int, cols)
	for i := 1; i < len(rowHeights); i++ {
		rowOffsets[i] = rowOffsets[i-1] + rowHeights[i-1]
	}
	for i := 1; i < cols; i++ {
		colOffsets[i] = colOffsets[i-1] + colWidths[i-1]
	}
	for i, m := range sorted {
		row, col := i/cols, i%cols
		placements[i] = monitorPlacement{m: m, x: colOffsets[col], y: rowOffsets[row]}
	}
	gridName := fmt.Sprintf("Grid (%dx%d)", cols, (n+cols-1)/cols)
	layouts = append(layouts, ql(gridName, "Monitors arranged in a grid",
		makeProfile(fmt.Sprintf("Grid %dx%d", cols, (n+cols-1)/cols), placements)))

	// Primary only options for each monitor
	for _, primary := range sorted {
		name := fmt.Sprintf("Primary: %s", primary.Name)
		var pl []monitorPlacement
		pl = append(pl, monitorPlacement{m: primary, x: 0, y: 0})
		for _, other := range sorted {
			if other.Name != primary.Name {
				pl = append(pl, monitorPlacement{m: other, x: 0, y: 0, disabled: true})
			}
		}
		layouts = append(layouts, ql(name, fmt.Sprintf("Only %s active", primary.Name), makeProfile(name, pl)))
	}

	return layouts
}

// scalePresets are common Hyprland fractional scales, ascending.
var scalePresets = []float64{1.0, 1.2, 1.25, 1.333333, 1.5, 1.6, 1.666667, 1.75, 2.0, 2.4, 3.0}

// stepScale returns the next preset above (dir > 0) or below (dir < 0) the
// current scale. Clamps at the ends of the preset list.
func stepScale(current float64, dir int) float64 {
	const eps = 0.01
	if dir > 0 {
		for _, p := range scalePresets {
			if p > current+eps {
				return p
			}
		}
		return scalePresets[len(scalePresets)-1]
	}
	for i := len(scalePresets) - 1; i >= 0; i-- {
		if scalePresets[i] < current-eps {
			return scalePresets[i]
		}
	}
	return scalePresets[0]
}

// parseModeString parses "WxH@RR.RRHz" (Hz suffix optional).
func parseModeString(mode string) (w, h int, rr float64, ok bool) {
	mode = strings.TrimSuffix(strings.TrimSpace(mode), "Hz")
	resPart, rrPart, found := strings.Cut(mode, "@")
	if !found {
		return 0, 0, 0, false
	}
	ws, hs, found := strings.Cut(resPart, "x")
	if !found {
		return 0, 0, 0, false
	}
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	rr, err3 := strconv.ParseFloat(rrPart, 64)
	if err1 != nil || err2 != nil || err3 != nil || w <= 0 || h <= 0 {
		return 0, 0, 0, false
	}
	return w, h, rr, true
}

// cycleMonitorMode advances the monitor to its next available mode.
// No-op if the monitor has fewer than two parseable modes.
func cycleMonitorMode(m *HyprMonitor) {
	if len(m.AvailModes) < 2 {
		return
	}
	current := -1
	for i, mode := range m.AvailModes {
		w, h, rr, ok := parseModeString(mode)
		if ok && w == m.Width && h == m.Height && absFloat(rr-m.RefreshRate) < 0.5 {
			current = i
			break
		}
	}
	// try each following mode until one parses
	for step := 1; step <= len(m.AvailModes); step++ {
		next := (current + step) % len(m.AvailModes)
		if w, h, rr, ok := parseModeString(m.AvailModes[next]); ok {
			m.Width, m.Height, m.RefreshRate = w, h, rr
			return
		}
	}
}

func absFloat(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

type monitorPlacement struct {
	m        HyprMonitor
	x, y     int
	disabled bool
	mirror   string
}

func makeProfile(name string, placements []monitorPlacement) Profile {
	p := Profile{Name: name}
	for _, pl := range placements {
		res := fmt.Sprintf("%dx%d", pl.m.Width, pl.m.Height)
		p.Monitors = append(p.Monitors, MonitorConfig{
			Name:        pl.m.Name,
			Resolution:  res,
			RefreshRate: pl.m.RefreshRate,
			X:           pl.x,
			Y:           pl.y,
			Scale:       pl.m.Scale,
			Transform:   pl.m.Transform,
			Disabled:    pl.disabled,
			Mirror:      pl.mirror,
		})
	}
	return p
}

func scaledWidth(m HyprMonitor) int {
	scale := m.Scale
	if scale == 0 {
		scale = 1
	}
	return int(float64(m.Width) / scale)
}

func scaledHeight(m HyprMonitor) int {
	scale := m.Scale
	if scale == 0 {
		scale = 1
	}
	return int(float64(m.Height) / scale)
}

func gridCols(n int) int {
	switch {
	case n <= 2:
		return 2
	case n <= 4:
		return 2
	case n <= 6:
		return 3
	default:
		return 4
	}
}

// monitorLogicalSize returns the logical (scaled) width and height for a
// MonitorConfig. Resolution is "WxH"; scale defaults to 1 if zero.
func monitorLogicalSize(mc MonitorConfig) (w, h int) {
	parts := strings.SplitN(mc.Resolution, "x", 2)
	if len(parts) == 2 {
		pw, _ := strconv.Atoi(parts[0])
		ph, _ := strconv.Atoi(parts[1])
		scale := mc.Scale
		if scale == 0 {
			scale = 1
		}
		w = int(float64(pw) / scale)
		h = int(float64(ph) / scale)
	}
	return
}

// detectOverlaps returns a warning string for every pair of active monitors
// whose logical bounding rectangles overlap. Returns nil if layout is clean.
func detectOverlaps(p Profile) []string {
	type rect struct {
		name string
		x, y int
		w, h int
	}
	var rects []rect
	for _, mc := range p.Monitors {
		if mc.Disabled || mc.Mirror != "" {
			continue
		}
		w, h := monitorLogicalSize(mc)
		if w == 0 || h == 0 {
			continue
		}
		rects = append(rects, rect{mc.Name, mc.X, mc.Y, w, h})
	}
	var warnings []string
	for i := 0; i < len(rects); i++ {
		for j := i + 1; j < len(rects); j++ {
			a, b := rects[i], rects[j]
			// AABB overlap test
			if a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y {
				warnings = append(warnings, fmt.Sprintf(
					"%s and %s overlap (check positions/scale)", a.name, b.name))
			}
		}
	}
	return warnings
}

// ── TUI model ────────────────────────────────────────────────────────────────

type screen int

const (
	screenProfiles screen = iota
	screenQuickLayouts
	screenEditProfile
	screenEditMonitor
	screenConfirm
	screenSavePrompt
)

type editField int

const (
	fieldName editField = iota
	fieldMonitors
)

type monitorField int

const (
	mfResolution monitorField = iota
	mfRefreshRate
	mfX
	mfY
	mfScale
	mfTransform
	mfDisabled
	mfCount
)

type model struct {
	screen       screen
	cfg          *Config
	cfgPath      string
	liveMonitors []HyprMonitor

	// profile list
	profileCursor int

	// edit profile
	editIdx     int // -1 = new
	editProfile Profile
	editField   editField
	editMonIdx  int

	// edit monitor
	monField   monitorField
	monEditing bool
	monInput   string
	modeList   []string
	modeCursor int

	// save prompt
	saveInput string
	saveLive  []HyprMonitor

	// quick layouts
	quickLayouts    []QuickLayout
	quickCursor     int
	quickMonCursor  int
	quickScaleEdit  bool
	quickScaleInput string

	// confirm
	prevProfile *Profile
	confirmYes  bool

	err    string
	status string

	width  int
	height int
}

type errMsg struct{ err error }
type monitorsLoaded struct{ monitors []HyprMonitor }

func initialModel(cfg *Config, cfgPath string, live []HyprMonitor) model {
	return model{
		screen:        screenProfiles,
		cfg:           cfg,
		cfgPath:       cfgPath,
		liveMonitors:  live,
		profileCursor: 0,
	}
}

func (m model) Init() tea.Cmd {
	return nil
}

// ── styles ───────────────────────────────────────────────────────────────────

var (
	styleTitle         = lipgloss.NewStyle().Bold(true).Padding(0, 1)
	styleSelected      = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 1)
	styleNormal        = lipgloss.NewStyle().Padding(0, 1)
	styleErr           = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9"))
	styleStatus        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10"))
	styleDim           = lipgloss.NewStyle().Faint(true)
	styleHeader        = lipgloss.NewStyle().Bold(true)
	styleInput         = lipgloss.NewStyle().Reverse(true).Padding(0, 1)
	styleConfirmNo     = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 2)
	styleConfirmYes    = lipgloss.NewStyle().Faint(true).Padding(0, 2)
	styleConfirmYesSel = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 2)
)

// ── Update ───────────────────────────────────────────────────────────────────

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenProfiles:
		return m.handleProfiles(msg)
	case screenQuickLayouts:
		return m.handleQuickLayouts(msg)
	case screenEditProfile:
		return m.handleEditProfile(msg)
	case screenEditMonitor:
		return m.handleEditMonitor(msg)
	case screenConfirm:
		return m.handleConfirm(msg)
	case screenSavePrompt:
		return m.handleSavePrompt(msg)
	}
	return m, nil
}

func (m model) handleProfiles(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	profiles := m.cfg.Profiles
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "up", "k":
		if m.profileCursor > 0 {
			m.profileCursor--
		}

	case "down", "j":
		if m.profileCursor < len(profiles)-1 {
			m.profileCursor++
		}

	case "enter":
		if len(profiles) == 0 {
			break
		}
		p := profiles[m.profileCursor]
		prev := m.currentLiveProfile()
		if err := applyProfile(p); err != nil {
			m.err = err.Error()
			break
		}
		m.prevProfile = prev
		status := fmt.Sprintf("Applied: %s", p.Name)
		if warns := detectOverlaps(p); len(warns) > 0 {
			status += " — Warning: " + strings.Join(warns, "; ")
		}
		m.status = status
		m.confirmYes = false
		m.screen = screenConfirm

	case "n":
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.liveMonitors = live
		m.editIdx = -1
		m.editProfile = monitorsToProfile("New Profile", live)
		m.editField = fieldName
		m.screen = screenEditProfile

	case "e":
		if len(profiles) == 0 {
			break
		}
		m.editIdx = m.profileCursor
		m.editProfile = cloneProfile(profiles[m.profileCursor])
		m.editField = fieldName
		m.screen = screenEditProfile

	case "d":
		if len(profiles) == 0 {
			break
		}
		if profiles[m.profileCursor].Name == "Default" {
			m.err = "Cannot delete Default profile"
			break
		}
		m.cfg.Profiles = append(profiles[:m.profileCursor], profiles[m.profileCursor+1:]...)
		if m.profileCursor >= len(m.cfg.Profiles) && m.profileCursor > 0 {
			m.profileCursor--
		}
		saveConfig(m.cfgPath, m.cfg)

	case "s":
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.liveMonitors = live
		p := monitorsToProfile("Live", live)
		m.editIdx = -1
		m.editProfile = p
		m.editField = fieldName
		m.screen = screenEditProfile
		m.status = "Captured live state — name and save as profile"

	case "S":
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.saveLive = live
		m.saveInput = time.Now().Format("2006-01-02 15:04")
		m.screen = screenSavePrompt

	case "l":
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.liveMonitors = live
		m.quickLayouts = generateQuickLayouts(live)
		m.quickCursor = 0
		m.quickMonCursor = 0
		m.quickScaleEdit = false
		m.quickScaleInput = ""
		m.screen = screenQuickLayouts
	}
	return m, nil
}

// regenQuickLayouts rebuilds layouts from liveMonitors (after a tweak),
// keeping the layout cursor in range.
func (m *model) regenQuickLayouts() {
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	if m.quickCursor >= len(m.quickLayouts) {
		m.quickCursor = len(m.quickLayouts) - 1
	}
	if m.quickCursor < 0 {
		m.quickCursor = 0
	}
}

func (m model) handleQuickLayouts(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""

	if m.quickScaleEdit {
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.quickScaleEdit = false
			m.quickScaleInput = ""
		case "enter":
			v, err := strconv.ParseFloat(strings.TrimSpace(m.quickScaleInput), 64)
			if err != nil || v <= 0 {
				m.err = "Invalid scale (use e.g. 1.25)"
				break
			}
			m.liveMonitors[m.quickMonCursor].Scale = v
			m.quickScaleEdit = false
			m.quickScaleInput = ""
			m.regenQuickLayouts()
		case "backspace":
			if len(m.quickScaleInput) > 0 {
				m.quickScaleInput = m.quickScaleInput[:len(m.quickScaleInput)-1]
			}
		default:
			if len(msg.String()) == 1 {
				m.quickScaleInput += msg.String()
			}
		}
		return m, nil
	}

	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "esc":
		m.screen = screenProfiles

	case "up", "k":
		if m.quickCursor > 0 {
			m.quickCursor--
		}

	case "down", "j":
		if m.quickCursor < len(m.quickLayouts)-1 {
			m.quickCursor++
		}

	case "tab":
		if len(m.liveMonitors) > 0 {
			m.quickMonCursor = (m.quickMonCursor + 1) % len(m.liveMonitors)
		}

	case "+", "=":
		if len(m.liveMonitors) > 0 {
			mon := &m.liveMonitors[m.quickMonCursor]
			mon.Scale = stepScale(mon.Scale, +1)
			m.regenQuickLayouts()
		}

	case "-", "_":
		if len(m.liveMonitors) > 0 {
			mon := &m.liveMonitors[m.quickMonCursor]
			mon.Scale = stepScale(mon.Scale, -1)
			m.regenQuickLayouts()
		}

	case "s":
		if len(m.liveMonitors) > 0 {
			m.quickScaleEdit = true
			m.quickScaleInput = fmt.Sprintf("%.4g", m.liveMonitors[m.quickMonCursor].Scale)
		}

	case "m":
		if len(m.liveMonitors) > 0 {
			cycleMonitorMode(&m.liveMonitors[m.quickMonCursor])
			m.regenQuickLayouts()
		}

	case "enter":
		if len(m.quickLayouts) == 0 {
			break
		}
		layout := m.quickLayouts[m.quickCursor]
		prev := m.currentLiveProfile()
		if err := applyProfile(layout.Profile); err != nil {
			m.err = err.Error()
			break
		}
		m.prevProfile = prev
		status := fmt.Sprintf("Applied: %s", layout.Name)
		if warns := detectOverlaps(layout.Profile); len(warns) > 0 {
			status += " — Warning: " + strings.Join(warns, "; ")
		}
		m.status = status
		m.confirmYes = false
		m.screen = screenConfirm
	}
	return m, nil
}

func (m model) handleSavePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.screen = screenProfiles
	case "enter":
		name := strings.TrimSpace(m.saveInput)
		if name == "" {
			m.err = "Name required"
			break
		}
		p := monitorsToProfile(name, m.saveLive)
		if idx, existing := findProfile(m.cfg, name); existing != nil {
			m.cfg.Profiles[idx] = p
		} else {
			m.cfg.Profiles = append(m.cfg.Profiles, p)
			m.profileCursor = len(m.cfg.Profiles) - 1
		}
		if err := saveConfig(m.cfgPath, m.cfg); err != nil {
			m.err = err.Error()
			break
		}
		m.status = fmt.Sprintf("Saved: %s", name)
		m.screen = screenProfiles
	case "backspace":
		if len(m.saveInput) > 0 {
			m.saveInput = m.saveInput[:len(m.saveInput)-1]
		}
	default:
		if len(msg.String()) == 1 {
			m.saveInput += msg.String()
		}
	}
	return m, nil
}

func (m model) handleEditProfile(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit

	case "esc":
		m.screen = screenProfiles

	case "tab", "down", "j":
		if m.editField == fieldName {
			m.editField = fieldMonitors
		} else if m.editMonIdx < len(m.editProfile.Monitors)-1 {
			m.editMonIdx++
		}

	case "shift+tab", "up", "k":
		if m.editField == fieldMonitors && m.editMonIdx > 0 {
			m.editMonIdx--
		} else if m.editField == fieldMonitors {
			m.editField = fieldName
		}

	case "enter":
		if m.editField == fieldName {
			m.editField = fieldMonitors
		} else if m.editField == fieldMonitors {
			m.monField = mfResolution
			m.monEditing = false
			m.monInput = ""
			mon := m.editProfile.Monitors[m.editMonIdx]
			m.modeList = buildModeList(mon, m.liveMonitors)
			m.modeCursor = findCurrentMode(mon, m.modeList)
			m.screen = screenEditMonitor
		}

	case "backspace":
		if m.editField == fieldName && len(m.editProfile.Name) > 0 {
			m.editProfile.Name = m.editProfile.Name[:len(m.editProfile.Name)-1]
		}

	case "ctrl+s":
		if m.editProfile.Name == "" {
			m.err = "Profile name required"
			break
		}
		if m.editIdx == -1 {
			m.cfg.Profiles = append(m.cfg.Profiles, m.editProfile)
			m.profileCursor = len(m.cfg.Profiles) - 1
		} else {
			m.cfg.Profiles[m.editIdx] = m.editProfile
		}
		if err := saveConfig(m.cfgPath, m.cfg); err != nil {
			m.err = err.Error()
			break
		}
		status := fmt.Sprintf("Saved: %s", m.editProfile.Name)
		if warns := detectOverlaps(m.editProfile); len(warns) > 0 {
			status += " — Warning: " + strings.Join(warns, "; ")
		}
		m.status = status
		m.screen = screenProfiles

	default:
		if m.editField == fieldName {
			if len(msg.String()) == 1 {
				m.editProfile.Name += msg.String()
			}
		}
	}
	return m, nil
}

func (m model) handleEditMonitor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	mon := &m.editProfile.Monitors[m.editMonIdx]

	if m.monEditing {
		switch msg.String() {
		case "esc":
			m.monEditing = false
			m.monInput = ""
		case "enter":
			applyMonitorFieldInput(mon, m.monField, m.monInput)
			m.monEditing = false
			m.monInput = ""
		case "backspace":
			if len(m.monInput) > 0 {
				m.monInput = m.monInput[:len(m.monInput)-1]
			}
		default:
			if len(msg.String()) == 1 {
				m.monInput += msg.String()
			}
		}
		return m, nil
	}

	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit

	case "esc":
		m.screen = screenEditProfile

	case "up", "k":
		if m.monField == mfResolution {
			if m.modeCursor > 0 {
				m.modeCursor--
				applyModeToMonitor(mon, m.modeList[m.modeCursor])
			}
		} else {
			if m.monField > 0 {
				m.monField--
			}
		}

	case "down", "j":
		if m.monField == mfResolution {
			if m.modeCursor < len(m.modeList)-1 {
				m.modeCursor++
				applyModeToMonitor(mon, m.modeList[m.modeCursor])
			}
		} else {
			if int(m.monField) < int(mfCount)-1 {
				m.monField++
			}
		}

	case "tab":
		if int(m.monField) < int(mfCount)-1 {
			m.monField++
		} else {
			m.monField = 0
		}

	case "enter", " ":
		switch m.monField {
		case mfResolution:
			// already handled by up/down
		case mfDisabled:
			mon.Disabled = !mon.Disabled
		default:
			m.monEditing = true
			m.monInput = monitorFieldValue(mon, m.monField)
		}

	case "ctrl+s":
		m.screen = screenEditProfile
	}
	return m, nil
}

func (m model) handleConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit

	case "left", "h", "tab":
		m.confirmYes = !m.confirmYes

	case "right", "l":
		m.confirmYes = !m.confirmYes

	case "y", "Y":
		m.confirmYes = true
		m.screen = screenProfiles

	case "enter":
		if m.confirmYes {
			m.screen = screenProfiles
		} else {
			m.revertProfile()
		}

	case "n", "N", "esc":
		m.revertProfile()
	}
	return m, nil
}

func (m *model) revertProfile() {
	if m.prevProfile != nil {
		applyProfile(*m.prevProfile)
		m.status = "Reverted"
	}
	m.screen = screenProfiles
}

// ── View ─────────────────────────────────────────────────────────────────────

func (m model) View() string {
	switch m.screen {
	case screenProfiles:
		return m.viewProfiles()
	case screenQuickLayouts:
		return m.viewQuickLayouts()
	case screenEditProfile:
		return m.viewEditProfile()
	case screenEditMonitor:
		return m.viewEditMonitor()
	case screenConfirm:
		return m.viewConfirm()
	case screenSavePrompt:
		return m.viewSavePrompt()
	}
	return ""
}

func (m model) viewProfiles() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render("hypreyes — Monitor Profiles") + "\n\n")

	if len(m.cfg.Profiles) == 0 {
		b.WriteString(styleDim.Render("No profiles. Press [n] to create one, [s] to capture live state.") + "\n")
	} else {
		for i, p := range m.cfg.Profiles {
			row := fmt.Sprintf("%-20s  %d monitor(s)", p.Name, len(p.Monitors))
			if i == m.profileCursor {
				b.WriteString(styleSelected.Render(row) + "\n")
			} else {
				b.WriteString(styleNormal.Render(row) + "\n")
			}
		}
	}

	if len(m.cfg.Profiles) > 0 && m.profileCursor < len(m.cfg.Profiles) {
		b.WriteString("\n")
		p := m.cfg.Profiles[m.profileCursor]
		for _, mon := range p.Monitors {
			status := ""
			if mon.Disabled {
				status = " (disabled)"
			}
			b.WriteString(styleDim.Render(fmt.Sprintf("  %s  %s@%.2fHz  pos=%d,%d  scale=%.4g  transform=%d%s",
				mon.Name, mon.Resolution, mon.RefreshRate, mon.X, mon.Y, mon.Scale, mon.Transform, status)) + "\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(styleDim.Render("[enter] apply  [n] new  [s] snapshot+edit  [S] quick save  [e] edit  [d] delete  [l] quick layouts  [q] quit") + "\n")

	if m.err != "" {
		b.WriteString(styleErr.Render("Error: "+m.err) + "\n")
	}
	if m.status != "" {
		b.WriteString(styleStatus.Render(m.status) + "\n")
	}
	b.WriteString(styleDim.Render(fmt.Sprintf("Config: %s", m.cfgPath)) + "\n")

	return b.String()
}

func (m model) viewQuickLayouts() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render("hypreyes — Quick Layouts") + "\n")
	b.WriteString(styleDim.Render(fmt.Sprintf("%d monitor(s) detected", len(m.liveMonitors))) + "\n\n")

	// Tweak panel: adjust scale/mode per monitor before picking a layout.
	b.WriteString(styleHeader.Render("Monitors:") + "\n")
	for i, mon := range m.liveMonitors {
		scaleVal := fmt.Sprintf("%.4g", mon.Scale)
		if m.quickScaleEdit && i == m.quickMonCursor {
			scaleVal = m.quickScaleInput + "_"
		}
		row := fmt.Sprintf("%-12s  %dx%d@%.0fHz  scale=%s",
			mon.Name, mon.Width, mon.Height, mon.RefreshRate, scaleVal)
		if i == m.quickMonCursor {
			b.WriteString(styleSelected.Render(row) + "\n")
		} else {
			b.WriteString(styleNormal.Render(row) + "\n")
		}
	}
	b.WriteString("\n")

	if len(m.quickLayouts) == 0 {
		b.WriteString(styleDim.Render("No layouts available.") + "\n")
	} else {
		for i, ql := range m.quickLayouts {
			nameCol := fmt.Sprintf("%-22s", ql.Name)
			keyCol := fmt.Sprintf("%-30s", ql.Key)
			row := nameCol + "  " + keyCol + "  " + ql.Desc
			if i == m.quickCursor {
				b.WriteString(styleSelected.Render(row) + "\n")
			} else {
				b.WriteString(styleNormal.Render(row) + "\n")
			}
		}

		// Preview selected layout positions
		if m.quickCursor < len(m.quickLayouts) {
			b.WriteString("\n" + styleHeader.Render("Preview:") + "\n")
			for _, mon := range m.quickLayouts[m.quickCursor].Profile.Monitors {
				var detail string
				switch {
				case mon.Disabled:
					detail = "disabled"
				case mon.Mirror != "":
					detail = fmt.Sprintf("mirrors %s", mon.Mirror)
				default:
					detail = fmt.Sprintf("pos=%d,%d  %s@%.0fHz", mon.X, mon.Y, mon.Resolution, mon.RefreshRate)
				}
				b.WriteString(styleDim.Render(fmt.Sprintf("  %-12s  %s", mon.Name, detail)) + "\n")
			}
		}
	}

	b.WriteString("\n")
	if m.quickScaleEdit {
		b.WriteString(styleDim.Render("[enter] set scale  [esc] cancel") + "\n")
	} else {
		b.WriteString(styleDim.Render("[enter] apply  [↑↓/jk] navigate  [tab] select monitor  [+/-] scale  [s] type scale  [m] cycle mode  [esc] back") + "\n")
	}
	if m.err != "" {
		b.WriteString(styleErr.Render("Error: "+m.err) + "\n")
	}
	return b.String()
}

func (m model) viewSavePrompt() string {
	var b strings.Builder
	b.WriteString(styleTitle.Render("hypreyes — Save Current State") + "\n\n")
	b.WriteString(styleHeader.Render("Profile name: ") + styleInput.Render(m.saveInput+"_") + "\n\n")
	b.WriteString(styleDim.Render("[enter] save  [esc] cancel  [backspace] delete") + "\n")
	if m.err != "" {
		b.WriteString(styleErr.Render("Error: "+m.err) + "\n")
	}
	return b.String()
}

func (m model) viewEditProfile() string {
	var b strings.Builder
	title := "Edit Profile"
	if m.editIdx == -1 {
		title = "New Profile"
	}
	b.WriteString(styleTitle.Render("hypreyes — "+title) + "\n\n")

	nameLabel := "Name: "
	nameVal := m.editProfile.Name
	if m.editField == fieldName {
		b.WriteString(styleHeader.Render(nameLabel) + styleInput.Render(nameVal+"_") + "\n")
	} else {
		b.WriteString(styleHeader.Render(nameLabel) + styleNormal.Render(nameVal) + "\n")
	}

	b.WriteString("\n" + styleHeader.Render("Monitors:") + "\n")
	for i, mon := range m.editProfile.Monitors {
		status := ""
		if mon.Disabled {
			status = " DISABLED"
		}
		row := fmt.Sprintf("  %s  %s@%.2fHz  pos=%d,%d  scale=%.4g%s",
			mon.Name, mon.Resolution, mon.RefreshRate, mon.X, mon.Y, mon.Scale, status)
		if m.editField == fieldMonitors && i == m.editMonIdx {
			b.WriteString(styleSelected.Render(row) + "\n")
		} else {
			b.WriteString(styleDim.Render(row) + "\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(styleDim.Render("[ctrl+s] save  [enter] edit monitor  [tab/↑↓] navigate  [esc] cancel") + "\n")
	if m.err != "" {
		b.WriteString(styleErr.Render("Error: "+m.err) + "\n")
	}
	return b.String()
}

func (m model) viewEditMonitor() string {
	if m.editMonIdx >= len(m.editProfile.Monitors) {
		return ""
	}
	mon := m.editProfile.Monitors[m.editMonIdx]
	var b strings.Builder

	b.WriteString(styleTitle.Render(fmt.Sprintf("hypreyes — Edit Monitor: %s", mon.Name)) + "\n\n")

	fields := []struct {
		label string
		field monitorField
		value string
	}{
		{"Resolution/Mode", mfResolution, fmt.Sprintf("%s@%.2fHz", mon.Resolution, mon.RefreshRate)},
		{"Refresh Rate", mfRefreshRate, fmt.Sprintf("%.2f", mon.RefreshRate)},
		{"X Position", mfX, strconv.Itoa(mon.X)},
		{"Y Position", mfY, strconv.Itoa(mon.Y)},
		{"Scale", mfScale, fmt.Sprintf("%.4g", mon.Scale)},
		{"Transform", mfTransform, fmt.Sprintf("%d (0=normal 1=90° 2=180° 3=270°)", mon.Transform)},
		{"Disabled", mfDisabled, fmt.Sprintf("%v", mon.Disabled)},
	}

	for _, f := range fields {
		label := fmt.Sprintf("%-18s", f.label)
		val := f.value
		if m.monEditing && m.monField == f.field {
			val = m.monInput + "_"
		}
		if m.monField == f.field {
			b.WriteString(styleSelected.Render(label+" "+val) + "\n")
		} else {
			b.WriteString(styleNormal.Render(label+" "+val) + "\n")
		}
	}

	if m.monField == mfResolution && len(m.modeList) > 0 {
		b.WriteString("\n" + styleHeader.Render("Available Modes:") + "\n")
		start := m.modeCursor - 4
		if start < 0 {
			start = 0
		}
		end := start + 10
		if end > len(m.modeList) {
			end = len(m.modeList)
		}
		for i := start; i < end; i++ {
			if i == m.modeCursor {
				b.WriteString(styleSelected.Render("  "+m.modeList[i]) + "\n")
			} else {
				b.WriteString(styleDim.Render("  "+m.modeList[i]) + "\n")
			}
		}
	}

	b.WriteString("\n")
	if m.monEditing {
		b.WriteString(styleDim.Render("[enter] confirm  [esc] cancel") + "\n")
	} else {
		b.WriteString(styleDim.Render("[↑↓/jk] navigate/change mode  [enter] edit value  [space] toggle  [ctrl+s] done  [esc] back") + "\n")
	}
	if m.err != "" {
		b.WriteString(styleErr.Render("Error: "+m.err) + "\n")
	}
	return b.String()
}

func (m model) viewConfirm() string {
	var b strings.Builder

	b.WriteString(styleTitle.Render("hypreyes — Confirm Profile") + "\n\n")
	b.WriteString(styleHeader.Render("Does everything look correct?") + "\n\n")

	noBtn := styleConfirmNo.Render("No (revert)")
	yesBtn := styleConfirmYes.Render("Yes")
	if m.confirmYes {
		yesBtn = styleConfirmYesSel.Render("Yes")
		noBtn = styleConfirmYes.Render("No (revert)")
	}

	b.WriteString(noBtn + "   " + yesBtn + "\n\n")
	b.WriteString(styleDim.Render("[←→/hl] toggle  [enter] confirm  [n/esc] revert  [y] accept") + "\n")

	return b.String()
}

// ── helpers ───────────────────────────────────────────────────────────────────

func cloneProfile(p Profile) Profile {
	clone := Profile{Name: p.Name}
	for _, m := range p.Monitors {
		clone.Monitors = append(clone.Monitors, m)
	}
	return clone
}

func (m model) currentLiveProfile() *Profile {
	monitors, err := getAllMonitors()
	if err != nil {
		return nil
	}
	p := monitorsToProfile("__live__", monitors)
	return &p
}

func buildModeList(mon MonitorConfig, live []HyprMonitor) []string {
	for _, lm := range live {
		if lm.Name == mon.Name {
			return lm.AvailModes
		}
	}
	return []string{fmt.Sprintf("%s@%.2fHz", mon.Resolution, mon.RefreshRate)}
}

func findCurrentMode(mon MonitorConfig, modes []string) int {
	target := fmt.Sprintf("%s@%.2fHz", mon.Resolution, mon.RefreshRate)
	for i, mode := range modes {
		if strings.HasPrefix(mode, target) || mode == target {
			return i
		}
	}
	for i, mode := range modes {
		if strings.HasPrefix(mode, mon.Resolution+"@") {
			return i
		}
	}
	return 0
}

func applyModeToMonitor(mon *MonitorConfig, mode string) {
	// format: "WxH@RR.RRHz"
	mode = strings.TrimSuffix(mode, "Hz")
	parts := strings.SplitN(mode, "@", 2)
	if len(parts) == 2 {
		mon.Resolution = parts[0]
		rr, err := strconv.ParseFloat(parts[1], 64)
		if err == nil {
			mon.RefreshRate = rr
		}
	}
}

func monitorFieldValue(mon *MonitorConfig, field monitorField) string {
	switch field {
	case mfRefreshRate:
		return fmt.Sprintf("%.2f", mon.RefreshRate)
	case mfX:
		return strconv.Itoa(mon.X)
	case mfY:
		return strconv.Itoa(mon.Y)
	case mfScale:
		return fmt.Sprintf("%.4g", mon.Scale)
	case mfTransform:
		return strconv.Itoa(mon.Transform)
	}
	return ""
}

func applyMonitorFieldInput(mon *MonitorConfig, field monitorField, input string) {
	switch field {
	case mfRefreshRate:
		if v, err := strconv.ParseFloat(input, 64); err == nil {
			mon.RefreshRate = v
		}
	case mfX:
		if v, err := strconv.Atoi(input); err == nil {
			mon.X = v
		}
	case mfY:
		if v, err := strconv.Atoi(input); err == nil {
			mon.Y = v
		}
	case mfScale:
		if v, err := strconv.ParseFloat(input, 64); err == nil {
			mon.Scale = v
		}
	case mfTransform:
		if v, err := strconv.Atoi(input); err == nil && v >= 0 && v <= 3 {
			mon.Transform = v
		}
	}
}

// ── CLI ───────────────────────────────────────────────────────────────────────

func findProfile(cfg *Config, name string) (int, *Profile) {
	for i := range cfg.Profiles {
		if cfg.Profiles[i].Name == name {
			return i, &cfg.Profiles[i]
		}
	}
	return -1, nil
}

// parseScaleOverrides splits args into layout-key words and --scale NAME=FACTOR
// overrides. Accepts both "--scale NAME=F" and "--scale=NAME=F".
func parseScaleOverrides(args []string) (keyArgs []string, overrides map[string]float64, err error) {
	overrides = map[string]float64{}
	parse := func(spec string) error {
		name, val, found := strings.Cut(spec, "=")
		if !found || name == "" {
			return fmt.Errorf("invalid --scale %q (expected MONITOR=FACTOR)", spec)
		}
		f, perr := strconv.ParseFloat(val, 64)
		if perr != nil || f <= 0 {
			return fmt.Errorf("invalid scale factor %q for monitor %q", val, name)
		}
		overrides[name] = f
		return nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--scale":
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("--scale requires MONITOR=FACTOR")
			}
			i++
			if err := parse(args[i]); err != nil {
				return nil, nil, err
			}
		case strings.HasPrefix(a, "--scale="):
			if err := parse(strings.TrimPrefix(a, "--scale=")); err != nil {
				return nil, nil, err
			}
		default:
			keyArgs = append(keyArgs, a)
		}
	}
	return keyArgs, overrides, nil
}

// applyScaleOverrides mutates monitor scales in place; errors on unknown names.
func applyScaleOverrides(monitors []HyprMonitor, overrides map[string]float64) error {
	for name, scale := range overrides {
		found := false
		for i := range monitors {
			if monitors[i].Name == name {
				monitors[i].Scale = scale
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("monitor not found: %q (run 'hypreyes monitors')", name)
		}
	}
	return nil
}

func cmdHelp() {
	fmt.Print(`Usage: hypreyes [command]

No command: launch TUI

Commands:
  monitors                   List current monitors
  profile list               List saved profiles
  profile apply <name>       Apply a profile
  profile save <name>        Snapshot live state as a new profile
  profile delete <name>      Delete a profile (cannot delete Default)
  layout list                List quick layouts (shows key and name)
  layout apply <key>         Apply a quick layout by key (or full name)
    --scale MONITOR=FACTOR   Override a monitor's scale before layout
                             (repeatable, e.g. --scale HDMI-A-1=1.5)
`)
}

func runCLI(args []string) {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		cmdHelp()
		return
	}

	cfgPath := configPath()
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading config: %v\n", err)
		os.Exit(1)
	}

	live, err := getAllMonitors()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error getting monitors: %v\n", err)
		os.Exit(1)
	}

	if len(cfg.Profiles) == 0 {
		cfg.Profiles = append(cfg.Profiles, monitorsToProfile("Default", live))
		saveConfig(cfgPath, cfg)
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "monitors":
		for _, m := range live {
			status := ""
			if m.Disabled {
				status = " (disabled)"
			} else if m.MirrorOf != "" && m.MirrorOf != "none" {
				status = fmt.Sprintf(" (mirrors %s)", m.MirrorOf)
			}
			fmt.Printf("%-12s  %dx%d@%.2fHz  pos=%d,%d  scale=%.4g  transform=%d%s\n",
				m.Name, m.Width, m.Height, m.RefreshRate, m.X, m.Y, m.Scale, m.Transform, status)
		}

	case "profile":
		if len(rest) == 0 {
			cmdHelp()
			os.Exit(1)
		}
		switch rest[0] {
		case "list":
			for _, p := range cfg.Profiles {
				fmt.Printf("%-20s  %d monitor(s)\n", p.Name, len(p.Monitors))
				for _, mon := range p.Monitors {
					switch {
					case mon.Disabled:
						fmt.Printf("  %-12s  disabled\n", mon.Name)
					case mon.Mirror != "":
						fmt.Printf("  %-12s  mirrors %s\n", mon.Name, mon.Mirror)
					default:
						fmt.Printf("  %-12s  %s@%.2fHz  pos=%d,%d  scale=%.4g\n",
							mon.Name, mon.Resolution, mon.RefreshRate, mon.X, mon.Y, mon.Scale)
					}
				}
			}

		case "apply":
			if len(rest) < 2 {
				fmt.Fprintln(os.Stderr, "usage: hypreyes profile apply <name>")
				os.Exit(1)
			}
			name := strings.Join(rest[1:], " ")
			_, p := findProfile(cfg, name)
			if p == nil {
				fmt.Fprintf(os.Stderr, "profile not found: %q\n", name)
				os.Exit(1)
			}
			if err := applyProfile(*p); err != nil {
				fmt.Fprintf(os.Stderr, "error applying profile: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Applied: %s\n", p.Name)
			for _, w := range detectOverlaps(*p) {
				fmt.Fprintf(os.Stderr, "warning: %s\n", w)
			}

		case "save":
			if len(rest) < 2 {
				fmt.Fprintln(os.Stderr, "usage: hypreyes profile save <name>")
				os.Exit(1)
			}
			name := strings.Join(rest[1:], " ")
			p := monitorsToProfile(name, live)
			if idx, existing := findProfile(cfg, name); existing != nil {
				cfg.Profiles[idx] = p
			} else {
				cfg.Profiles = append(cfg.Profiles, p)
			}
			if err := saveConfig(cfgPath, cfg); err != nil {
				fmt.Fprintf(os.Stderr, "error saving config: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Saved: %s\n", name)

		case "delete":
			if len(rest) < 2 {
				fmt.Fprintln(os.Stderr, "usage: hypreyes profile delete <name>")
				os.Exit(1)
			}
			name := strings.Join(rest[1:], " ")
			if name == "Default" {
				fmt.Fprintln(os.Stderr, "cannot delete Default profile")
				os.Exit(1)
			}
			idx, _ := findProfile(cfg, name)
			if idx == -1 {
				fmt.Fprintf(os.Stderr, "profile not found: %q\n", name)
				os.Exit(1)
			}
			cfg.Profiles = append(cfg.Profiles[:idx], cfg.Profiles[idx+1:]...)
			if err := saveConfig(cfgPath, cfg); err != nil {
				fmt.Fprintf(os.Stderr, "error saving config: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Deleted: %s\n", name)

		default:
			fmt.Fprintf(os.Stderr, "unknown profile subcommand: %q\n", rest[0])
			cmdHelp()
			os.Exit(1)
		}

	case "layout":
		if len(rest) == 0 {
			cmdHelp()
			os.Exit(1)
		}
		switch rest[0] {
		case "list":
			for _, ql := range generateQuickLayouts(live) {
				fmt.Printf("%-32s  %-26s  %s\n", ql.Key, ql.Name, ql.Desc)
			}

		case "apply":
			keyArgs, overrides, err := parseScaleOverrides(rest[1:])
			if err != nil {
				fmt.Fprintf(os.Stderr, "%v\n", err)
				os.Exit(1)
			}
			if len(keyArgs) == 0 {
				fmt.Fprintln(os.Stderr, "usage: hypreyes layout apply <key> [--scale MONITOR=FACTOR ...]")
				os.Exit(1)
			}
			if err := applyScaleOverrides(live, overrides); err != nil {
				fmt.Fprintf(os.Stderr, "%v\n", err)
				os.Exit(1)
			}
			layouts := generateQuickLayouts(live)
			arg := strings.Join(keyArgs, " ")
			var target *QuickLayout
			for i := range layouts {
				if layouts[i].Key == arg || layouts[i].Name == arg {
					target = &layouts[i]
					break
				}
			}
			if target == nil {
				fmt.Fprintf(os.Stderr, "layout not found: %q\n", arg)
				fmt.Fprintln(os.Stderr, "run 'hypreyes layout list' to see available layouts")
				os.Exit(1)
			}
			if err := applyProfile(target.Profile); err != nil {
				fmt.Fprintf(os.Stderr, "error applying layout: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Applied: %s\n", target.Name)
			for _, w := range detectOverlaps(target.Profile) {
				fmt.Fprintf(os.Stderr, "warning: %s\n", w)
			}

		default:
			fmt.Fprintf(os.Stderr, "unknown layout subcommand: %q\n", rest[0])
			cmdHelp()
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %q\n", sub)
		cmdHelp()
		os.Exit(1)
	}
}

// ── main ──────────────────────────────────────────────────────────────────────

func main() {
	if len(os.Args) > 1 {
		runCLI(os.Args[1:])
		return
	}

	cfgPath := configPath()

	cfg, err := loadConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	live, err := getAllMonitors()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get monitors: %v\n", err)
		os.Exit(1)
	}

	if len(cfg.Profiles) == 0 {
		cfg.Profiles = append(cfg.Profiles, monitorsToProfile("Default", live))
		saveConfig(cfgPath, cfg)
	}

	m := initialModel(cfg, cfgPath, live)

	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
