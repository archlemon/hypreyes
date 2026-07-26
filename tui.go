package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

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

// confirmTimeout is how long the confirm screen waits before auto-reverting.
// If a profile leaves the user staring at a black screen they cannot press
// anything, so reverting on our own is the only safe default.
const confirmTimeout = 15 * time.Second

type model struct {
	screen       screen
	prevScreen   screen
	cfg          *Config
	cfgPath      string
	liveMonitors []HyprMonitor

	// profile list
	profileCursor int

	// filtering (profiles + quick layouts)
	filtering   bool
	filterInput textinput.Model

	// edit profile
	editIdx     int // -1 = new
	editProfile Profile
	editField   editField
	editMonIdx  int
	nameInput   textinput.Model

	// edit monitor
	monField   monitorField
	monEditing bool
	monInput   textinput.Model
	modeList   []string
	modeCursor int

	// save prompt
	saveInput textinput.Model
	saveLive  []HyprMonitor

	// quick layouts
	quickLayouts    []QuickLayout
	quickCursor     int
	quickMonCursor  int
	quickScaleEdit  bool
	quickScaleInput textinput.Model

	// confirm
	prevProfile  *Profile
	appliedName  string
	confirmYes   bool
	confirmUntil time.Time
	confirmLeft  int

	// async apply
	applying bool
	spin     spinner.Model

	help     help.Model
	showHelp bool

	err     string
	status  string
	warning string

	width  int
	height int
}

type errMsg struct{ err error }
type monitorsLoaded struct{ monitors []HyprMonitor }

// applyDoneMsg reports the result of an off-thread applyProfile call.
type applyDoneMsg struct {
	name     string
	prev     *Profile
	profile  Profile
	err      error
	warnings []string
}

// confirmTickMsg drives the confirm-screen countdown.
type confirmTickMsg time.Time

// statusExpireMsg clears a transient status line.
type statusExpireMsg struct{ id int }

func newTextInput(placeholder string, width int) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.CharLimit = 64
	ti.Width = width
	ti.Prompt = "› "
	ti.PromptStyle = lipgloss.NewStyle().Foreground(colAccent)
	ti.TextStyle = lipgloss.NewStyle().Foreground(colText)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(colSubtle)
	return ti
}

func initialModel(cfg *Config, cfgPath string, live []HyprMonitor) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colAccent)

	h := help.New()
	h.Styles.ShortKey = styleKeyCap
	h.Styles.FullKey = styleKeyCap
	h.Styles.ShortDesc = styleDim
	h.Styles.FullDesc = styleDim
	h.Styles.ShortSeparator = styleDim
	h.Styles.FullSeparator = styleDim

	return model{
		screen:          screenProfiles,
		cfg:             cfg,
		cfgPath:         cfgPath,
		liveMonitors:    live,
		profileCursor:   0,
		nameInput:       newTextInput("profile name", 32),
		saveInput:       newTextInput("profile name", 32),
		monInput:        newTextInput("value", 20),
		quickScaleInput: newTextInput("1.25", 10),
		filterInput:     newTextInput("filter…", 24),
		spin:            sp,
		help:            h,
		width:           80,
		height:          24,
	}
}

func (m model) Init() tea.Cmd {
	return nil
}

// ── commands ─────────────────────────────────────────────────────────────────

// applyProfileCmd runs the (blocking) hyprctl calls off the Update loop so the
// spinner keeps animating and the UI never appears frozen mid-apply.
func applyProfileCmd(name string, p Profile, prev *Profile) tea.Cmd {
	return func() tea.Msg {
		err := applyProfile(p)
		return applyDoneMsg{
			name:     name,
			prev:     prev,
			profile:  p,
			err:      err,
			warnings: detectOverlaps(p),
		}
	}
}

// revertProfileCmd re-applies the previous layout off-thread.
func revertProfileCmd(prev Profile) tea.Cmd {
	return func() tea.Msg {
		_ = applyProfile(prev)
		return applyDoneMsg{name: "", prev: nil, profile: prev, err: nil}
	}
}

func confirmTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return confirmTickMsg(t) })
}

var statusSeq int

func expireStatus(id int) tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return statusExpireMsg{id: id} })
}

// setStatus records a transient success message and schedules its removal.
func (m *model) setStatus(s string) tea.Cmd {
	m.status = s
	statusSeq++
	return expireStatus(statusSeq)
}

