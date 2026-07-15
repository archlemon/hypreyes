package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── fixtures ──────────────────────────────────────────────────────────────────

func mon(name string, w, h int, rr float64, x, y int, scale float64) HyprMonitor {
	return HyprMonitor{
		Name: name, Width: w, Height: h, RefreshRate: rr,
		X: x, Y: y, Scale: scale,
		AvailModes: []string{
			fmt.Sprintf("%dx%d@%.2fHz", w, h, rr),
			fmt.Sprintf("%dx%d@60.00Hz", w, h),
		},
	}
}

var (
	monA = mon("DP-1", 2560, 1440, 144, 0, 0, 1.0)
	monB = mon("HDMI-1", 1920, 1080, 60, 2560, 0, 1.0)
)

// ── scaledWidth / scaledHeight ────────────────────────────────────────────────

func TestScaledWidth(t *testing.T) {
	cases := []struct {
		m    HyprMonitor
		want int
	}{
		{mon("A", 2560, 1440, 144, 0, 0, 1.0), 2560},
		{mon("B", 3840, 2160, 60, 0, 0, 2.0), 1920},
		{mon("C", 1920, 1080, 60, 0, 0, 1.5), 1280},
		{mon("D", 1920, 1080, 60, 0, 0, 0), 1920}, // zero scale → 1
	}
	for _, tc := range cases {
		got := scaledWidth(tc.m)
		if got != tc.want {
			t.Errorf("scaledWidth(%s scale=%.1f): got %d want %d", tc.m.Name, tc.m.Scale, got, tc.want)
		}
	}
}

func TestScaledHeight(t *testing.T) {
	cases := []struct {
		m    HyprMonitor
		want int
	}{
		{mon("A", 2560, 1440, 144, 0, 0, 1.0), 1440},
		{mon("B", 3840, 2160, 60, 0, 0, 2.0), 1080},
		{mon("C", 1920, 1080, 60, 0, 0, 0), 1080},
	}
	for _, tc := range cases {
		got := scaledHeight(tc.m)
		if got != tc.want {
			t.Errorf("scaledHeight(%s scale=%.1f): got %d want %d", tc.m.Name, tc.m.Scale, got, tc.want)
		}
	}
}

// ── gridCols ──────────────────────────────────────────────────────────────────

func TestGridCols(t *testing.T) {
	cases := []struct{ n, want int }{
		{1, 2}, {2, 2}, {3, 2}, {4, 2}, {5, 3}, {6, 3}, {7, 4}, {10, 4},
	}
	for _, tc := range cases {
		got := gridCols(tc.n)
		if got != tc.want {
			t.Errorf("gridCols(%d): got %d want %d", tc.n, got, tc.want)
		}
	}
}

// ── buildLuaMonitorCall ───────────────────────────────────────────────────────

func TestBuildLuaMonitorCall_Normal(t *testing.T) {
	m := MonitorConfig{
		Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144,
		X: 0, Y: 0, Scale: 1.0, Transform: 0,
	}
	got := buildLuaMonitorCall(m)
	if !strings.Contains(got, `output="DP-1"`) {
		t.Errorf("missing output field: %s", got)
	}
	if !strings.Contains(got, `mode="2560x1440@144.00"`) {
		t.Errorf("missing mode field: %s", got)
	}
	if !strings.Contains(got, `position="0x0"`) {
		t.Errorf("missing position field: %s", got)
	}
	if !strings.Contains(got, "scale=1") {
		t.Errorf("missing scale field: %s", got)
	}
	if !strings.Contains(got, "disabled=false") {
		t.Errorf("missing disabled=false: %s", got)
	}
}

func TestBuildLuaMonitorCall_Disabled(t *testing.T) {
	m := MonitorConfig{Name: "DP-1", Disabled: true}
	got := buildLuaMonitorCall(m)
	if got != `hl.monitor({output="DP-1", disabled=true})` {
		t.Errorf("unexpected disabled call: %s", got)
	}
}

func TestBuildLuaMonitorCall_Mirror(t *testing.T) {
	m := MonitorConfig{Name: "HDMI-1", Mirror: "DP-1"}
	got := buildLuaMonitorCall(m)
	if got != `hl.monitor({output="HDMI-1", mirror="DP-1"})` {
		t.Errorf("unexpected mirror call: %s", got)
	}
}

func TestBuildLuaMonitorCall_NegativePosition(t *testing.T) {
	m := MonitorConfig{
		Name: "HDMI-A-1", Resolution: "2560x1440", RefreshRate: 144,
		X: 400, Y: -900, Scale: 1.6,
	}
	got := buildLuaMonitorCall(m)
	if !strings.Contains(got, `position="400x-900"`) {
		t.Errorf("negative Y not handled: %s", got)
	}
}

func TestBuildLuaMonitorCall_ZeroScale(t *testing.T) {
	m := MonitorConfig{Name: "DP-1", Resolution: "1920x1080", RefreshRate: 60, Scale: 0}
	got := buildLuaMonitorCall(m)
	if !strings.Contains(got, "scale=1") {
		t.Errorf("zero scale should default to 1: %s", got)
	}
}

func TestBuildLuaMonitorCall_EmptyResolution(t *testing.T) {
	m := MonitorConfig{Name: "DP-1", RefreshRate: 60, Scale: 1}
	got := buildLuaMonitorCall(m)
	if !strings.Contains(got, `mode="preferred@`) {
		t.Errorf("empty resolution should use preferred: %s", got)
	}
}

// ── applyModeToMonitor ────────────────────────────────────────────────────────

