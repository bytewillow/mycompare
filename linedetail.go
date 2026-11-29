package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// lineDetailPanel is the editable pair of lines a user opens by selecting a
// line (or a range) in a text comparison: the line's full content on each
// side, in its own small editor which can be edited and applied back
// without scrolling the main diff.
type lineDetailPanel struct {
	open bool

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

// openLineDetail builds the panel for sel, selected in diff.
func (s *textSession) openLineDetail(sel editor.DiffLineRange) {
	oldRange, newRange, oldOK, newOK := lineRangeAndSide(s.diff.Hunks(), sel)
	lang := s.diff.New.Language()
	p := &lineDetailPanel{
		open: true, oldRange: oldRange, newRange: newRange, oldOK: oldOK, newOK: newOK,
	}
	p.oldState.Buffer = editor.NewBuffer(linesText(s.diff.Old, oldRange, oldOK))
	p.oldState.Buffer.SetLanguage(lang)
	p.oldState.ReadOnly = !oldOK
	p.newState.Buffer = editor.NewBuffer(linesText(s.diff.New, newRange, newOK))
	p.newState.Buffer.SetLanguage(lang)
	p.newState.ReadOnly = !newOK
	s.lineDetail = p
}

// applyLineDetail writes the panel's edited text back into the main
// buffers, replacing the lines it was seeded from, then closes it and
// re-opens it on the lines the edit left (so a repeated apply does not
// drift onto the wrong range once the hunk boundaries moved).
func (s *textSession) applyLineDetail() {
	p := s.lineDetail
	if p == nil {
		return
	}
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
	writeBack(s.diff.Old, p.oldRange, p.oldOK, p.oldState.Buffer.String())
	writeBack(s.diff.New, p.newRange, p.newOK, p.newState.Buffer.String())
	s.lineDetail = nil
}

func (s *textSession) closeLineDetail() { s.lineDetail = nil }

// view renders the panel: a header naming the lines, two small editors
// (old above new), and Apply/Close. A fixed-height row keeps it a band
// under the main diff rather than splitting the view in half.
func (p *lineDetailPanel) view(c *ui.Context, s *textSession) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(10).Gap(8).Radius(8).Margin(8).
		Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.GitMerge).TextColor(t.Accent)
			label := fmt.Sprintf("第 %d 行", p.oldRange.Start+1)
			if p.oldRange.Start != p.oldRange.End {
				label = fmt.Sprintf("第 %d–%d 行", p.oldRange.Start+1, p.oldRange.End+1)
			}
			ui.Text(c, label).Bold().Grow(1)
			iconTextButton(c, icons.Check, "应用").Disabled(p.oldState.ReadOnly && p.newState.ReadOnly).OnClick(s.applyLineDetail)
			iconButton(c, icons.Close, "关闭", "关闭这个对比面板").OnClick(s.closeLineDetail)
		})
		ui.Row(c).Gap(2).Height(140).Children(func() {
			lineDetailSide(c, "左侧", p.oldOK, &p.oldState)
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			lineDetailSide(c, "右侧", p.newOK, &p.newState)
		})
	})
}

func lineDetailSide(c *ui.Context, label string, ok bool, st *editor.State) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).PaddingX(6).PaddingY(2)
		if !ok {
			ui.Column(c).Grow(1).Center().Background(t.Background).Children(func() {
				ui.Text(c, "（这一侧没有这一行）").FontSize(12).TextColor(t.TextMuted)
			})
			return
		}
		editor.View(c, st).Grow(1)
	})
}
