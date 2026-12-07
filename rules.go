package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mycompare/internal/linediff"
	"mycompare/internal/rules"
)

// ruleView compares the two buffers of a text session under rules that
// MyGo's diff viewer has none of: spaces, case, comments, filters and the
// rest. It is a view of its own, read-only but for copying a change from
// the left into the right buffer; lines alike under the rules though their
// texts differ, and lines the rules leave out, show as minor differences,
// marked ≈, kept visible but never counted.
//
// Its computed fields (a, b, hunks, rows, items...) are plain, recomputed
// by refresh/layoutItems rather than held in signals: view() is always
// called from inside the ui.Dynamic in textSession.View that already
// remounts this whole view whenever the rules, the diff or the layout
// change, so by the time view() runs, refresh() has already brought them
// up to date for this mount — there is nothing left for a signal to add.
type ruleView struct {
	old, nw        *editor.Buffer
	oldVer, newVer uint64
	rules          *rules.Compiled
	syntax         *rules.Syntax
	a, b           []string
	hunks          []rules.Hunk
	rows           []rules.Row
	minor          int
	added, deleted int

	showAll  bool
	expanded map[int]bool // first rows of unchanged runs shown whole
	items    []ruleItem
	headers  []int // the item of each change's header
	listEl   *ui.ListElement[ruleItem, int]
	cur      int // the change last gone to, -1 none
}

const (
	itemRow = iota
	itemHeader
	itemSep
)

// ruleItem is a row of the view's list: a row of the texts, the header of
// a change, or a separator of unchanged lines collapsed. idx is its own
// position in items, used as the List's key: items is rebuilt in full on
// every refresh that actually changes anything (see the type doc), so a
// position-based key never outlives the data behind it.
type ruleItem struct {
	kind  int
	row   int // in rows; a separator's first hidden row
	count int // the rows a separator hides
	idx   int
}

// ruleContext is how many unchanged rows show around a change.
const ruleContext = 3

func newRuleView() *ruleView {
	return &ruleView{cur: -1, expanded: map[int]bool{}}
}

// refresh compares the buffers again when they, their texts or the rules
// changed since the last time it ran.
func (v *ruleView) refresh(old, nw *editor.Buffer, r *rules.Compiled, syn *rules.Syntax, showAll bool) {
	if old == v.old && nw == v.nw && old.Version() == v.oldVer && nw.Version() == v.newVer && r == v.rules && syn == v.syntax {
		if showAll != v.showAll {
			v.showAll = showAll
			v.layoutItems()
		}
		return
	}
	if old != v.old || nw != v.nw {
		v.expanded = map[int]bool{}
		v.listEl = nil
		v.cur = -1
	}
	v.old, v.nw, v.oldVer, v.newVer, v.rules, v.syntax, v.showAll = old, nw, old.Version(), nw.Version(), r, syn, showAll
	res := r.Compare(linediff.SplitLines(old.String()), linediff.SplitLines(nw.String()), syn)
	v.a, v.b, v.hunks, v.rows = res.A, res.B, res.Hunks, res.Rows
	v.minor, v.added, v.deleted = res.Minor, res.Added, res.Deleted
	if v.cur >= len(v.hunks) {
		v.cur = -1
	}
	v.layoutItems()
}

func (v *ruleView) layoutItems() {
	v.items, v.headers = v.items[:0], v.headers[:0]
	add := func(row int) { v.items = append(v.items, ruleItem{kind: itemRow, row: row, idx: len(v.items)}) }
	rows := v.rows
	for i := 0; i < len(rows); {
		if r := rows[i]; r.Hunk >= 0 {
			if r.First {
				v.headers = append(v.headers, len(v.items))
				v.items = append(v.items, ruleItem{kind: itemHeader, row: i, idx: len(v.items)})
			}
			add(i)
			i++
			continue
		}
		j := i
		for j < len(rows) && rows[j].Hunk < 0 {
			j++
		}
		head, tail := ruleContext, ruleContext
		if i == 0 {
			head = 0
		}
		if j == len(rows) {
			tail = 0
		}
		if !v.showAll && !v.expanded[i] && j-i > head+tail+1 {
			for q := i; q < i+head; q++ {
				add(q)
			}
			v.items = append(v.items, ruleItem{kind: itemSep, row: i, count: j - i - head - tail, idx: len(v.items)})
			for q := j - tail; q < j; q++ {
				add(q)
			}
		} else {
			for q := i; q < j; q++ {
				add(q)
			}
		}
		i = j
	}
}

// goTo brings change k into view.
func (v *ruleView) goTo(k int) {
	if k < 0 || k >= len(v.hunks) || k >= len(v.headers) {
		return
	}
	v.cur = k
	if v.listEl != nil {
		v.listEl.ScrollTo(v.headers[k], style.Start)
	}
}

// copyToRight puts the left lines of change k in the right buffer, in
// place of its right ones.
func (v *ruleView) copyToRight(k int) {
	if k < 0 || k >= len(v.hunks) {
		return
	}
	h := v.hunks[k]
	v.nw.Set(linediff.Splice(v.b, h.B0, h.B1, v.a[h.A0:h.A1]))
}

