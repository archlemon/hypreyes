package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// These tests exercise model state transitions only. Nothing here calls
// applyProfile or hyprctl, so running the suite never touches the display.

func testModel(profiles ...Profile) model {
	live := []HyprMonitor{
		{Name: "DP-1", Width: 2560, Height: 1440, RefreshRate: 144, X: 0, Y: 0, Scale: 1,
			AvailModes: []string{"2560x1440@144.00Hz", "1920x1080@60.00Hz"}},
		{Name: "HDMI-A-1", Width: 1920, Height: 1080, RefreshRate: 60, X: 2560, Y: 0, Scale: 1,
			AvailModes: []string{"1920x1080@60.00Hz"}},
	}
	cfg := &Config{Profiles: profiles}
	m := initialModel(cfg, "/tmp/does-not-exist/profiles.yaml", live)
	m.width, m.height = 100, 40
	return m
}

func k(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// send feeds a sequence of keys and returns the resulting model.
func send(m model, keys ...string) model {
	var tm tea.Model = m
	for _, s := range keys {
		tm, _ = tm.(model).Update(k(s))
	}
	return tm.(model)
}

func sampleProfiles() []Profile {
	return []Profile{
		{Name: "Default", Monitors: []MonitorConfig{
			{Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144, Scale: 1},
		}},
		{Name: "Desk Dual", Monitors: []MonitorConfig{
			{Name: "DP-1", Resolution: "2560x1440", RefreshRate: 144, Scale: 1},
			{Name: "HDMI-A-1", Resolution: "1920x1080", RefreshRate: 60, X: 2560, Scale: 1},
		}},
		{Name: "Presentation", Monitors: []MonitorConfig{
			{Name: "DP-1", Resolution: "1920x1080", RefreshRate: 60, Scale: 1},
		}},
	}
}

// ── filtering ────────────────────────────────────────────────────────────────

func TestFilterProfiles_MatchesSubstring(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "/", "desk")
	got, idx := m.filteredProfiles()
	if len(got) != 1 || got[0].Name != "Desk Dual" {
		t.Fatalf("expected only Desk Dual, got %v", names(got))
	}
	if idx[0] != 1 {
		t.Fatalf("expected real index 1, got %d", idx[0])
	}
}

func TestFilterProfiles_CaseInsensitive(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "/", "P", "R", "E")
	got, _ := m.filteredProfiles()
	if len(got) != 1 || got[0].Name != "Presentation" {
		t.Fatalf("expected Presentation, got %v", names(got))
	}
}

func TestFilterProfiles_EscClearsFilter(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "/", "desk")
	m = send(m, "esc")
	if m.filtering {
		t.Fatal("esc should leave filter mode")
	}
	if got, _ := m.filteredProfiles(); len(got) != 3 {
		t.Fatalf("filter should be cleared, got %v", names(got))
	}
}

func TestFilterProfiles_EnterKeepsFilterAndExitsInput(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "/", "desk", "enter")
	if m.filtering {
		t.Fatal("enter should leave filter input")
	}
	if got, _ := m.filteredProfiles(); len(got) != 1 {
		t.Fatalf("enter should keep the filter applied, got %v", names(got))
	}
}

// Deleting a filtered profile must remove the profile the user sees, not the
// one at the same index in the unfiltered list.
func TestFilterProfiles_DeleteHitsCorrectEntry(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.cfgPath = t.TempDir() + "/profiles.yaml"
	m = send(m, "/", "desk", "enter")
	m = send(m, "d")

	for _, p := range m.cfg.Profiles {
		if p.Name == "Desk Dual" {
			t.Fatalf("Desk Dual should have been deleted, have %v", names(m.cfg.Profiles))
		}
	}
	if len(m.cfg.Profiles) != 2 {
		t.Fatalf("expected 2 remaining profiles, got %v", names(m.cfg.Profiles))
	}
}

// Editing a filtered profile must target the same entry the cursor shows.
func TestFilterProfiles_EditHitsCorrectEntry(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "/", "pres", "enter", "e")
	if m.screen != screenEditProfile {
		t.Fatalf("expected edit screen, got %v", m.screen)
	}
	if m.editIdx != 2 {
		t.Fatalf("expected editIdx 2 (Presentation), got %d", m.editIdx)
	}
	if m.editProfile.Name != "Presentation" {
		t.Fatalf("expected to edit Presentation, got %q", m.editProfile.Name)
	}
}