// ── Update ───────────────────────────────────────────────────────────────────

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.Width = msg.Width
		return m, nil

	case spinner.TickMsg:
		if !m.applying {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case statusExpireMsg:
		if msg.id == statusSeq {
			m.status = ""
		}
		return m, nil

	case applyDoneMsg:
		return m.handleApplyDone(msg)

	case confirmTickMsg:
		if m.screen != screenConfirm {
			return m, nil
		}
		left := int(time.Until(m.confirmUntil).Round(time.Second).Seconds())
		if left <= 0 {
			return m.revert()
		}
		m.confirmLeft = left
		return m, confirmTick()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleApplyDone(msg applyDoneMsg) (tea.Model, tea.Cmd) {
	m.applying = false
	if msg.err != nil {
		m.err = msg.err.Error()
		m.screen = m.prevScreen
		return m, nil
	}
	// A revert carries no name; it just returns us to the list.
	if msg.name == "" {
		m.screen = screenProfiles
		return m, m.setStatus("Reverted to previous layout")
	}
	m.prevProfile = msg.prev
	m.appliedName = msg.name
	m.warning = strings.Join(msg.warnings, "; ")
	m.confirmYes = false
	m.confirmUntil = time.Now().Add(confirmTimeout)
	m.confirmLeft = int(confirmTimeout.Seconds())
	m.screen = screenConfirm
	return m, confirmTick()
}

// startApply switches to the spinner state and kicks off the apply command.
func (m *model) startApply(name string, p Profile) tea.Cmd {
	m.err = ""
	m.prevScreen = m.screen
	m.applying = true
	prev := m.currentLiveProfile()
	return tea.Batch(m.spin.Tick, applyProfileCmd(name, p, prev))
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Global: ctrl+c always quits, even mid-apply or mid-text-entry.
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	// Swallow input while an apply is in flight so keys can't queue up against
	// a layout that no longer exists.
	if m.applying {
		return m, nil
	}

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

// ── filtering ────────────────────────────────────────────────────────────────

// filteredProfiles returns the profiles matching the active filter, along with
// their indices in cfg.Profiles so edits and deletes hit the right entry.
func (m model) filteredProfiles() ([]Profile, []int) {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	if q == "" {
		idx := make([]int, len(m.cfg.Profiles))
		for i := range idx {
			idx[i] = i
		}
		return m.cfg.Profiles, idx
	}
	var out []Profile
	var idx []int
	for i, p := range m.cfg.Profiles {
		if strings.Contains(strings.ToLower(p.Name), q) {
			out = append(out, p)
			idx = append(idx, i)
		}
	}
	return out, idx
}

func (m model) filteredLayouts() []QuickLayout {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	if q == "" {
		return m.quickLayouts
	}
	var out []QuickLayout
	for _, l := range m.quickLayouts {
		if strings.Contains(strings.ToLower(l.Name), q) ||
			strings.Contains(strings.ToLower(l.Key), q) ||
			strings.Contains(strings.ToLower(l.Desc), q) {
			out = append(out, l)
		}
	}
	return out
}

// updateFilter feeds a key to the filter input and clamps the cursor.
func (m model) updateFilter(msg tea.KeyMsg, maxCursor *int, limit func() int) (model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filterInput.SetValue("")
		m.filterInput.Blur()
	case "enter":
		m.filtering = false
		m.filterInput.Blur()
	default:
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		*maxCursor = 0
		return m, cmd
	}
	if n := limit(); *maxCursor >= n {
		*maxCursor = n - 1
	}
	if *maxCursor < 0 {
		*maxCursor = 0
	}
	return m, nil
}

// ── profiles screen ──────────────────────────────────────────────────────────

func (m model) handleProfiles(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		cursor := m.profileCursor
		mm, cmd := m.updateFilter(msg, &cursor, func() int {
			p, _ := m.filteredProfiles()
			return len(p)
		})
		mm.profileCursor = cursor
		return mm, cmd
	}

	m.err = ""
	visible, realIdx := m.filteredProfiles()

	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, keys.Help):
		m.showHelp = !m.showHelp

	case key.Matches(msg, keys.Filter):
		m.filtering = true
		m.filterInput.Focus()
		m.profileCursor = 0
		return m, textinput.Blink

	case msg.String() == "esc":
		if m.filterInput.Value() != "" {
			m.filterInput.SetValue("")
			m.profileCursor = 0
		}

	case key.Matches(msg, keys.Up):
		if m.profileCursor > 0 {
			m.profileCursor--
		}

	case key.Matches(msg, keys.Down):
		if m.profileCursor < len(visible)-1 {
			m.profileCursor++
		}

	case msg.String() == "home" || msg.String() == "g":
		m.profileCursor = 0

	case msg.String() == "end" || msg.String() == "G":
		m.profileCursor = maxInt(0, len(visible)-1)

	case key.Matches(msg, keys.Apply):
		if len(visible) == 0 {
			break
		}
		p := visible[m.profileCursor]
		return m, m.startApply(p.Name, p)

	case key.Matches(msg, keys.New):
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.liveMonitors = live
		m.editIdx = -1
		m.editProfile = monitorsToProfile("", live)
		m.editField = fieldName
		m.editMonIdx = 0
		m.nameInput.SetValue("")
		m.nameInput.Focus()
		m.screen = screenEditProfile
		return m, textinput.Blink

	case key.Matches(msg, keys.Edit):
		if len(visible) == 0 {
			break
		}
		m.editIdx = realIdx[m.profileCursor]
		m.editProfile = cloneProfile(visible[m.profileCursor])
		m.editField = fieldName
		m.editMonIdx = 0
		m.nameInput.SetValue(m.editProfile.Name)
		m.nameInput.Focus()
		m.screen = screenEditProfile
		return m, textinput.Blink

	case key.Matches(msg, keys.Rename):
		if len(visible) == 0 {
			break
		}
		m.editIdx = realIdx[m.profileCursor]
		m.editProfile = cloneProfile(visible[m.profileCursor])
		m.editField = fieldName
		m.editMonIdx = 0
		m.nameInput.SetValue(m.editProfile.Name)
		m.nameInput.Focus()
		m.screen = screenEditProfile
		return m, textinput.Blink

	case key.Matches(msg, keys.Delete):
		if len(visible) == 0 {
			break
		}
		idx := realIdx[m.profileCursor]
		if m.cfg.Profiles[idx].Name == "Default" {
			m.err = "Cannot delete the Default profile"
			break
		}
		deleted := m.cfg.Profiles[idx].Name
		m.cfg.Profiles = append(m.cfg.Profiles[:idx], m.cfg.Profiles[idx+1:]...)
		if remaining, _ := m.filteredProfiles(); m.profileCursor >= len(remaining) && m.profileCursor > 0 {
			m.profileCursor--
		}
		if err := saveConfig(m.cfgPath, m.cfg); err != nil {
			m.err = err.Error()
			break
		}
		return m, m.setStatus("Deleted: " + deleted)

	case key.Matches(msg, keys.Snap):
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.liveMonitors = live
		m.editIdx = -1
		m.editProfile = monitorsToProfile("", live)
		m.editField = fieldName
		m.editMonIdx = 0
		m.nameInput.SetValue("")
		m.nameInput.Focus()
		m.screen = screenEditProfile
		return m, tea.Batch(textinput.Blink, m.setStatus("Captured live state — name it, then ctrl+s"))

	case key.Matches(msg, keys.Save):
		live, err := getAllMonitors()
		if err != nil {
			m.err = err.Error()
			break
		}
		m.saveLive = live
		m.saveInput.SetValue(time.Now().Format("2006-01-02 15:04"))
		m.saveInput.CursorEnd()
		m.saveInput.Focus()
		m.screen = screenSavePrompt
		return m, textinput.Blink

	case key.Matches(msg, keys.Layouts):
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
		m.filterInput.SetValue("")
		m.screen = screenQuickLayouts
	}
	return m, nil
}