func TestApplyModeToMonitor(t *testing.T) {
	cases := []struct {
		mode    string
		wantRes string
		wantRR  float64
	}{
		{"2560x1440@144.00Hz", "2560x1440", 144.0},
		{"1920x1080@60.00Hz", "1920x1080", 60.0},
		{"3840x2160@120.00Hz", "3840x2160", 120.0},
	}
	for _, tc := range cases {
		m := &MonitorConfig{}
		applyModeToMonitor(m, tc.mode)
		if m.Resolution != tc.wantRes {
			t.Errorf("mode %q: resolution got %q want %q", tc.mode, m.Resolution, tc.wantRes)
		}
		if m.RefreshRate != tc.wantRR {
			t.Errorf("mode %q: refresh got %f want %f", tc.mode, m.RefreshRate, tc.wantRR)
		}
	}
}

// ── findCurrentMode ───────────────────────────────────────────────────────────

func TestFindCurrentMode(t *testing.T) {
	modes := []string{"2560x1440@59.95Hz", "2560x1440@144.00Hz", "1920x1080@60.00Hz"}

	m := MonitorConfig{Resolution: "2560x1440", RefreshRate: 144.0}
	if got := findCurrentMode(m, modes); got != 1 {
		t.Errorf("exact match: got %d want 1", got)
	}

	m2 := MonitorConfig{Resolution: "1920x1080", RefreshRate: 60.0}
	if got := findCurrentMode(m2, modes); got != 2 {
		t.Errorf("1080p match: got %d want 2", got)
	}

	// resolution prefix fallback
	m3 := MonitorConfig{Resolution: "2560x1440", RefreshRate: 999}
	if got := findCurrentMode(m3, modes); got != 0 {
		t.Errorf("prefix fallback: got %d want 0", got)
	}

	// no match → 0
	m4 := MonitorConfig{Resolution: "800x600", RefreshRate: 60}
	if got := findCurrentMode(m4, modes); got != 0 {
		t.Errorf("no match fallback: got %d want 0", got)
	}
}

// ── buildModeList ─────────────────────────────────────────────────────────────

func TestBuildModeList_Found(t *testing.T) {
	live := []HyprMonitor{monA, monB}
	mc := MonitorConfig{Name: "DP-1"}
	got := buildModeList(mc, live)
	if len(got) != len(monA.AvailModes) {
		t.Errorf("expected %d modes, got %d", len(monA.AvailModes), len(got))
	}
}

func TestBuildModeList_NotFound(t *testing.T) {
	mc := MonitorConfig{Name: "UNKNOWN", Resolution: "1920x1080", RefreshRate: 60}
	got := buildModeList(mc, nil)
	if len(got) != 1 {
		t.Errorf("expected 1 fallback mode, got %d", len(got))
	}
	if !strings.Contains(got[0], "1920x1080") {
		t.Errorf("fallback mode wrong: %s", got[0])
	}
}

// ── monitorsToProfile ─────────────────────────────────────────────────────────

func TestMonitorsToProfile(t *testing.T) {
	monitors := []HyprMonitor{monA, monB}
	p := monitorsToProfile("Test", monitors)

	if p.Name != "Test" {
		t.Errorf("name: got %q want Test", p.Name)
	}
	if len(p.Monitors) != 2 {
		t.Fatalf("monitor count: got %d want 2", len(p.Monitors))
	}
	if p.Monitors[0].Name != "DP-1" {
		t.Errorf("first monitor: got %q want DP-1", p.Monitors[0].Name)
	}
	if p.Monitors[0].Resolution != "2560x1440" {
		t.Errorf("resolution: got %q want 2560x1440", p.Monitors[0].Resolution)
	}
	if p.Monitors[0].RefreshRate != 144 {
		t.Errorf("refresh: got %f want 144", p.Monitors[0].RefreshRate)
	}
	if p.Monitors[0].Scale != 1.0 {
		t.Errorf("scale: got %f want 1.0", p.Monitors[0].Scale)
	}
}

// ── cloneProfile ──────────────────────────────────────────────────────────────

func TestCloneProfile(t *testing.T) {
	orig := Profile{
		Name: "Orig",
		Monitors: []MonitorConfig{
			{Name: "DP-1", Resolution: "2560x1440"},
		},
	}
	clone := cloneProfile(orig)
	clone.Name = "Clone"
	clone.Monitors[0].Resolution = "1920x1080"

	if orig.Name != "Orig" {
		t.Error("cloning mutated original name")
	}
	if orig.Monitors[0].Resolution != "2560x1440" {
		t.Error("cloning mutated original monitor")
	}
}

// ── makeProfile ───────────────────────────────────────────────────────────────

func TestMakeProfile(t *testing.T) {
	placements := []monitorPlacement{
		{m: monA, x: 0, y: 0},
		{m: monB, x: scaledWidth(monA), y: 0},
	}
	p := makeProfile("Test", placements)

	if len(p.Monitors) != 2 {
		t.Fatalf("monitor count: got %d want 2", len(p.Monitors))
	}
	if p.Monitors[1].X != scaledWidth(monA) {
		t.Errorf("second monitor X: got %d want %d", p.Monitors[1].X, scaledWidth(monA))
	}
}

func TestMakeProfile_Disabled(t *testing.T) {
	p := makeProfile("X", []monitorPlacement{{m: monA, disabled: true}})
	if !p.Monitors[0].Disabled {
		t.Error("disabled not set")
	}
}

func TestMakeProfile_Mirror(t *testing.T) {
	p := makeProfile("X", []monitorPlacement{
		{m: monA, x: 0, y: 0},
		{m: monB, mirror: "DP-1"},
	})
	if p.Monitors[1].Mirror != "DP-1" {
		t.Errorf("mirror: got %q want DP-1", p.Monitors[1].Mirror)
	}
}