func (v *ruleView) view(split bool) ui.Element {
	el := ui.List(v.items, func(it ruleItem) int { return it.idx }, func(it ruleItem, r ui.ListRow) {
		switch it.kind {
		case itemSep:
			start := it.row
			ui.Row().Style(style.Padding(2, 8, 2, 8), style.Background(style.Palette.Surface)).Children(func() {
				ui.Button(fmt.Sprintf("⋯ %d 行未改动，点击展开", it.count)).OnClick(func() {
					v.expanded[start] = true
					v.layoutItems()
				})
			})
		case itemHeader:
			v.header(v.rows[it.row].Hunk)
		default:
			v.row(v.rows[it.row], split)
		}
	})
	if len(v.items) == 0 {
		el.Children(func() {
			ui.Text("两边都是空的").Style(style.TextColor(style.Palette.TextMuted), style.Padding(12))
		})
	}
	v.listEl = el
	return el.Element
}

func (v *ruleView) header(h int) {
	bg := style.Palette.Surface
	if h == v.cur {
		bg = style.Palette.Accent.Alpha(0.14)
	}
	ui.Row().Style(style.Gap(8), style.Padding(3, 8, 3, 8), style.Align(style.Center), style.Background(bg),
		style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Textf("差异 %d / %d", h+1, len(v.hunks)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Spacer()
		iconTextButton(icons.ArrowLeft, "用左侧覆盖右侧").Tooltip("把右侧的这一块换成左侧的内容，之后可以保存").
			OnClick(func() { v.copyToRight(h) })
	})
}

// display is a line as the view shows it: without its line ending, its
// tabs as spaces.
func display(line string) string {
	return strings.ReplaceAll(linediff.TrimEOL(line), "\t", "    ")
}

func (v *ruleView) row(r rules.Row, split bool) {
	lt, rt := "", ""
	if r.L >= 0 {
		lt = display(v.a[r.L])
	}
	if r.R >= 0 {
		rt = display(v.b[r.R])
	}
	ls, rs := []linediff.Segment{{Text: lt}}, []linediff.Segment{{Text: rt}}
	if r.Kind == rules.Changed {
		ls, rs = linediff.Words(lt, rt, v.rules.WordOptions())
	}
	del, add := style.Palette.Danger, style.Palette.Success
	minor := style.Palette.Accent.Alpha(0.06)
	none := style.Transparent

	if split {
		lbg, rbg, lmark, rmark := none, none, "", ""
		switch r.Kind {
		case rules.Minor:
			lbg, rbg, lmark, rmark = minor, minor, "≈", "≈"
		case rules.Changed:
			lbg, rbg = del.Alpha(0.10), add.Alpha(0.10)
		case rules.Deleted:
			lbg, rbg = del.Alpha(0.10), style.Palette.Surface
		case rules.Added:
			lbg, rbg = style.Palette.Surface, add.Alpha(0.10)
		}
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Stretch)).Children(func() {
			lineCell(r.L, lmark, ls, lbg, del)
			ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
			lineCell(r.R, rmark, rs, rbg, add)
		})
		return
	}

	// One over the other: the left line, marked −, above the right one,
	// marked +; an unchanged line once, numbered as the right has it.
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		switch r.Kind {
		case rules.Same:
			lineCell(r.R, "", rs, none, add)
		case rules.Minor:
			lineCell(r.R, "≈", rs, minor, add)
		default:
			if r.L >= 0 {
				lineCell(r.L, "−", ls, del.Alpha(0.10), del)
			}
			if r.R >= 0 {
				lineCell(r.R, "+", rs, add.Alpha(0.10), add)
			}
		}
	})
}

// lineCell is a line of one side: its number (none for -1), a marker,
// and its text, with the segments the other side lacks highlighted in hl.
func lineCell(num int, marker string, segs []linediff.Segment, bg, hl style.Color) {
	ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Start), style.Background(bg)).Children(func() {
		n := ""
		if num >= 0 {
			n = strconv.Itoa(num + 1)
		}
		ui.Text(n).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(48), style.TextAlign(style.End), style.Padding(0, 6, 0, 6), style.SingleLine(true))
		ui.Text(marker).Style(style.Font("monospace"), style.FontSize(12), style.TextColor(hl), style.Width(14), style.SingleLine(true))
		spans := make([]ui.Span, 0, len(segs))
		for _, s := range segs {
			if s.Text == "" {
				continue
			}
			sp := ui.Span{Text: s.Text}
			if s.Changed {
				sp.Style = style.Of(style.Background(hl.Alpha(0.28)))
			}
			spans = append(spans, sp)
		}
		if len(spans) == 0 {
			spans = append(spans, ui.Span{Text: " "})
		}
		ui.Spans(spans).Style(style.Font("monospace"), style.FontSize(12.5), style.Grow(1), style.MinWidth(0), style.Padding(0, 4, 0, 4))
	})
}
