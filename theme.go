package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// appearanceModes are the three choices the user picks from, in the
// order they cycle and appear in the picker: system first, since that is
// mygo's own default before the app overrides anything.
var appearanceModes = []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark}

// appearanceLabel names a mode for a tooltip or a menu item.
func appearanceLabel(m mygo.ThemeSource) string {
	switch m {
	case mygo.ThemeLight:
		return "浅色"
	case mygo.ThemeDark:
		return "深色"
	default:
		return "跟随系统"
	}
}

// appearanceIcon is the icon that stands for a mode on the toggle button:
// what the button currently shows, not what it switches to.
func appearanceIcon(m mygo.ThemeSource) *ui.SVG {
	switch m {
	case mygo.ThemeLight:
		return icons.Sun
	case mygo.ThemeDark:
		return icons.Moon
	default:
		return icons.Monitor
	}
}

// applyAppearance sets the window's appearance source and remembers the
// choice, so the next run starts the same way. Called once at startup
// (with the saved mode, or the default if none was saved) and again each
// time the user cycles the toggle. appearance is a signal (not a plain
// field) so the toggle button's icon and tooltip, bound to it in app.go,
// update the moment it changes instead of needing the view to run again.
func (a *App) applyAppearance(m mygo.ThemeSource) {
	a.appearance.Set(m)
	mygo.Theme.SetSource(m)
	if a.store != nil {
		a.store.Data.Appearance = string(m)
		_ = a.store.Save()
	}
}

// cycleAppearance moves to the next mode in appearanceModes, wrapping
// around: system -> light -> dark -> system. It runs from a click
// handler, so Peek (not Get) is right: this one-off read is not a
// binding that should keep following a.appearance afterward.
func (a *App) cycleAppearance() {
	cur := 0
	for i, m := range appearanceModes {
		if m == a.appearance.Peek() {
			cur = i
		}
	}
	a.applyAppearance(appearanceModes[(cur+1)%len(appearanceModes)])
}

// restoreAppearance applies the mode saved by a previous run, or the
// default (system) when none was saved or there is no store.
func (a *App) restoreAppearance() {
	m := mygo.ThemeSystem
	if a.store != nil && a.store.Data.Appearance != "" {
		m = mygo.ThemeSource(a.store.Data.Appearance)
	}
	a.applyAppearance(m)
}
