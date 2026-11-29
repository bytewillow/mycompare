package main

import (
	"fmt"
	"strconv"
	"strings"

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
	list     ui.ListState
	cur      int // the change last gone to, -1 none
	scrollTo int // item to bring into view in the next frame, -1 none
}

const (
	itemRow = iota
	itemHeader
	itemSep
)

// ruleItem is a row of the view's list: a row of the texts, the header of
// a change, or a separator of unchanged lines collapsed.
type ruleItem struct {
	kind  int
	row   int // in rows; a separator's first hidden row
	count int // the rows a separator hides
}

// ruleContext is how many unchanged rows show around a change.
const ruleContext = 3

func newRuleView() *ruleView {
	return &ruleView{cur: -1, scrollTo: -1, expanded: map[int]bool{}}
}

// refresh compares the buffers again when they, their texts or the rules
// changed since the last frame.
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
		v.list = ui.ListState{}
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
	add := func(row int) { v.items = append(v.items, ruleItem{kind: itemRow, row: row}) }
	rows := v.rows
	for i := 0; i < len(rows); {
		if r := rows[i]; r.Hunk >= 0 {
			if r.First {
				v.headers = append(v.headers, len(v.items))
				v.items = append(v.items, ruleItem{kind: itemHeader, row: i})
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
			v.items = append(v.items, ruleItem{kind: itemSep, row: i, count: j - i - head - tail})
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
	v.cur, v.scrollTo = k, v.headers[k]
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

func (v *ruleView) view(c *ui.Context, split bool) ui.Element {
	t := c.Theme()
	if v.scrollTo >= 0 {
		v.list.ScrollTo(v.scrollTo, ui.Start)
		v.scrollTo = -1
	}
	return ui.List(c, &v.list, len(v.items), func(i int) {
		it := v.items[i]
		switch it.kind {
		case itemSep:
			start := it.row
			ui.Row(c).PaddingX(8).PaddingY(2).Background(t.Surface).Children(func() {
				ui.Button(c, fmt.Sprintf("⋯ %d 行未改动，点击展开", it.count)).OnClick(func() {
					v.expanded[start] = true
					v.layoutItems()
				})
			})
		case itemHeader:
			v.header(c, v.rows[it.row].Hunk)
		default:
			v.row(c, v.rows[it.row], split)
		}
	}).Children(func() {
		if len(v.items) == 0 {
			ui.Text(c, "两边都是空的").TextColor(t.TextMuted).Padding(12)
		}
	})
}

func (v *ruleView) header(c *ui.Context, h int) {
	t := c.Theme()
	bg := t.Surface
	if h == v.cur {
		bg = t.Accent.Alpha(0.14)
	}
	ui.Row(c).Gap(8).PaddingX(8).PaddingY(3).AlignItems(ui.Center).
		Background(bg).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, fmt.Sprintf("差异 %d / %d", h+1, len(v.hunks))).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		iconTextButton(c, icons.ArrowLeft, "用左侧覆盖右侧").Tooltip("把右侧的这一块换成左侧的内容，之后可以保存").
			OnClick(func() { v.copyToRight(h) })
	})
}

// display is a line as the view shows it: without its line ending, its
// tabs as spaces.
func display(line string) string {
	return strings.ReplaceAll(linediff.TrimEOL(line), "\t", "    ")
}

func (v *ruleView) row(c *ui.Context, r rules.Row, split bool) {
	t := c.Theme()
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
	del, add := t.Danger, t.Success
	minor := t.Accent.Alpha(0.06)
	none := ui.Transparent

	if split {
		lbg, rbg, lmark, rmark := none, none, "", ""
		switch r.Kind {
		case rules.Minor:
			lbg, rbg, lmark, rmark = minor, minor, "≈", "≈"
		case rules.Changed:
			lbg, rbg = del.Alpha(0.10), add.Alpha(0.10)
		case rules.Deleted:
			lbg, rbg = del.Alpha(0.10), t.Surface
		case rules.Added:
			lbg, rbg = t.Surface, add.Alpha(0.10)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
			lineCell(c, r.L, lmark, ls, lbg, del)
			ui.Box(c).Width(1).Background(t.Border)
			lineCell(c, r.R, rmark, rs, rbg, add)
		})
		return
	}

	// One over the other: the left line, marked −, above the right one,
	// marked +; an unchanged line once, numbered as the right has it.
	ui.Column(c).FillWidth().Children(func() {
		switch r.Kind {
		case rules.Same:
			lineCell(c, r.R, "", rs, none, add)
		case rules.Minor:
			lineCell(c, r.R, "≈", rs, minor, add)
		default:
			if r.L >= 0 {
				lineCell(c, r.L, "−", ls, del.Alpha(0.10), del)
			}
			if r.R >= 0 {
				lineCell(c, r.R, "+", rs, add.Alpha(0.10), add)
			}
		}
	})
}

// lineCell is a line of one side: its number (none for -1), a marker,
// and its text, with the segments the other side lacks highlighted in hl.
func lineCell(c *ui.Context, num int, marker string, segs []linediff.Segment, bg, hl ui.Color) {
	t := c.Theme()
	ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Start).Background(bg).Children(func() {
		n := ""
		if num >= 0 {
			n = strconv.Itoa(num + 1)
		}
		ui.Text(c, n).Font("monospace").FontSize(12).TextColor(t.TextMuted).
			Width(48).TextAlign(ui.End).PaddingX(6).SingleLine()
		ui.Text(c, marker).Font("monospace").FontSize(12).TextColor(hl).Width(14).SingleLine()
		spans := make([]ui.Span, 0, len(segs))
		for _, s := range segs {
			if s.Text == "" {
				continue
			}
			sp := ui.Span{Text: s.Text}
			if s.Changed {
				sp.Background = hl.Alpha(0.28)
			}
			spans = append(spans, sp)
		}
		if len(spans) == 0 {
			spans = append(spans, ui.Span{Text: " "})
		}
		ui.RichText(c, spans...).Font("monospace").FontSize(12.5).Grow(1).MinWidth(0).PaddingX(4)
	})
}