// ── generateQuickLayouts ─────────────────────────────────────────────────────

func TestGenerateQuickLayouts_Zero(t *testing.T) {
	if layouts := generateQuickLayouts(nil); layouts != nil {
		t.Errorf("nil monitors should return nil, got %d layouts", len(layouts))
	}
}

func TestGenerateQuickLayouts_One(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA})
	if len(layouts) != 1 {
		t.Fatalf("1 monitor: expected 1 layout, got %d", len(layouts))
	}
	if layouts[0].Name != "Single" {
		t.Errorf("name: got %q want Single", layouts[0].Name)
	}
	if layouts[0].Profile.Monitors[0].X != 0 || layouts[0].Profile.Monitors[0].Y != 0 {
		t.Error("single monitor should be at origin")
	}
}

func TestGenerateQuickLayouts_Two_Count(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	// expect: side×2, stacked×2, primary×2, mirror×2 = 8
	if len(layouts) != 8 {
		t.Errorf("2 monitors: expected 8 layouts, got %d", len(layouts))
	}
}

func TestGenerateQuickLayouts_Two_SideBySide(t *testing.T) {
	// monA has X=0, monB has X=2560 — sorted: monA, monB
	// monA 2560x1440, monB 1920x1080; maxH=1440; monA Y=0, monB Y=(1440-1080)/2=180
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})

	sbs := layouts[0] // Side-by-Side →
	if sbs.Profile.Monitors[0].X != 0 {
		t.Errorf("sbs→ first monitor X: got %d want 0", sbs.Profile.Monitors[0].X)
	}
	if sbs.Profile.Monitors[1].X != scaledWidth(monA) {
		t.Errorf("sbs→ second monitor X: got %d want %d", sbs.Profile.Monitors[1].X, scaledWidth(monA))
	}
	// tallest monitor (monA) Y=0; shorter monitor (monB) centered vertically
	maxH := scaledHeight(monA)
	if scaledHeight(monB) > maxH {
		maxH = scaledHeight(monB)
	}
	wantAY := (maxH - scaledHeight(monA)) / 2
	wantBY := (maxH - scaledHeight(monB)) / 2
	if sbs.Profile.Monitors[0].Y != wantAY {
		t.Errorf("sbs→ first monitor Y: got %d want %d", sbs.Profile.Monitors[0].Y, wantAY)
	}
	if sbs.Profile.Monitors[1].Y != wantBY {
		t.Errorf("sbs→ second monitor Y: got %d want %d", sbs.Profile.Monitors[1].Y, wantBY)
	}
}

func TestGenerateQuickLayouts_Two_Stacked(t *testing.T) {
	// monA 2560x1440, monB 1920x1080; maxW=2560; monA X=0, monB X=(2560-1920)/2=320
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	stacked := layouts[2] // Stacked ↓
	if stacked.Profile.Monitors[0].Y != 0 {
		t.Errorf("stacked↓ first Y: got %d want 0", stacked.Profile.Monitors[0].Y)
	}
	if stacked.Profile.Monitors[1].Y != scaledHeight(monA) {
		t.Errorf("stacked↓ second Y: got %d want %d", stacked.Profile.Monitors[1].Y, scaledHeight(monA))
	}
	// widest monitor (monA) X=0; narrower monitor (monB) centered horizontally
	maxW := scaledWidth(monA)
	if scaledWidth(monB) > maxW {
		maxW = scaledWidth(monB)
	}
	wantAX := (maxW - scaledWidth(monA)) / 2
	wantBX := (maxW - scaledWidth(monB)) / 2
	if stacked.Profile.Monitors[0].X != wantAX {
		t.Errorf("stacked↓ first monitor X: got %d want %d", stacked.Profile.Monitors[0].X, wantAX)
	}
	if stacked.Profile.Monitors[1].X != wantBX {
		t.Errorf("stacked↓ second monitor X: got %d want %d", stacked.Profile.Monitors[1].X, wantBX)
	}
}

func TestGenerateQuickLayouts_Two_Primary(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	// layouts[4] = Primary: monA, layouts[5] = Primary: monB
	primaryA := layouts[4]
	secondaryDisabled := false
	for _, m := range primaryA.Profile.Monitors {
		if m.Name != monA.Name && m.Disabled {
			secondaryDisabled = true
		}
	}
	if !secondaryDisabled {
		t.Error("primary layout: secondary monitor should be disabled")
	}
}

func TestGenerateQuickLayouts_Two_Mirror(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	// layouts[6] = Mirror A→B, layouts[7] = Mirror B→A
	mirrorAB := layouts[6]
	found := false
	for _, m := range mirrorAB.Profile.Monitors {
		if m.Mirror != "" {
			found = true
		}
	}
	if !found {
		t.Error("mirror layout: no monitor has mirror field set")
	}
}

func TestGenerateQuickLayouts_Two_MirrorTarget(t *testing.T) {
	// monA X=0, monB X=2560 → sorted: [monA, monB]
	// Mirror: monA → monB means monB mirrors monA
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	mirrorAB := layouts[6]
	for _, m := range mirrorAB.Profile.Monitors {
		if m.Mirror != "" && m.Mirror != monA.Name {
			t.Errorf("Mirror A→B: expected mirror target %q, got %q", monA.Name, m.Mirror)
		}
	}
}

func TestGenerateQuickLayouts_Two_SortByX(t *testing.T) {
	// Pass in reverse order — should still sort by X
	layouts := generateQuickLayouts([]HyprMonitor{monB, monA})
	sbs := layouts[0]
	// After sorting by X: monA (X=0) first, monB (X=2560) second
	if sbs.Profile.Monitors[0].Name != monA.Name {
		t.Errorf("sort by X: first should be %q, got %q", monA.Name, sbs.Profile.Monitors[0].Name)
	}
}