// ── quick layouts screen ─────────────────────────────────────────────────────

// regenQuickLayouts rebuilds layouts from liveMonitors (after a tweak),
// keeping the layout cursor in range.
func (m *model) regenQuickLayouts() {
	m.quickLayouts = generateQuickLayouts(m.liveMonitors)
	if n := len(m.filteredLayouts()); m.quickCursor >= n {
		m.quickCursor = n - 1
	}
	if m.quickCursor < 0 {
		m.quickCursor = 0
	}
}

func (m model) handleQuickLayouts(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""

	if m.quickScaleEdit {
		switch msg.String() {
		case "esc":
			m.quickScaleEdit = false
			m.quickScaleInput.Blur()
		case "enter":
			v, err := strconv.ParseFloat(strings.TrimSpace(m.quickScaleInput.Value()), 64)
			if err != nil || v <= 0 {
				m.err = "Invalid scale — enter a positive number such as 1.25"
				break
			}
			m.liveMonitors[m.quickMonCursor].Scale = v
			m.quickScaleEdit = false
			m.quickScaleInput.Blur()
			m.regenQuickLayouts()
		default:
			var cmd tea.Cmd
			m.quickScaleInput, cmd = m.quickScaleInput.Update(msg)
			return m, cmd
		}
		return m, nil
	}

	if m.filtering {
		cursor := m.quickCursor
		mm, cmd := m.updateFilter(msg, &cursor, func() int { return len(m.filteredLayouts()) })
		mm.quickCursor = cursor
		return mm, cmd
	}

	visible := m.filteredLayouts()

	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, keys.Help):
		m.showHelp = !m.showHelp

	case key.Matches(msg, keys.Filter):
		m.filtering = true
		m.filterInput.Focus()
		m.quickCursor = 0
		return m, textinput.Blink

	case msg.String() == "esc":
		if m.filterInput.Value() != "" {
			m.filterInput.SetValue("")
			m.quickCursor = 0
			break
		}
		m.screen = screenProfiles

	case key.Matches(msg, keys.Up):
		if m.quickCursor > 0 {
			m.quickCursor--
		}

	case key.Matches(msg, keys.Down):
		if m.quickCursor < len(visible)-1 {
			m.quickCursor++
		}

	case key.Matches(msg, keys.Tab):
		if len(m.liveMonitors) > 0 {
			m.quickMonCursor = (m.quickMonCursor + 1) % len(m.liveMonitors)
		}

	case key.Matches(msg, keys.ScaleUp):
		if len(m.liveMonitors) > 0 {
			mon := &m.liveMonitors[m.quickMonCursor]
			mon.Scale = stepScale(mon.Scale, +1)
			m.regenQuickLayouts()
		}

	case key.Matches(msg, keys.ScaleDn):
		if len(m.liveMonitors) > 0 {
			mon := &m.liveMonitors[m.quickMonCursor]
			mon.Scale = stepScale(mon.Scale, -1)
			m.regenQuickLayouts()
		}

	case key.Matches(msg, keys.ScaleIn):
		if len(m.liveMonitors) > 0 {
			m.quickScaleEdit = true
			m.quickScaleInput.SetValue(fmt.Sprintf("%.4g", m.liveMonitors[m.quickMonCursor].Scale))
			m.quickScaleInput.CursorEnd()
			m.quickScaleInput.Focus()
			return m, textinput.Blink
		}

	case key.Matches(msg, keys.Mode):
		if len(m.liveMonitors) > 0 {
			cycleMonitorMode(&m.liveMonitors[m.quickMonCursor])
			m.regenQuickLayouts()
		}

	case key.Matches(msg, keys.Apply):
		if len(visible) == 0 {
			break
		}
		layout := visible[m.quickCursor]
		return m, m.startApply(layout.Name, layout.Profile)
	}
	return m, nil
}