func TestFilterProfiles_CursorClampedOnNarrowing(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m = send(m, "down", "down") // cursor at index 2
	m = send(m, "/", "desk")    // only one match remains
	got, _ := m.filteredProfiles()
	if m.profileCursor >= len(got) {
		t.Fatalf("cursor %d out of range for %d visible profiles", m.profileCursor, len(got))
	}
}

func TestFilterLayouts_MatchesKeyAndName(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	m.filterInput.SetValue("mirror")
	got := m.filteredLayouts()
	if len(got) == 0 {
		t.Fatal("expected mirror layouts to match")
	}
	for _, l := range got {
		if !strings.Contains(strings.ToLower(l.Name), "mirror") &&
			!strings.Contains(strings.ToLower(l.Key), "mirror") &&
			!strings.Contains(strings.ToLower(l.Desc), "mirror") {
			t.Fatalf("unexpected layout in filter results: %q", l.Name)
		}
	}
}

// ── navigation ───────────────────────────────────────────────────────────────

func TestProfileCursor_ClampsAtBounds(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "up", "up", "up")
	if m.profileCursor != 0 {
		t.Fatalf("cursor should clamp at 0, got %d", m.profileCursor)
	}
	m = send(m, "down", "down", "down", "down", "down")
	if m.profileCursor != 2 {
		t.Fatalf("cursor should clamp at 2, got %d", m.profileCursor)
	}
}

func TestProfileCursor_HomeAndEnd(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "G")
	if m.profileCursor != 2 {
		t.Fatalf("G should jump to last, got %d", m.profileCursor)
	}
	m = send(m, "g")
	if m.profileCursor != 0 {
		t.Fatalf("g should jump to first, got %d", m.profileCursor)
	}
}

func TestEmptyProfileList_ApplyIsNoop(t *testing.T) {
	m := send(testModel(), "enter")
	if m.screen != screenProfiles {
		t.Fatalf("apply with no profiles should stay put, got %v", m.screen)
	}
	if m.applying {
		t.Fatal("apply with no profiles must not start an apply")
	}
}

func TestHelpToggle(t *testing.T) {
	m := send(testModel(sampleProfiles()...), "?")
	if !m.showHelp {
		t.Fatal("? should show full help")
	}
	m = send(m, "?")
	if m.showHelp {
		t.Fatal("? should toggle full help off")
	}
}

// ── name entry ───────────────────────────────────────────────────────────────

// The old hand-rolled input dropped keys like "q" and "j" into navigation.
// With a real textinput they must land in the field instead.
func TestNewProfile_NameAcceptsNavigationLetters(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenEditProfile
	m.editIdx = -1
	m.editField = fieldName
	m.nameInput.Focus()

	m = send(m, "j", "q", "k", "n", "s")
	if got := m.nameInput.Value(); got != "jqkns" {
		t.Fatalf("expected navigation letters to be typed, got %q", got)
	}
	if m.screen != screenEditProfile {
		t.Fatalf("typing should not change screen, got %v", m.screen)
	}
}

func TestEditProfile_EmptyNameRejected(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenEditProfile
	m.editIdx = -1
	m.editProfile = Profile{Name: ""}
	m.editField = fieldName
	m.nameInput.SetValue("   ")
	m.nameInput.Focus()

	m = send(m, "ctrl+s")
	if m.err == "" {
		t.Fatal("expected an error for a blank profile name")
	}
	if len(m.cfg.Profiles) != 3 {
		t.Fatalf("blank-named profile must not be saved, got %v", names(m.cfg.Profiles))
	}
}

func TestEditProfile_NameTrimmedOnSave(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.cfgPath = t.TempDir() + "/profiles.yaml"
	m.screen = screenEditProfile
	m.editIdx = -1
	m.editField = fieldName
	m.nameInput.SetValue("  Padded Name  ")
	m.nameInput.Focus()

	m = send(m, "ctrl+s")
	if m.err != "" {
		t.Fatalf("unexpected error: %s", m.err)
	}
	last := m.cfg.Profiles[len(m.cfg.Profiles)-1]
	if last.Name != "Padded Name" {
		t.Fatalf("expected trimmed name, got %q", last.Name)
	}
}

func TestSavePrompt_EmptyNameRejected(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenSavePrompt
	m.saveLive = m.liveMonitors
	m.saveInput.SetValue("")

	m = send(m, "enter")
	if m.err == "" {
		t.Fatal("expected an error for an empty name")
	}
	if m.screen != screenSavePrompt {
		t.Fatal("should stay on the save prompt after a rejected name")
	}
}

// ── monitor field validation ─────────────────────────────────────────────────

