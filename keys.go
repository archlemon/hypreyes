package main

import "github.com/charmbracelet/bubbles/key"

// keyMap holds every binding in the app. Each screen exposes its own
// ShortHelp/FullHelp slices via the screenKeyMap type below, so the help bar
// always reflects what actually works on the current screen.
type keyMap struct {
	Up      key.Binding
	Down    key.Binding
	Left    key.Binding
	Right   key.Binding
	Apply   key.Binding
	New     key.Binding
	Edit    key.Binding
	Delete  key.Binding
	Snap    key.Binding
	Save    key.Binding
	Layouts key.Binding
	Rename  key.Binding
	Confirm key.Binding
	Cancel  key.Binding
	Back    key.Binding
	Tab     key.Binding
	ShiftT  key.Binding
	ScaleUp key.Binding
	ScaleDn key.Binding
	ScaleIn key.Binding
	Mode    key.Binding
	Toggle  key.Binding
	Yes     key.Binding
	No      key.Binding
	Filter  key.Binding
	Help    key.Binding
	Quit    key.Binding
}

var keys = keyMap{
	Up:      key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:    key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Left:    key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "left")),
	Right:   key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "right")),
	Apply:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "apply")),
	New:     key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
	Edit:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
	Delete:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
	Snap:    key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "snapshot+edit")),
	Save:    key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "quick save")),
	Layouts: key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "quick layouts")),
	Rename:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "rename")),
	Confirm: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "confirm")),
	Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
	Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Tab:     key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
	ShiftT:  key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "prev field")),
	ScaleUp: key.NewBinding(key.WithKeys("+", "="), key.WithHelp("+", "scale up")),
	ScaleDn: key.NewBinding(key.WithKeys("-", "_"), key.WithHelp("-", "scale down")),
	ScaleIn: key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "type scale")),
	Mode:    key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "cycle mode")),
	Toggle:  key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "toggle")),
	Yes:     key.NewBinding(key.WithKeys("y", "Y"), key.WithHelp("y", "keep")),
	No:      key.NewBinding(key.WithKeys("n", "N", "esc"), key.WithHelp("n/esc", "revert")),
	Filter:  key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
	Help:    key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	Quit:    key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
}

// screenKeyMap adapts a per-screen binding set to the help.KeyMap interface.
type screenKeyMap struct {
	short []key.Binding
	full  [][]key.Binding
}

func (s screenKeyMap) ShortHelp() []key.Binding  { return s.short }
func (s screenKeyMap) FullHelp() [][]key.Binding { return s.full }

// helpFor returns the bindings to advertise on a given screen.
func helpFor(s screen, editing bool) screenKeyMap {
	k := keys
	switch s {
	case screenProfiles:
		return screenKeyMap{
			short: []key.Binding{k.Up, k.Down, k.Apply, k.Layouts, k.New, k.Help, k.Quit},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Filter, k.Apply},
				{k.New, k.Edit, k.Rename, k.Delete},
				{k.Snap, k.Save, k.Layouts},
				{k.Help, k.Quit},
			},
		}
	case screenQuickLayouts:
		if editing {
			return screenKeyMap{
				short: []key.Binding{k.Confirm, k.Cancel},
				full:  [][]key.Binding{{k.Confirm, k.Cancel}},
			}
		}
		return screenKeyMap{
			short: []key.Binding{k.Up, k.Down, k.Apply, k.Tab, k.ScaleUp, k.ScaleDn, k.Back},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Filter, k.Apply},
				{k.Tab, k.ScaleUp, k.ScaleDn, k.ScaleIn, k.Mode},
				{k.Help, k.Back, k.Quit},
			},
		}
	case screenEditProfile:
		return screenKeyMap{
			short: []key.Binding{k.Up, k.Down, k.Apply, saveBinding, k.Back},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Tab, k.ShiftT},
				{k.Apply, saveBinding, k.Rename},
				{k.Help, k.Back, k.Quit},
			},
		}
	case screenEditMonitor:
		if editing {
			return screenKeyMap{
				short: []key.Binding{k.Confirm, k.Cancel},
				full:  [][]key.Binding{{k.Confirm, k.Cancel}},
			}
		}
		return screenKeyMap{
			short: []key.Binding{k.Up, k.Down, k.Confirm, k.Toggle, doneBinding, k.Back},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Tab},
				{k.Confirm, k.Toggle, doneBinding},
				{k.Help, k.Back, k.Quit},
			},
		}
	case screenConfirm:
		return screenKeyMap{
			short: []key.Binding{k.Left, k.Right, k.Confirm, k.Yes, k.No},
			full:  [][]key.Binding{{k.Left, k.Right, k.Confirm}, {k.Yes, k.No}},
		}
	case screenSavePrompt:
		return screenKeyMap{
			short: []key.Binding{k.Confirm, k.Cancel},
			full:  [][]key.Binding{{k.Confirm, k.Cancel}},
		}
	}
	return screenKeyMap{}
}

var (
	saveBinding = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save"))
	doneBinding = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "done"))
)