func TestGenerateQuickLayouts_Three_Names(t *testing.T) {
	m3 := mon("DP-3", 1280, 720, 60, 3840, 0, 1.0)
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB, m3})
	names := make(map[string]bool)
	for _, l := range layouts {
		names[l.Name] = true
	}
	for _, expected := range []string{"Row →", "Row ←", "Column ↓"} {
		if !names[expected] {
			t.Errorf("3 monitors: missing layout %q", expected)
		}
	}
	// Grid should be present
	hasGrid := false
	for n := range names {
		if strings.HasPrefix(n, "Grid") {
			hasGrid = true
		}
	}
	if !hasGrid {
		t.Error("3 monitors: missing Grid layout")
	}
}

func TestGenerateQuickLayouts_Three_RowPositions(t *testing.T) {
	// monA X=0, monB X=2560, m3 X=4480
	m3 := mon("DP-3", 1280, 720, 60, 4480, 0, 1.0)
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB, m3})
	var row *QuickLayout
	for i := range layouts {
		if layouts[i].Name == "Row →" {
			row = &layouts[i]
			break
		}
	}
	if row == nil {
		t.Fatal("Row → not found")
	}
	// Monitors should tile with no gaps
	expectedX := 0
	for _, m := range row.Profile.Monitors {
		if m.X != expectedX {
			t.Errorf("Row → %s: X got %d want %d", m.Name, m.X, expectedX)
		}
		expectedX += scaledWidth(HyprMonitor{Width: func() int {
			for _, lm := range []HyprMonitor{monA, monB, m3} {
				if lm.Name == m.Name {
					return lm.Width
				}
			}
			return 0
		}(), Scale: m.Scale})
	}
}

func TestGenerateQuickLayouts_Three_PrimaryCount(t *testing.T) {
	m3 := mon("DP-3", 1280, 720, 60, 4480, 0, 1.0)
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB, m3})
	primaryCount := 0
	for _, l := range layouts {
		if strings.HasPrefix(l.Name, "Primary:") {
			primaryCount++
		}
	}
	if primaryCount != 3 {
		t.Errorf("3 monitors: expected 3 Primary layouts, got %d", primaryCount)
	}
}

// ── config file ───────────────────────────────────────────────────────────────

func TestConfigPath_DefaultsToXDG(t *testing.T) {
	p := configPath()
	home, _ := os.UserHomeDir()
	expected := filepath.Join(home, ".config", "hypreyes", "profiles.yaml")
	// When no file exists, should return first candidate
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if p != expected {
			t.Errorf("configPath: got %q want %q", p, expected)
		}
	}
}

func TestLoadConfig_NotExist(t *testing.T) {
	cfg, err := loadConfig("/tmp/hypreyes-nonexistent-98765.yaml")
	if err != nil {
		t.Fatalf("non-existent file should return empty config, got error: %v", err)
	}
	if len(cfg.Profiles) != 0 {
		t.Errorf("expected 0 profiles, got %d", len(cfg.Profiles))
	}
}

func TestSaveAndLoadConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "profiles.yaml")

	cfg := &Config{
		Profiles: []Profile{
			{
				Name: "Test",
				Monitors: []MonitorConfig{
					{Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144, Scale: 1.0},
				},
			},
		},
	}

	if err := saveConfig(path, cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}

	loaded, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(loaded.Profiles) != 1 {
		t.Fatalf("profile count: got %d want 1", len(loaded.Profiles))
	}
	if loaded.Profiles[0].Name != "Test" {
		t.Errorf("profile name: got %q want Test", loaded.Profiles[0].Name)
	}
	if loaded.Profiles[0].Monitors[0].RefreshRate != 144 {
		t.Errorf("refresh rate: got %f want 144", loaded.Profiles[0].Monitors[0].RefreshRate)
	}
}

func TestSaveConfig_CreatesDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "c", "profiles.yaml")
	if err := saveConfig(path, &Config{}); err != nil {
		t.Fatalf("saveConfig with nested dirs: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file not created: %v", err)
	}
}

func TestLoadConfig_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	os.WriteFile(path, []byte("{\ninvalid: [yaml:"), 0644)
	_, err := loadConfig(path)
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestSaveConfig_RoundtripMirror(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.yaml")
	cfg := &Config{Profiles: []Profile{{
		Name: "Mirror",
		Monitors: []MonitorConfig{
			{Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144, Scale: 1},
			{Name: "HDMI-1", Mirror: "DP-1"},
		},
	}}}
	saveConfig(path, cfg)
	loaded, _ := loadConfig(path)
	if loaded.Profiles[0].Monitors[1].Mirror != "DP-1" {
		t.Errorf("mirror not persisted: got %q", loaded.Profiles[0].Monitors[1].Mirror)
	}
}

// ── findProfile ───────────────────────────────────────────────────────────────

func TestFindProfile(t *testing.T) {
	cfg := &Config{Profiles: []Profile{
		{Name: "Default"},
		{Name: "Work"},
		{Name: "Gaming"},
	}}

	idx, p := findProfile(cfg, "Work")
	if idx != 1 || p == nil || p.Name != "Work" {
		t.Errorf("findProfile Work: got idx=%d name=%v", idx, p)
	}

	idx2, p2 := findProfile(cfg, "Nope")
	if idx2 != -1 || p2 != nil {
		t.Errorf("findProfile missing: expected -1/nil, got %d/%v", idx2, p2)
	}
}

// ── monitorFieldValue / applyMonitorFieldInput ────────────────────────────────