// ── save prompt ──────────────────────────────────────────────────────────────

func (m model) handleSavePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	switch msg.String() {
	case "esc":
		m.saveInput.Blur()
		m.screen = screenProfiles
	case "enter":
		name := strings.TrimSpace(m.saveInput.Value())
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
		m.saveInput.Blur()
		m.screen = screenProfiles
		return m, m.setStatus("Saved: " + name)
	default:
		var cmd tea.Cmd
		m.saveInput, cmd = m.saveInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

// ── edit profile ─────────────────────────────────────────────────────────────

func (m model) handleEditProfile(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""

	// Name field owns the keyboard while focused, except for navigation and
	// save, which need to work without leaving the field first.
	if m.editField == fieldName {
		switch msg.String() {
		case "esc":
			m.nameInput.Blur()
			m.screen = screenProfiles
			return m, nil
		case "tab", "down", "enter":
			m.editProfile.Name = strings.TrimSpace(m.nameInput.Value())
			m.editField = fieldMonitors
			m.nameInput.Blur()
			return m, nil
		case "ctrl+s":
			m.editProfile.Name = strings.TrimSpace(m.nameInput.Value())
			return m.saveEditedProfile()
		default:
			var cmd tea.Cmd
			m.nameInput, cmd = m.nameInput.Update(msg)
			return m, cmd
		}
	}

	switch msg.String() {
	case "esc":
		m.screen = screenProfiles

	case "?":
		m.showHelp = !m.showHelp

	case "tab", "down", "j":
		if m.editMonIdx < len(m.editProfile.Monitors)-1 {
			m.editMonIdx++
		}

	case "shift+tab", "up", "k":
		if m.editMonIdx > 0 {
			m.editMonIdx--
		} else {
			m.editField = fieldName
			m.nameInput.Focus()
			m.nameInput.CursorEnd()
			return m, textinput.Blink
		}

	case "enter":
		if len(m.editProfile.Monitors) == 0 {
			break
		}
		m.monField = mfResolution
		m.monEditing = false
		mon := m.editProfile.Monitors[m.editMonIdx]
		m.modeList = buildModeList(mon, m.liveMonitors)
		m.modeCursor = findCurrentMode(mon, m.modeList)
		m.screen = screenEditMonitor

	case "ctrl+s":
		return m.saveEditedProfile()
	}
	return m, nil
}

func (m model) saveEditedProfile() (tea.Model, tea.Cmd) {
	if strings.TrimSpace(m.editProfile.Name) == "" {
		m.err = "Profile name required"
		m.editField = fieldName
		m.nameInput.Focus()
		return m, textinput.Blink
	}
	if m.editIdx == -1 {
		m.cfg.Profiles = append(m.cfg.Profiles, m.editProfile)
		m.profileCursor = len(m.cfg.Profiles) - 1
	} else {
		m.cfg.Profiles[m.editIdx] = m.editProfile
	}
	if err := saveConfig(m.cfgPath, m.cfg); err != nil {
		m.err = err.Error()
		return m, nil
	}
	m.warning = strings.Join(detectOverlaps(m.editProfile), "; ")
	m.nameInput.Blur()
	m.screen = screenProfiles
	return m, m.setStatus("Saved: " + m.editProfile.Name)
}

// ── edit monitor ─────────────────────────────────────────────────────────────

func (m model) handleEditMonitor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.err = ""
	if m.editMonIdx >= len(m.editProfile.Monitors) {
		m.screen = screenEditProfile
		return m, nil
	}
	mon := &m.editProfile.Monitors[m.editMonIdx]

	if m.monEditing {
		switch msg.String() {
		case "esc":
			m.monEditing = false
			m.monInput.Blur()
		case "enter":
			if !applyMonitorFieldInput(mon, m.monField, m.monInput.Value()) {
				m.err = "Invalid value for " + monitorFieldLabel(m.monField)
				break
			}
			m.monEditing = false
			m.monInput.Blur()
		default:
			var cmd tea.Cmd
			m.monInput, cmd = m.monInput.Update(msg)
			return m, cmd
		}
		return m, nil
	}

	switch msg.String() {
	case "esc":
		m.screen = screenEditProfile

	case "?":
		m.showHelp = !m.showHelp

	case "up", "k":
		if m.monField == mfResolution {
			if m.modeCursor > 0 {
				m.modeCursor--
				applyModeToMonitor(mon, m.modeList[m.modeCursor])
			}
		} else if m.monField > 0 {
			m.monField--
		}

	case "down", "j":
		if m.monField == mfResolution {
			if m.modeCursor < len(m.modeList)-1 {
				m.modeCursor++
				applyModeToMonitor(mon, m.modeList[m.modeCursor])
			}
		} else if int(m.monField) < int(mfCount)-1 {
			m.monField++
		}

	case "tab":
		if int(m.monField) < int(mfCount)-1 {
			m.monField++
		} else {
			m.monField = 0
		}

	case "shift+tab":
		if m.monField > 0 {
			m.monField--
		} else {
			m.monField = mfCount - 1
		}

	case "enter", " ":
		switch m.monField {
		case mfResolution:
			// Changed with up/down against the mode list.
		case mfDisabled:
			mon.Disabled = !mon.Disabled
		default:
			m.monEditing = true
			m.monInput.SetValue(monitorFieldValue(mon, m.monField))
			m.monInput.CursorEnd()
			m.monInput.Focus()
			return m, textinput.Blink
		}

	case "ctrl+s":
		m.screen = screenEditProfile
	}
	return m, nil
}

