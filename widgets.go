package main

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// pathField is a path input with a browse button, which also takes files
// dropped on it. done runs when a path is picked, dropped or submitted.
func pathField(c *ui.Context, a *App, value *string, placeholder string, dir bool, done func()) {
	ui.Row(c).Gap(4).Grow(1).AlignItems(ui.Center).Children(func() {
		in := ui.TextInput(c, value).Placeholder(placeholder).Grow(1)
		if in.Submitted() {
			done()
		}
		if files := in.DroppedFiles(); len(files) > 0 {
			*value = files[0]
			done()
		}
		ui.Button(c, "浏览…").OnClick(func() {
			a.browse(placeholder, dir, *value, func(p string) {
				*value = p
				done()
			})
		})
	})
}

// banner is a line of warning above a view, with an action or not.
func banner(c *ui.Context, msg string, color ui.Color, action string, fn func()) {
	ui.Row(c).Gap(12).PaddingX(12).PaddingY(8).AlignItems(ui.Center).
		Background(color.Alpha(0.12)).Children(func() {
		ui.Text(c, msg).TextColor(color).Grow(1)
		if action != "" && ui.Button(c, action).Clicked() {
			fn()
		}
	})
}

// toolbar is the row of controls under the path fields.
func toolbar(c *ui.Context, fn func()) {
	t := c.Theme()
	ui.Row(c).Gap(8).PaddingX(8).PaddingY(6).AlignItems(ui.Center).Wrap().
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(fn)
}

func shortPair(l, r string) string {
	name := func(p string) string {
		if p == "" {
			return "未选择"
		}
		return filepath.Base(p)
	}
	if l == "" && r == "" {
		return "未命名"
	}
	return name(l) + " ↔ " + name(r)
}

// absPath makes p absolute, relative to the working directory the app
// started in, so a path a relative command-line argument gave still
// resolves after the session is saved and the app is next started from
// a different directory (its own working directory, or none at all,
// when restoreSession reopens it). An empty path (nothing chosen) stays
// empty; a path filepath.Abs cannot resolve is kept as given rather than
// losing the session entry.
func absPath(p string) string {
	if p == "" {
		return p
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func colorLeftOnly() ui.Color  { return ui.Hex("#8b5cf6") }
func colorRightOnly() ui.Color { return ui.Hex("#0ea5e9") }