func TestApplyMonitorFieldInput_RejectsGarbage(t *testing.T) {
	cases := []struct {
		field monitorField
		input string
	}{
		{mfRefreshRate, "abc"},
		{mfRefreshRate, "-60"},
		{mfRefreshRate, "0"},
		{mfX, "1.5"},
		{mfY, "y"},
		{mfScale, "0"},
		{mfScale, "-1"},
		{mfScale, "big"},
		{mfTransform, "4"},
		{mfTransform, "-1"},
	}
	for _, c := range cases {
		mon := MonitorConfig{Resolution: "1920x1080", RefreshRate: 60, X: 1, Y: 2, Scale: 1, Transform: 0}
		before := mon
		if applyMonitorFieldInput(&mon, c.field, c.input) {
			t.Errorf("field %v should reject %q", c.field, c.input)
		}
		if mon != before {
			t.Errorf("field %v: rejected input %q must not mutate the monitor", c.field, c.input)
		}
	}
}

func TestApplyMonitorFieldInput_AcceptsValid(t *testing.T) {
	mon := MonitorConfig{Resolution: "1920x1080", RefreshRate: 60, Scale: 1}
	if !applyMonitorFieldInput(&mon, mfX, " -1920 ") {
		t.Fatal("negative X is valid and should be accepted")
	}
	if mon.X != -1920 {
		t.Fatalf("expected X -1920, got %d", mon.X)
	}
	if !applyMonitorFieldInput(&mon, mfScale, "1.25") {
		t.Fatal("1.25 is a valid scale")
	}
	if mon.Scale != 1.25 {
		t.Fatalf("expected scale 1.25, got %v", mon.Scale)
	}
	if !applyMonitorFieldInput(&mon, mfTransform, "3") {
		t.Fatal("transform 3 is valid")
	}
	if mon.Transform != 3 {
		t.Fatalf("expected transform 3, got %d", mon.Transform)
	}
}

func TestEditMonitor_InvalidInputSurfacesError(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenEditMonitor
	m.editProfile = cloneProfile(m.cfg.Profiles[1])
	m.editMonIdx = 0
	m.monField = mfScale
	m.monEditing = true
	m.monInput.SetValue("nonsense")

	m = send(m, "enter")
	if m.err == "" {
		t.Fatal("expected an error message for an invalid scale")
	}
	if !m.monEditing {
		t.Fatal("should stay in edit mode so the value can be corrected")
	}
}

func TestEditMonitor_DisabledToggle(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenEditMonitor
	m.editProfile = cloneProfile(m.cfg.Profiles[1])
	m.editMonIdx = 0
	m.monField = mfDisabled

	m = send(m, " ")
	if !m.editProfile.Monitors[0].Disabled {
		t.Fatal("space should toggle disabled on")
	}
	m = send(m, " ")
	if m.editProfile.Monitors[0].Disabled {
		t.Fatal("space should toggle disabled off again")
	}
}

func TestEditMonitor_ModeListChangesResolution(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenEditMonitor
	m.editProfile = cloneProfile(m.cfg.Profiles[1])
	m.editMonIdx = 0
	m.monField = mfResolution
	m.modeList = []string{"2560x1440@144.00Hz", "1920x1080@60.00Hz"}
	m.modeCursor = 0

	m = send(m, "down")
	if got := m.editProfile.Monitors[0].Resolution; got != "1920x1080" {
		t.Fatalf("expected resolution to follow the mode list, got %q", got)
	}
	if got := m.editProfile.Monitors[0].RefreshRate; got != 60 {
		t.Fatalf("expected refresh rate 60, got %v", got)
	}
}

// ── quick layouts ────────────────────────────────────────────────────────────

func TestQuickLayouts_ScaleStepRegenerates(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	m.quickMonCursor = 0

	before := m.liveMonitors[0].Scale
	m = send(m, "+")
	if m.liveMonitors[0].Scale <= before {
		t.Fatalf("+ should raise the scale, got %v", m.liveMonitors[0].Scale)
	}
	// Layouts must reflect the new logical size.
	for _, l := range m.quickLayouts {
		if l.Name == "Side-by-Side →" {
			second := l.Profile.Monitors[1]
			if second.X != scaledWidth(m.liveMonitors[0]) {
				t.Fatalf("layout not regenerated for new scale: X=%d want %d",
					second.X, scaledWidth(m.liveMonitors[0]))
			}
		}
	}
}