// ── confirm ──────────────────────────────────────────────────────────────────

func (m model) handleConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Left), key.Matches(msg, keys.Right), key.Matches(msg, keys.Tab):
		m.confirmYes = !m.confirmYes

	case msg.String() == "y" || msg.String() == "Y":
		return m.keep()

	case msg.String() == "enter":
		if m.confirmYes {
			return m.keep()
		}
		return m.revert()

	case msg.String() == "n" || msg.String() == "N" || msg.String() == "esc":
		return m.revert()
	}
	return m, nil
}

func (m model) keep() (tea.Model, tea.Cmd) {
	name := m.appliedName
	m.screen = screenProfiles
	m.confirmUntil = time.Time{}
	return m, m.setStatus("Applied: " + name)
}

func (m model) revert() (tea.Model, tea.Cmd) {
	m.confirmUntil = time.Time{}
	if m.prevProfile == nil {
		m.screen = screenProfiles
		return m, m.setStatus("Nothing to revert to")
	}
	m.applying = true
	m.prevScreen = screenProfiles
	prev := *m.prevProfile
	return m, tea.Batch(m.spin.Tick, revertProfileCmd(prev))
}

// ── View ─────────────────────────────────────────────────────────────────────

// chromeHeight is the number of rows consumed by the header and footer, which
// the scrollable body must not claim.
const chromeHeight = 6

func (m model) bodyHeight() int {
	h := m.height - chromeHeight
	if m.showHelp {
		h -= 4
	}
	if h < 3 {
		h = 3
	}
	return h
}

func (m model) View() string {
	if m.applying {
		return m.viewApplying()
	}

	var title, subtitle, body string
	switch m.screen {
	case screenProfiles:
		title, subtitle, body = "Monitor Profiles", m.profilesSubtitle(), m.viewProfiles()
	case screenQuickLayouts:
		title, subtitle, body = "Quick Layouts",
			fmt.Sprintf("%d monitor(s) detected — tweak scale/mode, then pick a layout", len(m.liveMonitors)),
			m.viewQuickLayouts()
	case screenEditProfile:
		t := "Edit Profile"
		if m.editIdx == -1 {
			t = "New Profile"
		}
		title, subtitle, body = t, "ctrl+s saves; enter opens the highlighted monitor", m.viewEditProfile()
	case screenEditMonitor:
		name := ""
		if m.editMonIdx < len(m.editProfile.Monitors) {
			name = m.editProfile.Monitors[m.editMonIdx].Name
		}
		title, subtitle, body = "Edit Monitor · "+name, "changes apply to the profile, not the live display", m.viewEditMonitor()
	case screenConfirm:
		title, subtitle, body = "Confirm Layout", "", m.viewConfirm()
	case screenSavePrompt:
		title, subtitle, body = "Save Current State", "snapshot the live monitor layout as a profile", m.viewSavePrompt()
	}

	return m.frame(title, subtitle, body)
}