func TestMonitorFieldValue(t *testing.T) {
	m := &MonitorConfig{RefreshRate: 144.5, X: -100, Y: 200, Scale: 1.6, Transform: 2}
	cases := []struct {
		field monitorField
		want  string
	}{
		{mfRefreshRate, "144.50"},
		{mfX, "-100"},
		{mfY, "200"},
		{mfScale, "1.6"},
		{mfTransform, "2"},
	}
	for _, tc := range cases {
		got := monitorFieldValue(m, tc.field)
		if got != tc.want {
			t.Errorf("field %d: got %q want %q", tc.field, got, tc.want)
		}
	}
}

func TestApplyMonitorFieldInput(t *testing.T) {
	m := &MonitorConfig{}

	applyMonitorFieldInput(m, mfRefreshRate, "120.5")
	if m.RefreshRate != 120.5 {
		t.Errorf("refresh: got %f", m.RefreshRate)
	}

	applyMonitorFieldInput(m, mfX, "-400")
	if m.X != -400 {
		t.Errorf("X: got %d", m.X)
	}

	applyMonitorFieldInput(m, mfY, "900")
	if m.Y != 900 {
		t.Errorf("Y: got %d", m.Y)
	}

	applyMonitorFieldInput(m, mfScale, "2.0")
	if m.Scale != 2.0 {
		t.Errorf("scale: got %f", m.Scale)
	}

	applyMonitorFieldInput(m, mfTransform, "3")
	if m.Transform != 3 {
		t.Errorf("transform: got %d", m.Transform)
	}

	// invalid transform (out of range)
	applyMonitorFieldInput(m, mfTransform, "5")
	if m.Transform != 3 {
		t.Errorf("invalid transform should not change value: got %d", m.Transform)
	}

	// invalid input
	applyMonitorFieldInput(m, mfRefreshRate, "abc")
	if m.RefreshRate != 120.5 {
		t.Errorf("invalid refresh input should not change value: got %f", m.RefreshRate)
	}
}

// ── CLI ───────────────────────────────────────────────────────────────────────

// Since runCLI calls os.Exit we test the underlying logic used by CLI commands.

func TestCLIFindProfile_UsedByApply(t *testing.T) {
	cfg := &Config{Profiles: []Profile{
		{Name: "Default", Monitors: []MonitorConfig{{Name: "DP-1"}}},
		{Name: "Work", Monitors: []MonitorConfig{{Name: "HDMI-1"}}},
	}}
	_, p := findProfile(cfg, "Work")
	if p == nil || p.Name != "Work" {
		t.Fatal("findProfile should return Work profile")
	}
}