func TestQuickLayouts_TypedScaleRejectsInvalid(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	m.quickScaleEdit = true
	m.quickScaleInput.SetValue("-2")

	m = send(m, "enter")
	if m.err == "" {
		t.Fatal("expected an error for a negative scale")
	}
	if m.liveMonitors[0].Scale != 1 {
		t.Fatalf("scale should be unchanged, got %v", m.liveMonitors[0].Scale)
	}
}

func TestQuickLayouts_TypedScaleAccepts(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	m.quickMonCursor = 1
	m.quickScaleEdit = true
	m.quickScaleInput.SetValue("1.5")

	m = send(m, "enter")
	if m.err != "" {
		t.Fatalf("unexpected error: %s", m.err)
	}
	if m.liveMonitors[1].Scale != 1.5 {
		t.Fatalf("expected scale 1.5, got %v", m.liveMonitors[1].Scale)
	}
	if m.quickScaleEdit {
		t.Fatal("should leave scale-entry mode after a valid value")
	}
}

func TestQuickLayouts_TabCyclesMonitors(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)

	m = send(m, "tab")
	if m.quickMonCursor != 1 {
		t.Fatalf("tab should move to monitor 1, got %d", m.quickMonCursor)
	}
	m = send(m, "tab")
	if m.quickMonCursor != 0 {
		t.Fatalf("tab should wrap to monitor 0, got %d", m.quickMonCursor)
	}
}

func TestQuickLayouts_EscReturnsToProfiles(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenQuickLayouts
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)

	m = send(m, "esc")
	if m.screen != screenProfiles {
		t.Fatalf("esc should return to the profile list, got %v", m.screen)
	}
}

// ── confirm screen and auto-revert ───────────────────────────────────────────

func TestConfirm_TickCountsDown(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenConfirm
	prev := sampleProfiles()[0]
	m.prevProfile = &prev
	m.confirmUntil = time.Now().Add(10 * time.Second)

	tm, _ := m.Update(confirmTickMsg(time.Now()))
	got := tm.(model)
	if got.confirmLeft <= 0 || got.confirmLeft > 10 {
		t.Fatalf("expected a countdown between 1 and 10, got %d", got.confirmLeft)
	}
	if got.screen != screenConfirm {
		t.Fatal("a tick with time remaining must not leave the confirm screen")
	}
}

// A tick that arrives after the user already left the confirm screen must not
// trigger a revert — that would undo a layout the user chose to keep.
func TestConfirm_StaleTickIgnored(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenProfiles
	prev := sampleProfiles()[0]
	m.prevProfile = &prev
	m.confirmUntil = time.Now().Add(-time.Minute) // already expired

	tm, cmd := m.Update(confirmTickMsg(time.Now()))
	got := tm.(model)
	if got.applying {
		t.Fatal("a stale tick must not start a revert")
	}
	if cmd != nil {
		t.Fatal("a stale tick must not schedule more work")
	}
}

func TestConfirm_KeepClearsTimer(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenConfirm
	m.appliedName = "Desk Dual"
	prev := sampleProfiles()[0]
	m.prevProfile = &prev
	m.confirmUntil = time.Now().Add(10 * time.Second)

	m = send(m, "y")
	if m.screen != screenProfiles {
		t.Fatalf("y should return to the profile list, got %v", m.screen)
	}
	if !m.confirmUntil.IsZero() {
		t.Fatal("keeping a layout should clear the auto-revert deadline")
	}
	if m.applying {
		t.Fatal("keeping a layout must not trigger an apply")
	}
}

func TestConfirm_ToggleSelection(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenConfirm
	if m.confirmYes {
		t.Fatal("revert should be the default selection")
	}
	m = send(m, "tab")
	if !m.confirmYes {
		t.Fatal("tab should move the selection to Keep")
	}
	m = send(m, "left")
	if m.confirmYes {
		t.Fatal("left should move the selection back to Revert")
	}
}

func TestConfirm_NoPrevProfileDoesNotApply(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenConfirm
	m.prevProfile = nil

	m = send(m, "n")
	if m.applying {
		t.Fatal("with nothing to revert to, no apply should be started")
	}
	if m.screen != screenProfiles {
		t.Fatalf("expected to return to the profile list, got %v", m.screen)
	}
}

func TestConfirm_DefaultsToRevertOnEnter(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenConfirm
	m.prevProfile = nil
	m.confirmYes = false

	m = send(m, "enter")
	// With no previous profile the revert is a no-op, but the important part is
	// that enter did not silently accept the layout.
	if m.screen != screenProfiles {
		t.Fatalf("expected to leave the confirm screen, got %v", m.screen)
	}
	if m.status == "Applied: " {
		t.Fatal("enter on the Revert button must not report the layout as applied")
	}
}