// frame composes header, scrollable body and footer into the final view.
func (m model) frame(title, subtitle, body string) string {
	var b strings.Builder

	b.WriteString(styleTitle.Render("hypreyes") + " " + styleHeader.Render(title))
	if subtitle != "" {
		b.WriteString("\n" + styleSubtitle.Render(subtitle))
	}
	b.WriteString("\n\n")

	// Clip the body to the available rows rather than letting it push the
	// footer off-screen; the cursor is kept visible by scrolling the window.
	b.WriteString(m.clipBody(body))
	b.WriteString("\n")

	b.WriteString(m.viewFooter())
	return styleApp.Render(b.String())
}

// clipBody scrolls the body so the cursor line stays on screen.
func (m model) clipBody(body string) string {
	lines := strings.Split(body, "\n")
	h := m.bodyHeight()
	if len(lines) <= h {
		return body
	}
	// Find the selection marker so the window follows the cursor.
	focus := 0
	for i, l := range lines {
		if strings.Contains(l, "▸") {
			focus = i
			break
		}
	}
	start := focus - h/2
	if start < 0 {
		start = 0
	}
	if start+h > len(lines) {
		start = len(lines) - h
	}
	out := lines[start : start+h]
	res := strings.Join(out, "\n")
	if start > 0 {
		res = styleDim.Render("  ↑ more") + "\n" + strings.Join(out[1:], "\n")
	}
	if start+h < len(lines) {
		l := strings.Split(res, "\n")
		l[len(l)-1] = styleDim.Render("  ↓ more")
		res = strings.Join(l, "\n")
	}
	return res
}

func (m model) viewFooter() string {
	var b strings.Builder

	if m.err != "" {
		b.WriteString(styleErr.Render("✗ "+m.err) + "\n")
	}
	if m.warning != "" {
		b.WriteString(styleWarn.Render("⚠ "+m.warning) + "\n")
	}
	if m.status != "" {
		b.WriteString(styleStatus.Render("✓ "+m.status) + "\n")
	}
	if m.filtering || m.filterInput.Value() != "" {
		b.WriteString(styleDim.Render("filter ") + m.filterInput.View() + "\n")
	}

	km := helpFor(m.screen, m.monEditing || m.quickScaleEdit || m.filtering)
	m.help.ShowAll = m.showHelp
	b.WriteString(m.help.View(km))
	return b.String()
}

func (m model) viewApplying() string {
	msg := m.spin.View() + " Applying layout…"
	box := stylePanel.Render(msg)
	return styleApp.Render("\n" + box + "\n" + styleDim.Render("  talking to hyprctl"))
}

func (m model) profilesSubtitle() string {
	n := len(m.cfg.Profiles)
	return fmt.Sprintf("%d profile(s) · %s", n, m.cfgPath)
}

// colorIndexer returns a function mapping monitor names to stable palette
// indices, based on the live monitor ordering.
func (m model) colorIndexer() func(string) int {
	idx := map[string]int{}
	for i, mon := range m.liveMonitors {
		idx[mon.Name] = i
	}
	return func(name string) int {
		if i, ok := idx[name]; ok {
			return i
		}
		return len(idx)
	}
}

func (m model) viewProfiles() string {
	var b strings.Builder
	visible, _ := m.filteredProfiles()

	if len(m.cfg.Profiles) == 0 {
		b.WriteString(styleDim.Render("  No profiles yet.") + "\n\n")
		b.WriteString("  " + styleKeyCap.Render("n") + styleDim.Render(" create one from live monitors") + "\n")
		b.WriteString("  " + styleKeyCap.Render("S") + styleDim.Render(" snapshot the current layout") + "\n")
		b.WriteString("  " + styleKeyCap.Render("l") + styleDim.Render(" browse generated quick layouts") + "\n")
		return b.String()
	}
	if len(visible) == 0 {
		b.WriteString(styleDim.Render("  No profiles match the filter.") + "\n")
		return b.String()
	}

	for i, p := range visible {
		mark := " "
		if p.Name == "Default" {
			mark = "★"
		}
		row := fmt.Sprintf("%s %-24s %s", mark, truncate(p.Name, 24), styleDim.Render(monitorSummary(p)))
		b.WriteString(renderRow(i == m.profileCursor, row) + "\n")
	}

	// Diagram + detail for the highlighted profile.
	if m.profileCursor < len(visible) {
		p := visible[m.profileCursor]
		b.WriteString("\n")
		diag := profileDiagram(p, m.colorIndexer(), diagramOptions{
			MaxWidth:  maxInt(24, m.width-8),
			MaxHeight: 12,
		})
		if diag != "" {
			b.WriteString(diag + "\n\n")
		}
		for _, mon := range p.Monitors {
			b.WriteString("  " + monitorDetailLine(mon, m.colorIndexer()) + "\n")
		}
	}
	return b.String()
}

