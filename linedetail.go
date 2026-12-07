package main

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// lineDetailPanel is the editable pair of lines a user opens by selecting a
// line (or a range) in a text comparison: the line's full content on each
// side, in its own small editor which can be edited and applied back
// without scrolling the main diff.
type lineDetailPanel struct {
	// oldRange/newRange are the line ranges (0-based, inclusive) this
	// panel edits on each side; oldOK/newOK say whether that side has
	// lines at all (an added or deleted hunk leaves one side empty).
	oldRange, newRange editor.DiffLineRange
	oldOK, newOK       bool

	// oldState/newState hold their own small buffers, seeded from the
	// main diff's Old/New when the panel opens; applying writes their
	// text back into the main buffers at oldRange/newRange.
	oldState, newState editor.State
}

// lineRangeAndSide finds the hunk (if any) covering sel, and returns the
// line range on the other side it corresponds to, plus whether each side
// has lines there. A selection outside any hunk is an unchanged line: the
// same line number on both sides.
func lineRangeAndSide(hunks []editor.DiffHunk, sel editor.DiffLineRange) (oldRange, newRange editor.DiffLineRange, oldOK, newOK bool) {
	for _, h := range hunks {
		switch sel.Side {
		case editor.DiffOld:
			if sel.Start >= h.OldStart && sel.Start < h.OldEnd {
				return editor.DiffLineRange{Side: editor.DiffOld, Start: h.OldStart, End: h.OldEnd - 1},
					editor.DiffLineRange{Side: editor.DiffNew, Start: h.NewStart, End: h.NewEnd - 1},
					h.OldEnd > h.OldStart, h.NewEnd > h.NewStart
			}
		case editor.DiffNew:
			if sel.Start >= h.NewStart && sel.Start < h.NewEnd {
				return editor.DiffLineRange{Side: editor.DiffOld, Start: h.OldStart, End: h.OldEnd - 1},
					editor.DiffLineRange{Side: editor.DiffNew, Start: h.NewStart, End: h.NewEnd - 1},
					h.OldEnd > h.OldStart, h.NewEnd > h.NewStart
			}
		}
	}
	// Not in any hunk: an unchanged line, same number on both sides.
	r := editor.DiffLineRange{Start: sel.Start, End: sel.End}
	r.Side = editor.DiffOld
	n := r
	n.Side = editor.DiffNew
	return r, n, true, true
}

// linesText joins buffer lines start..end (inclusive) with their newlines,
// "" for a side with none (an added or deleted hunk).
func linesText(b *editor.Buffer, r editor.DiffLineRange, ok bool) string {
	if !ok || b == nil {
		return ""
	}
	var s string
	for i := r.Start; i <= r.End && i < b.LineCount(); i++ {
		s += b.Line(i) + "\n"
	}
	return s
}

// openLineDetail builds the panel for sel, selected in diff. It is the
// DiffState's OnLineSelection callback, so it runs as a handler: Peek
// reads of s.diff are a one-off snapshot, not a binding that should
// keep following it.
func (s *textSession) openLineDetail(sel editor.DiffLineRange) {
	d := s.diff.Peek()
	oldRange, newRange, oldOK, newOK := lineRangeAndSide(d.Hunks(), sel)
	lang := d.New.Language()
	p := &lineDetailPanel{
		oldRange: oldRange, newRange: newRange, oldOK: oldOK, newOK: newOK,
	}
	p.oldState.Buffer = editor.NewBuffer(linesText(d.Old, oldRange, oldOK))
	p.oldState.Buffer.SetLanguage(lang)
	p.oldState.ReadOnly = !oldOK
	p.newState.Buffer = editor.NewBuffer(linesText(d.New, newRange, newOK))
	p.newState.Buffer.SetLanguage(lang)
	p.newState.ReadOnly = !newOK
	s.lineDetail.Set(p)
}

// applyLineDetail writes the panel's edited text back into the main
// buffers, replacing the lines it was seeded from, then closes it and
// re-opens it on the lines the edit left (so a repeated apply does not
// drift onto the wrong range once the hunk boundaries moved).
func (s *textSession) applyLineDetail() {
	p := s.lineDetail.Peek()
	if p == nil {
		return
	}
	d := s.diff.Peek()
	writeBack := func(b *editor.Buffer, r editor.DiffLineRange, ok bool, text string) {
		if !ok || b == nil {
			return
		}
		start := b.Offset(editor.Pos{Line: r.Start})
		end := b.Len()
		if r.End+1 < b.LineCount() {
			end = b.Offset(editor.Pos{Line: r.End + 1})
		}
		b.Edit(editor.Edit{Start: start, End: end, Text: text})
	}
	writeBack(d.Old, p.oldRange, p.oldOK, p.oldState.Buffer.String())
	writeBack(d.New, p.newRange, p.newOK, p.newState.Buffer.String())
	s.lineDetail.Set(nil)
}

func (s *textSession) closeLineDetail() { s.lineDetail.Set(nil) }

// view renders the panel: a header naming the lines, two small editors
// (old above new), and Apply/Close. A fixed-height row keeps it a band
// under the main diff rather than splitting the view in half. It runs
// once per time the panel opens (ui.Show in textSession.View mounts it
// fresh each time s.lineDetail becomes non-nil), so p's fields read here
// are fixed for the panel's lifetime: no binding is needed for them.
func (p *lineDetailPanel) view(s *textSession) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(10), style.Gap(8), style.Radius(8), style.Margin(8), style.BorderWidth(1),
		style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.GitMerge).Style(style.TextColor(style.Palette.Accent))
			label := fmt.Sprintf("第 %d 行", p.oldRange.Start+1)
			if p.oldRange.Start != p.oldRange.End {
				label = fmt.Sprintf("第 %d–%d 行", p.oldRange.Start+1, p.oldRange.End+1)
			}
			ui.Text(label).Style(style.FontWeight(style.Bold), style.Grow(1))
			iconTextButton(icons.Check, "应用").Disabled(p.oldState.ReadOnly && p.newState.ReadOnly).OnClick(s.applyLineDetail)
			iconButton(icons.Close, "关闭", "关闭这个对比面板").OnClick(s.closeLineDetail)
		})
		ui.Row().Style(style.Gap(2), style.Height(140)).Children(func() {
			lineDetailSide("左侧", p.oldOK, &p.oldState)
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.Palette.Border))
			lineDetailSide("右侧", p.newOK, &p.newState)
		})
	})
}

func lineDetailSide(label string, ok bool, st *editor.State) {
	ui.Column().Style(style.Grow(1), style.Height(style.Fill)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(2, 6, 2, 6))
		if !ok {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Background)).Children(func() {
				ui.Text("（这一侧没有这一行）").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			return
		}
		editor.View(st).Style(style.Grow(1))
	})
}