// ── async apply guard ────────────────────────────────────────────────────────

func TestKeysIgnoredWhileApplying(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.applying = true
	before := m.profileCursor

	m = send(m, "down", "down", "n", "d")
	if m.profileCursor != before {
		t.Fatal("keys must be ignored while an apply is in flight")
	}
	if m.screen != screenProfiles {
		t.Fatalf("screen must not change while applying, got %v", m.screen)
	}
}

func TestApplyDone_ErrorReturnsToPreviousScreen(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.screen = screenProfiles
	m.prevScreen = screenQuickLayouts
	m.applying = true

	tm, _ := m.Update(applyDoneMsg{name: "Desk Dual", err: errString("hyprctl: no such monitor")})
	got := tm.(model)
	if got.applying {
		t.Fatal("apply should be finished")
	}
	if got.err == "" {
		t.Fatal("the error should be surfaced to the user")
	}
	if got.screen != screenQuickLayouts {
		t.Fatalf("a failed apply should return to the originating screen, got %v", got.screen)
	}
}

func TestApplyDone_SuccessEntersConfirmWithTimer(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.applying = true
	prev := sampleProfiles()[0]

	tm, cmd := m.Update(applyDoneMsg{name: "Desk Dual", prev: &prev})
	got := tm.(model)
	if got.screen != screenConfirm {
		t.Fatalf("a successful apply should ask for confirmation, got %v", got.screen)
	}
	if got.confirmUntil.IsZero() {
		t.Fatal("the auto-revert deadline should be armed")
	}
	if got.confirmYes {
		t.Fatal("Revert must be the default so a broken layout is undone by inaction")
	}
	if cmd == nil {
		t.Fatal("the countdown tick should be scheduled")
	}
}

func TestApplyDone_WarningsSurfaced(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.applying = true
	prev := sampleProfiles()[0]

	tm, _ := m.Update(applyDoneMsg{
		name:     "Overlapping",
		prev:     &prev,
		warnings: []string{"DP-1 and HDMI-A-1 overlap (check positions/scale)"},
	})
	got := tm.(model)
	if !strings.Contains(got.warning, "overlap") {
		t.Fatalf("overlap warnings should reach the user, got %q", got.warning)
	}
}

// ── status lifecycle ─────────────────────────────────────────────────────────

func TestStatusExpires(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.setStatus("Saved: thing")
	if m.status == "" {
		t.Fatal("status should be set")
	}
	tm, _ := m.Update(statusExpireMsg{id: statusSeq})
	if got := tm.(model); got.status != "" {
		t.Fatalf("matching expiry should clear the status, got %q", got.status)
	}
}

func TestStatusExpiry_StaleIDIgnored(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.setStatus("newer message")
	tm, _ := m.Update(statusExpireMsg{id: statusSeq - 1})
	if got := tm.(model); got.status != "newer message" {
		t.Fatalf("a stale expiry must not clear a newer status, got %q", got.status)
	}
}

// ── views render without panicking ───────────────────────────────────────────

func TestAllViewsRender(t *testing.T) {
	base := testModel(sampleProfiles()...)
	base.quickLayouts = generateQuickLayouts(base.liveMonitors)
	base.editProfile = cloneProfile(base.cfg.Profiles[1])
	base.saveLive = base.liveMonitors
	base.modeList = base.liveMonitors[0].AvailModes

	screens := []screen{
		screenProfiles, screenQuickLayouts, screenEditProfile,
		screenEditMonitor, screenConfirm, screenSavePrompt,
	}
	for _, s := range screens {
		m := base
		m.screen = s
		if out := m.View(); out == "" {
			t.Errorf("screen %v rendered nothing", s)
		}
	}
}

func TestViewsRenderWithNoProfiles(t *testing.T) {
	m := testModel()
	out := m.View()
	if !strings.Contains(out, "No profiles yet") {
		t.Fatalf("expected empty-state guidance, got:\n%s", out)
	}
}

func TestViewsRenderAtTinyTerminal(t *testing.T) {
	m := testModel(sampleProfiles()...)
	m.width, m.height = 20, 6
	if out := m.View(); out == "" {
		t.Fatal("a small terminal should still render something")
	}
}

// ── helpers ──────────────────────────────────────────────────────────────────

func names(ps []Profile) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

type errString string

func (e errString) Error() string { return string(e) }