func (m model) viewQuickLayouts() string {
	var b strings.Builder

	b.WriteString(styleHeader.Render("Monitors") + styleDim.Render("  (tab to select · +/- to scale · m for mode)") + "\n")
	for i, mon := range m.liveMonitors {
		scaleVal := fmt.Sprintf("%.4g", mon.Scale)
		dot := lipgloss.NewStyle().Foreground(monitorColor(i)).Render("●")
		row := fmt.Sprintf("%s %-12s %dx%d@%.0fHz  scale %s",
			dot, truncate(mon.Name, 12), mon.Width, mon.Height, mon.RefreshRate, scaleVal)
		if m.quickScaleEdit && i == m.quickMonCursor {
			row = fmt.Sprintf("%s %-12s %dx%d@%.0fHz  scale %s",
				dot, truncate(mon.Name, 12), mon.Width, mon.Height, mon.RefreshRate, m.quickScaleInput.View())
		}
		b.WriteString(renderRow(i == m.quickMonCursor, row) + "\n")
	}

	visible := m.filteredLayouts()
	b.WriteString("\n" + styleHeader.Render("Layouts") + "\n")
	if len(visible) == 0 {
		b.WriteString(styleDim.Render("  No layouts match the filter.") + "\n")
		return b.String()
	}
	for i, ql := range visible {
		row := fmt.Sprintf("%-22s %s", truncate(ql.Name, 22), styleDim.Render(ql.Desc))
		b.WriteString(renderRow(i == m.quickCursor, row) + "\n")
	}

	if m.quickCursor < len(visible) {
		sel := visible[m.quickCursor]
		b.WriteString("\n" + styleHeader.Render("Preview") + styleDim.Render("  cli: hypreyes layout apply "+sel.Key) + "\n")
		diag := profileDiagram(sel.Profile, m.colorIndexer(), diagramOptions{
			MaxWidth:  maxInt(24, m.width-8),
			MaxHeight: 12,
		})
		if diag != "" {
			b.WriteString(diag + "\n")
		}
	}
	return b.String()
}

func (m model) viewSavePrompt() string {
	var b strings.Builder
	b.WriteString("  " + styleHeader.Render("Profile name") + "\n")
	b.WriteString("  " + m.saveInput.View() + "\n\n")
	if len(m.saveLive) > 0 {
		b.WriteString(monitorsDiagram(m.saveLive, diagramOptions{
			MaxWidth:  maxInt(24, m.width-8),
			MaxHeight: 10,
		}) + "\n")
	}
	return b.String()
}

func (m model) viewEditProfile() string {
	var b strings.Builder

	b.WriteString("  " + styleHeader.Render("Name") + "\n")
	if m.editField == fieldName {
		b.WriteString("  " + m.nameInput.View() + "\n")
	} else {
		name := m.editProfile.Name
		if name == "" {
			name = styleDim.Render("(unnamed)")
		}
		b.WriteString("    " + styleNormal.Render(name) + "\n")
	}

	b.WriteString("\n  " + styleHeader.Render("Monitors") + "\n")
	for i, mon := range m.editProfile.Monitors {
		sel := m.editField == fieldMonitors && i == m.editMonIdx
		b.WriteString(renderRow(sel, monitorDetailLine(mon, m.colorIndexer())) + "\n")
	}

	if warns := detectOverlaps(m.editProfile); len(warns) > 0 {
		b.WriteString("\n" + styleWarn.Render("  ⚠ "+strings.Join(warns, "; ")) + "\n")
	}

	b.WriteString("\n")
	diag := profileDiagram(m.editProfile, m.colorIndexer(), diagramOptions{
		MaxWidth:  maxInt(24, m.width-8),
		MaxHeight: 12,
	})
	if diag != "" {
		b.WriteString(diag + "\n")
	}
	return b.String()
}

func (m model) viewEditMonitor() string {
	if m.editMonIdx >= len(m.editProfile.Monitors) {
		return ""
	}
	mon := m.editProfile.Monitors[m.editMonIdx]
	var b strings.Builder

	fields := []struct {
		label string
		field monitorField
		value string
		hint  string
	}{
		{"Resolution/Mode", mfResolution, fmt.Sprintf("%s@%.2fHz", mon.Resolution, mon.RefreshRate), "↑↓ picks from the list below"},
		{"Refresh Rate", mfRefreshRate, fmt.Sprintf("%.2f Hz", mon.RefreshRate), ""},
		{"X Position", mfX, strconv.Itoa(mon.X), "logical pixels from the left edge"},
		{"Y Position", mfY, strconv.Itoa(mon.Y), "logical pixels from the top edge"},
		{"Scale", mfScale, fmt.Sprintf("%.4g", mon.Scale), "1 = native, 2 = HiDPI"},
		{"Transform", mfTransform, transformLabel(mon.Transform), ""},
		{"Disabled", mfDisabled, boolLabel(mon.Disabled), "space toggles"},
	}

	for _, f := range fields {
		val := f.value
		if m.monEditing && m.monField == f.field {
			val = m.monInput.View()
		}
		row := fmt.Sprintf("%-18s %s", f.label, val)
		sel := m.monField == f.field
		b.WriteString(renderRow(sel, row))
		if sel && f.hint != "" && !m.monEditing {
			b.WriteString(styleDim.Render("   " + f.hint))
		}
		b.WriteString("\n")
	}

	if m.monField == mfResolution && len(m.modeList) > 0 {
		b.WriteString("\n  " + styleHeader.Render("Available Modes") +
			styleDim.Render(fmt.Sprintf("  (%d/%d)", m.modeCursor+1, len(m.modeList))) + "\n")
		start := m.modeCursor - 4
		if start < 0 {
			start = 0
		}
		end := minInt(start+9, len(m.modeList))
		for i := start; i < end; i++ {
			b.WriteString(renderRow(i == m.modeCursor, m.modeList[i]) + "\n")
		}
	}
	return b.String()
}