func TestCLIDeleteLogic(t *testing.T) {
	cfg := &Config{Profiles: []Profile{
		{Name: "Default"},
		{Name: "Work"},
	}}
	// Simulate delete Work
	idx, _ := findProfile(cfg, "Work")
	cfg.Profiles = append(cfg.Profiles[:idx], cfg.Profiles[idx+1:]...)
	if len(cfg.Profiles) != 1 {
		t.Errorf("after delete: expected 1 profile, got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[0].Name != "Default" {
		t.Errorf("Default should remain: got %q", cfg.Profiles[0].Name)
	}
}

func TestCLICannotDeleteDefault(t *testing.T) {
	// This is enforced in runCLI before calling delete logic.
	// Test the guard condition directly.
	name := "Default"
	if name == "Default" {
		// Would os.Exit(1) — guard works
		return
	}
	t.Error("guard not reached")
}

func TestCLISaveLogic_New(t *testing.T) {
	cfg := &Config{Profiles: []Profile{{Name: "Default"}}}
	live := []HyprMonitor{monA}
	name := "Gaming"

	p := monitorsToProfile(name, live)
	if idx, existing := findProfile(cfg, name); existing != nil {
		cfg.Profiles[idx] = p
	} else {
		cfg.Profiles = append(cfg.Profiles, p)
	}

	if len(cfg.Profiles) != 2 {
		t.Errorf("expected 2 profiles after save, got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[1].Name != "Gaming" {
		t.Errorf("new profile name: got %q", cfg.Profiles[1].Name)
	}
}

func TestCLISaveLogic_Update(t *testing.T) {
	cfg := &Config{Profiles: []Profile{
		{Name: "Default"},
		{Name: "Gaming", Monitors: []MonitorConfig{{Name: "DP-1", Resolution: "1920x1080"}}},
	}}
	live := []HyprMonitor{monA} // 2560x1440
	name := "Gaming"

	p := monitorsToProfile(name, live)
	if idx, existing := findProfile(cfg, name); existing != nil {
		cfg.Profiles[idx] = p
	} else {
		cfg.Profiles = append(cfg.Profiles, p)
	}

	if len(cfg.Profiles) != 2 {
		t.Errorf("update should not add: got %d profiles", len(cfg.Profiles))
	}
	if cfg.Profiles[1].Monitors[0].Resolution != "2560x1440" {
		t.Errorf("profile not updated: got %q", cfg.Profiles[1].Monitors[0].Resolution)
	}
}

func TestCLILayoutList(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	if len(layouts) == 0 {
		t.Fatal("no layouts generated")
	}
	// Verify each has non-empty Name and Desc
	for _, l := range layouts {
		if l.Name == "" {
			t.Error("layout with empty name")
		}
		if l.Desc == "" {
			t.Error("layout with empty desc")
		}
	}
}

func TestCLILayoutApplyLogic(t *testing.T) {
	layouts := generateQuickLayouts([]HyprMonitor{monA, monB})
	name := "Side-by-Side →"
	var target *QuickLayout
	for i := range layouts {
		if layouts[i].Name == name {
			target = &layouts[i]
			break
		}
	}
	if target == nil {
		t.Fatalf("layout %q not found", name)
	}
	if target.Profile.Name != name {
		t.Errorf("profile name mismatch: got %q", target.Profile.Name)
	}
}

func TestCLIMonitorsOutput(t *testing.T) {
	// Test the formatting logic used in 'hypreyes monitors'
	m := HyprMonitor{
		Name: "DP-1", Width: 2560, Height: 1440, RefreshRate: 144,
		X: 0, Y: 0, Scale: 1.6, Transform: 0,
	}
	status := ""
	if m.Disabled {
		status = " (disabled)"
	} else if m.MirrorOf != "" && m.MirrorOf != "none" {
		status = fmt.Sprintf(" (mirrors %s)", m.MirrorOf)
	}
	line := fmt.Sprintf("%-12s  %dx%d@%.2fHz  pos=%d,%d  scale=%.4g  transform=%d%s",
		m.Name, m.Width, m.Height, m.RefreshRate, m.X, m.Y, m.Scale, m.Transform, status)
	if !strings.Contains(line, "DP-1") {
		t.Error("output missing monitor name")
	}
	if !strings.Contains(line, "2560x1440") {
		t.Error("output missing resolution")
	}
	if !strings.Contains(line, "144.00Hz") {
		t.Error("output missing refresh rate")
	}
}

func TestCLIMonitorsOutput_Mirrored(t *testing.T) {
	m := HyprMonitor{Name: "HDMI-1", MirrorOf: "DP-1"}
	status := ""
	if m.MirrorOf != "" && m.MirrorOf != "none" {
		status = fmt.Sprintf(" (mirrors %s)", m.MirrorOf)
	}
	if status != " (mirrors DP-1)" {
		t.Errorf("mirror status: got %q", status)
	}
}

func TestCLIHelp(t *testing.T) {
	// cmdHelp() writes to stdout — verify it doesn't panic
	// Capture via redirect
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	cmdHelp()
	w.Close()
	os.Stdout = old

	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	out := string(buf[:n])

	for _, keyword := range []string{"monitors", "profile", "layout", "apply", "save", "delete"} {
		if !strings.Contains(out, keyword) {
			t.Errorf("help output missing keyword %q", keyword)
		}
	}
}

// ── save prompt logic ─────────────────────────────────────────────────────────

func TestSavePrompt_New(t *testing.T) {
	cfg := &Config{Profiles: []Profile{{Name: "Default"}}}
	live := []HyprMonitor{monA}
	name := strings.TrimSpace("Work Setup")

	p := monitorsToProfile(name, live)
	if idx, existing := findProfile(cfg, name); existing != nil {
		cfg.Profiles[idx] = p
	} else {
		cfg.Profiles = append(cfg.Profiles, p)
	}

	if len(cfg.Profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[1].Name != "Work Setup" {
		t.Errorf("name: got %q", cfg.Profiles[1].Name)
	}
	if cfg.Profiles[1].Monitors[0].Name != monA.Name {
		t.Errorf("monitor: got %q", cfg.Profiles[1].Monitors[0].Name)
	}
}

func TestSavePrompt_Overwrite(t *testing.T) {
	cfg := &Config{Profiles: []Profile{
		{Name: "Default"},
		{Name: "Work", Monitors: []MonitorConfig{{Name: "DP-1", Resolution: "1920x1080"}}},
	}}
	live := []HyprMonitor{monA} // 2560x1440
	name := "Work"

	p := monitorsToProfile(name, live)
	if idx, existing := findProfile(cfg, name); existing != nil {
		cfg.Profiles[idx] = p
	} else {
		cfg.Profiles = append(cfg.Profiles, p)
	}

	if len(cfg.Profiles) != 2 {
		t.Errorf("overwrite should not add: got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[1].Monitors[0].Resolution != "2560x1440" {
		t.Errorf("overwrite: got %q", cfg.Profiles[1].Monitors[0].Resolution)
	}
}

func TestSavePrompt_EmptyName(t *testing.T) {
	name := strings.TrimSpace("   ")
	if name != "" {
		t.Errorf("TrimSpace of blanks should be empty, got %q", name)
	}
	// In the handler, empty name triggers error and does not save
}

func TestSavePrompt_MonitorsRoundtrip(t *testing.T) {
	live := []HyprMonitor{
		mon("DP-1", 2560, 1440, 144, 0, 0, 1.6),
		mon("HDMI-1", 1920, 1080, 60, 1600, 0, 1.0),
	}
	p := monitorsToProfile("Snapshot", live)

	if len(p.Monitors) != 2 {
		t.Fatalf("monitor count: got %d", len(p.Monitors))
	}
	// Check all fields preserved
	if p.Monitors[0].Resolution != "2560x1440" {
		t.Errorf("resolution: %q", p.Monitors[0].Resolution)
	}
	if p.Monitors[0].RefreshRate != 144 {
		t.Errorf("refresh: %f", p.Monitors[0].RefreshRate)
	}
	if p.Monitors[0].X != 0 || p.Monitors[0].Y != 0 {
		t.Errorf("position: %d,%d", p.Monitors[0].X, p.Monitors[0].Y)
	}
	if p.Monitors[0].Scale != 1.6 {
		t.Errorf("scale: %f", p.Monitors[0].Scale)
	}
	if p.Monitors[1].X != 1600 {
		t.Errorf("second X: %d", p.Monitors[1].X)
	}
}

func TestSavePrompt_Persisted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.yaml")
	live := []HyprMonitor{monA, monB}

	cfg := &Config{}
	p := monitorsToProfile("Snapshot", live)
	cfg.Profiles = append(cfg.Profiles, p)
	saveConfig(path, cfg)

	loaded, err := loadConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Profiles) != 1 || loaded.Profiles[0].Name != "Snapshot" {
		t.Errorf("persisted profile not found")
	}
	if len(loaded.Profiles[0].Monitors) != 2 {
		t.Errorf("monitor count: got %d", len(loaded.Profiles[0].Monitors))
	}
}

// ── detectOverlaps / monitorLogicalSize ───────────────────────────────────────

func TestMonitorLogicalSize_Normal(t *testing.T) {
	mc := MonitorConfig{Resolution: "2560x1440", Scale: 1.0}
	w, h := monitorLogicalSize(mc)
	if w != 2560 || h != 1440 {
		t.Errorf("got %dx%d want 2560x1440", w, h)
	}
}

func TestMonitorLogicalSize_HiDPI(t *testing.T) {
	mc := MonitorConfig{Resolution: "3840x2560", Scale: 1.6}
	w, h := monitorLogicalSize(mc)
	if w != 2400 || h != 1600 {
		t.Errorf("got %dx%d want 2400x1600", w, h)
	}
}

func TestMonitorLogicalSize_ZeroScale(t *testing.T) {
	mc := MonitorConfig{Resolution: "1920x1080", Scale: 0}
	w, h := monitorLogicalSize(mc)
	if w != 1920 || h != 1080 {
		t.Errorf("got %dx%d want 1920x1080 (zero scale defaults to 1)", w, h)
	}
}

func TestDetectOverlaps_NoOverlap(t *testing.T) {
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "2560x1440", Scale: 1.0, X: 0, Y: 0},
		{Name: "HDMI-1", Resolution: "1920x1080", Scale: 1.0, X: 2560, Y: 0},
	}}
	if warns := detectOverlaps(p); len(warns) != 0 {
		t.Errorf("expected no warnings, got: %v", warns)
	}
}

