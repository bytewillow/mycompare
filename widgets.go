package main

import (
	"path/filepath"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pathField is a path input with a browse button, which also takes files
// dropped on it. done runs when a path is picked, dropped or submitted.
func pathField(a *App, value *ui.Signal[string], placeholder string, dir bool, done func()) {
	ui.Row().Style(style.Gap(4), style.Grow(1), style.Align(style.Center)).Children(func() {
		ui.TextInput(value).Placeholder(placeholder).
			OnSubmit(done).
			OnFileDrop(func(files []string) {
				if len(files) == 0 {
					return
				}
				value.Set(files[0])
				done()
			}).Style(style.Grow(1))
		iconButton(icons.Browse, "浏览", "浏览…").OnClick(func() {
			a.browse(placeholder, dir, value.Peek(), func(p string) {
				value.Set(p)
				done()
			})
		})
	})
}

// iconButton is a toolbar-style button showing only an icon: label names
// it for assistive technology (screen readers never see a bare icon),
// tooltip is the hover hint shown to everyone else. Both are required so
// an icon-only control never loses its meaning.
func iconButton[I ui.SVGValue, L ui.StringValue, T ui.StringValue](icon I, label L, tooltip T) ui.Element {
	return ui.Button("").Label(label).Tooltip(tooltip).Children(func() {
		ui.Icon(icon)
	})
}

// iconTextButton is a button with an icon before its label, for an
// action important enough to keep its word (Save, Sync…) rather than
// relying on an icon alone.
func iconTextButton[I ui.SVGValue](icon I, label string) ui.Element {
	return ui.Button("").Children(func() {
		ui.Icon(icon)
		ui.Text(label).Style(style.SingleLine(true))
	})
}

// primaryIconTextButton is iconTextButton in the accent color, for a
// view's main action.
func primaryIconTextButton[I ui.SVGValue](icon I, label string) ui.Element {
	return ui.PrimaryButton("").Children(func() {
		ui.Icon(icon)
		ui.Text(label).Style(style.SingleLine(true))
	})
}

// banner is a line of warning above a view, with an action or not. msg,
// color, action and fn are plain parameters fixed for this call (the
// caller already decided whether to call banner at all, typically from
// inside a ui.Show bound to the condition), so the plain "if action !=
// """ below is not a reactive branch that needs ui.Show of its own.
func banner(msg string, color style.Color, action string, fn func()) {
	ui.Row().Style(style.Gap(12), style.Padding(8, 12, 8, 12), style.Align(style.Center), style.Background(color.Alpha(0.12))).Children(func() {
		ui.Text(msg).Style(style.TextColor(color), style.Grow(1))
		if action != "" {
			ui.Button(action).OnClick(fn)
		}
	})
}

// toolbar is the row of controls under the path fields.
func toolbar(fn func()) {
	ui.Row().Style(style.Gap(8), style.Padding(6, 8, 6, 8), style.Align(style.Center), style.Wrap(true), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(fn)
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

func colorLeftOnly() style.Color  { return style.Hex("#8b5cf6") }
func colorRightOnly() style.Color { return style.Hex("#0ea5e9") }