func (m model) viewConfirm() string {
	var b strings.Builder

	b.WriteString("  " + styleHeader.Render("Applied: ") + styleNormal.Render(m.appliedName) + "\n")
	b.WriteString("  " + styleDim.Render("Can you read this? Keep the layout, or revert.") + "\n\n")

	keep := "Keep (y)"
	revert := "Revert (n)"
	var keepBtn, revertBtn string
	if m.confirmYes {
		keepBtn = styleButtonSel.Render(keep)
		revertBtn = styleButton.Render(revert)
	} else {
		keepBtn = styleButton.Render(keep)
		revertBtn = styleButtonDanger.Render(revert)
	}
	buttons := lipgloss.JoinHorizontal(lipgloss.Top, revertBtn, "  ", keepBtn)
	// Indent every line of the button row, not just the first — the borders are
	// multi-line blocks and a bare prefix would shear them.
	b.WriteString(indentBlock(buttons, 2) + "\n\n")

	// Countdown makes the safety net legible instead of a surprise.
	left := m.confirmLeft
	if left < 0 {
		left = 0
	}
	bar := countdownBar(left, int(confirmTimeout.Seconds()), 24)
	b.WriteString("  " + styleWarn.Render(fmt.Sprintf("Auto-revert in %2ds ", left)) + bar + "\n")

	// The overlap warning is rendered once, by the footer.
	return b.String()
}

// indentBlock prefixes every line of a multi-line block with n spaces, so
// bordered blocks keep their shape when inset.
func indentBlock(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = pad + l
	}
	return strings.Join(lines, "\n")
}

// countdownBar draws a shrinking progress bar for the auto-revert timer.
func countdownBar(left, total, width int) string {
	if total <= 0 {
		return ""
	}
	filled := left * width / total
	filled = clampInt(filled, 0, width)
	st := styleWarn
	if left <= 5 {
		st = styleErr
	}
	return st.Render(strings.Repeat("━", filled)) +
		styleDim.Render(strings.Repeat("─", width-filled))
}

// ── small view helpers ───────────────────────────────────────────────────────

func monitorSummary(p Profile) string {
	active, off, mirrored := 0, 0, 0
	for _, m := range p.Monitors {
		switch {
		case m.Disabled:
			off++
		case m.Mirror != "":
			mirrored++
		default:
			active++
		}
	}
	parts := []string{fmt.Sprintf("%d active", active)}
	if mirrored > 0 {
		parts = append(parts, fmt.Sprintf("%d mirrored", mirrored))
	}
	if off > 0 {
		parts = append(parts, fmt.Sprintf("%d off", off))
	}
	return strings.Join(parts, " · ")
}

func monitorDetailLine(mon MonitorConfig, colorOf func(string) int) string {
	dot := lipgloss.NewStyle().Foreground(monitorColor(colorOf(mon.Name))).Render("●")
	switch {
	case mon.Disabled:
		return fmt.Sprintf("%s %-12s %s", dot, truncate(mon.Name, 12), styleDim.Render("disabled"))
	case mon.Mirror != "":
		return fmt.Sprintf("%s %-12s %s", dot, truncate(mon.Name, 12), styleDim.Render("mirrors "+mon.Mirror))
	default:
		detail := fmt.Sprintf("%s@%.0fHz  at %d,%d  ×%.4g", mon.Resolution, mon.RefreshRate, mon.X, mon.Y, mon.Scale)
		if mon.Transform != 0 {
			detail += "  " + transformLabel(mon.Transform)
		}
		return fmt.Sprintf("%s %-12s %s", dot, truncate(mon.Name, 12), styleDim.Render(detail))
	}
}

func transformLabel(t int) string {
	switch t {
	case 0:
		return "normal"
	case 1:
		return "90°"
	case 2:
		return "180°"
	case 3:
		return "270°"
	}
	return strconv.Itoa(t)
}

func boolLabel(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func monitorFieldLabel(f monitorField) string {
	switch f {
	case mfResolution:
		return "resolution"
	case mfRefreshRate:
		return "refresh rate"
	case mfX:
		return "X position"
	case mfY:
		return "Y position"
	case mfScale:
		return "scale"
	case mfTransform:
		return "transform"
	case mfDisabled:
		return "disabled"
	}
	return "field"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