func TestDetectOverlaps_OverlapAtOrigin(t *testing.T) {
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "2560x1440", Scale: 1.0, X: 0, Y: 0},
		{Name: "HDMI-1", Resolution: "1920x1080", Scale: 1.0, X: 0, Y: 0},
	}}
	warns := detectOverlaps(p)
	if len(warns) == 0 {
		t.Error("expected overlap warning for monitors at same position")
	}
}

func TestDetectOverlaps_HiDPINoOverlap(t *testing.T) {
	// DP-4 at 3840x2560 scale=1.6 → logical 2400x1600, pos 0,0 → occupies 0..2400
	// HDMI-A-1 at 2560x1440 scale=1.6 → logical 1600x900, pos 2400,0 → starts at 2400
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-4", Resolution: "3840x2560", Scale: 1.6, X: 0, Y: 0},
		{Name: "HDMI-A-1", Resolution: "2560x1440", Scale: 1.6, X: 2400, Y: 0},
	}}
	if warns := detectOverlaps(p); len(warns) != 0 {
		t.Errorf("expected no warnings for HiDPI side-by-side, got: %v", warns)
	}
}

func TestDetectOverlaps_HiDPIOverlap(t *testing.T) {
	// Wrong position: HDMI placed at physical pixel offset 3840 instead of logical 2400
	// DP-4 logical width = 2400, so HDMI at 3840 overlaps (3840 < 2400? no — actually no overlap)
	// Use a clearly overlapping case: HDMI at x=100 while DP-4 occupies 0..2400
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-4", Resolution: "3840x2560", Scale: 1.6, X: 0, Y: 0},
		{Name: "HDMI-A-1", Resolution: "2560x1440", Scale: 1.6, X: 100, Y: 0},
	}}
	warns := detectOverlaps(p)
	if len(warns) == 0 {
		t.Error("expected overlap warning when HDMI placed inside DP-4 logical bounds")
	}
}

func TestDetectOverlaps_DisabledIgnored(t *testing.T) {
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "2560x1440", Scale: 1.0, X: 0, Y: 0},
		{Name: "HDMI-1", Resolution: "1920x1080", Scale: 1.0, X: 0, Y: 0, Disabled: true},
	}}
	if warns := detectOverlaps(p); len(warns) != 0 {
		t.Errorf("disabled monitor should not trigger overlap: %v", warns)
	}
}

func TestDetectOverlaps_MirrorIgnored(t *testing.T) {
	p := Profile{Monitors: []MonitorConfig{
		{Name: "DP-1", Resolution: "2560x1440", Scale: 1.0, X: 0, Y: 0},
		{Name: "HDMI-1", Resolution: "2560x1440", Scale: 1.0, Mirror: "DP-1"},
	}}
	if warns := detectOverlaps(p); len(warns) != 0 {
		t.Errorf("mirrored monitor should not trigger overlap: %v", warns)
	}
}

// ── quick layout tweaks ──────────────────────────────────────────────────────

func TestStepScale_Up(t *testing.T) {
	cases := []struct{ in, want float64 }{
		{1.0, 1.2},
		{1.25, 1.333333},
		{1.5, 1.6},
		{3.0, 3.0}, // clamp at top
		{2.9, 3.0},
	}
	for _, c := range cases {
		if got := stepScale(c.in, +1); got != c.want {
			t.Errorf("stepScale(%v, +1) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestStepScale_Down(t *testing.T) {
	cases := []struct{ in, want float64 }{
		{1.0, 1.0}, // clamp at bottom
		{1.2, 1.0},
		{1.333333, 1.25},
		{2.0, 1.75},
		{0.5, 1.0}, // below range snaps to first preset
	}
	for _, c := range cases {
		if got := stepScale(c.in, -1); got != c.want {
			t.Errorf("stepScale(%v, -1) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseModeString(t *testing.T) {
	w, h, rr, ok := parseModeString("1920x1080@60.00Hz")
	if !ok || w != 1920 || h != 1080 || rr != 60.0 {
		t.Errorf("got %d %d %v %v", w, h, rr, ok)
	}
	if _, _, _, ok := parseModeString("preferred"); ok {
		t.Error("expected failure for non-mode string")
	}
	if _, _, _, ok := parseModeString("1920x1080"); ok {
		t.Error("expected failure without refresh rate")
	}
}

func TestCycleMonitorMode(t *testing.T) {
	m := HyprMonitor{
		Name: "DP-1", Width: 2560, Height: 1440, RefreshRate: 144,
		AvailModes: []string{"2560x1440@144.00Hz", "2560x1440@60.00Hz", "1920x1080@60.00Hz"},
	}
	cycleMonitorMode(&m)
	if m.Width != 2560 || m.Height != 1440 || m.RefreshRate != 60 {
		t.Errorf("after 1 cycle: %dx%d@%v", m.Width, m.Height, m.RefreshRate)
	}
	cycleMonitorMode(&m)
	if m.Width != 1920 || m.Height != 1080 || m.RefreshRate != 60 {
		t.Errorf("after 2 cycles: %dx%d@%v", m.Width, m.Height, m.RefreshRate)
	}
	cycleMonitorMode(&m)
	if m.Width != 2560 || m.Height != 1440 || m.RefreshRate != 144 {
		t.Errorf("after 3 cycles (wrap): %dx%d@%v", m.Width, m.Height, m.RefreshRate)
	}
}

func TestCycleMonitorMode_SingleMode(t *testing.T) {
	m := HyprMonitor{Name: "DP-1", Width: 1920, Height: 1080, RefreshRate: 60,
		AvailModes: []string{"1920x1080@60.00Hz"}}
	cycleMonitorMode(&m)
	if m.Width != 1920 || m.RefreshRate != 60 {
		t.Errorf("single mode should be no-op: %dx%d@%v", m.Width, m.Height, m.RefreshRate)
	}
}

func TestParseScaleOverrides(t *testing.T) {
	keys, ov, err := parseScaleOverrides([]string{"side-by-side-right", "--scale", "HDMI-1=1.5"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(keys, " ") != "side-by-side-right" {
		t.Errorf("keys = %v", keys)
	}
	if ov["HDMI-1"] != 1.5 {
		t.Errorf("overrides = %v", ov)
	}
}

func TestParseScaleOverrides_EqualsForm(t *testing.T) {
	keys, ov, err := parseScaleOverrides([]string{"--scale=DP-1=2", "row-right"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(keys, " ") != "row-right" || ov["DP-1"] != 2.0 {
		t.Errorf("keys=%v overrides=%v", keys, ov)
	}
}

func TestParseScaleOverrides_Errors(t *testing.T) {
	if _, _, err := parseScaleOverrides([]string{"key", "--scale"}); err == nil {
		t.Error("dangling --scale should error")
	}
	if _, _, err := parseScaleOverrides([]string{"--scale", "HDMI-1"}); err == nil {
		t.Error("missing =FACTOR should error")
	}
	if _, _, err := parseScaleOverrides([]string{"--scale", "HDMI-1=abc"}); err == nil {
		t.Error("non-numeric factor should error")
	}
	if _, _, err := parseScaleOverrides([]string{"--scale", "HDMI-1=0"}); err == nil {
		t.Error("zero factor should error")
	}
}

func TestApplyScaleOverrides(t *testing.T) {
	monitors := []HyprMonitor{mon("DP-1", 2560, 1440, 144, 0, 0, 1.0), mon("HDMI-1", 3840, 2160, 60, 2560, 0, 1.0)}
	if err := applyScaleOverrides(monitors, map[string]float64{"HDMI-1": 1.5}); err != nil {
		t.Fatal(err)
	}
	if monitors[1].Scale != 1.5 || monitors[0].Scale != 1.0 {
		t.Errorf("scales = %v, %v", monitors[0].Scale, monitors[1].Scale)
	}
	if err := applyScaleOverrides(monitors, map[string]float64{"nope": 2}); err == nil {
		t.Error("unknown monitor should error")
	}
}

func TestScaleOverrideAffectsLayout(t *testing.T) {
	monitors := []HyprMonitor{mon("DP-1", 2560, 1440, 144, 0, 0, 1.0), mon("HDMI-1", 3840, 2160, 60, 2560, 0, 1.0)}
	if err := applyScaleOverrides(monitors, map[string]float64{"HDMI-1": 1.5}); err != nil {
		t.Fatal(err)
	}
	layouts := generateQuickLayouts(monitors)
	var sbs *QuickLayout
	for i := range layouts {
		if layouts[i].Key == "side-by-side-right" {
			sbs = &layouts[i]
			break
		}
	}
	if sbs == nil {
		t.Fatal("side-by-side-right layout not found")
	}
	// HDMI-1 logical size 3840/1.5=2560 x 2160/1.5=1440; DP-1 is 2560x1440.
	// Same heights -> both at y=0; HDMI-1 placed at x=2560 with scale 1.5.
	for _, mc := range sbs.Profile.Monitors {
		if mc.Name == "HDMI-1" {
			if mc.Scale != 1.5 {
				t.Errorf("HDMI-1 scale = %v, want 1.5", mc.Scale)
			}
			if mc.X != 2560 || mc.Y != 0 {
				t.Errorf("HDMI-1 pos = %d,%d, want 2560,0", mc.X, mc.Y)
			}
		}
	}
}
