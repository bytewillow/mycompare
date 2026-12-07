package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/hexcmp"
	"mycompare/internal/store"
)

// hexSession compares two files byte by byte.
type hexSession struct {
	app                 *App
	leftPath, rightPath *ui.Signal[string]
	left, right         []byte
	sum                 hexcmp.Summary
	loading             *ui.Signal[bool]
	err                 *ui.Signal[string]
	rowsSig             *ui.Signal[int] // row count, bumped when left/right/sum change
	listEl              *ui.ListElement[int, int]
	selected            *ui.Signal[int]
	gen                 int
}

func newHexSession(a *App, left, right string) *hexSession {
	s := &hexSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		selected: ui.NewSignal(-1), sum: hexcmp.Summary{FirstDiff: -1},
		loading: ui.NewSignal(false), err: ui.NewSignal(""), rowsSig: ui.NewSignal(0),
	}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

// newHexSessionFromState reopens a hex session as restoreSession saved it.
func newHexSessionFromState(a *App, t store.TabState) *hexSession {
	return newHexSession(a, t.Left, t.Right)
}

func (s *hexSession) State() store.TabState {
	return store.TabState{Kind: "hex", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek())}
}

func (s *hexSession) Title() string {
	return "十六进制 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *hexSession) Dirty() bool { return false }
func (s *hexSession) Close()      { s.gen++ }

func (s *hexSession) reload() {
	s.gen++
	gen := s.gen
	l, r := s.leftPath.Peek(), s.rightPath.Peek()
	s.loading.Set(true)
	s.err.Set("")
	go func() {
		lb, lerr := hexcmp.Load(l)
		rb, rerr := hexcmp.Load(r)
		sum := hexcmp.Summary{FirstDiff: -1}
		if lerr == nil && rerr == nil {
			sum = hexcmp.Summarize(lb, rb)
		}
		s.app.update(func() {
			if gen != s.gen {
				return
			}
			s.loading.Set(false)
			if err := firstErr(lerr, rerr); err != nil {
				s.err.Set(err.Error())
				return
			}
			s.left, s.right, s.sum = lb, rb, sum
			s.rowsSig.Update(func(n int) int { return n + 1 })
			s.selected.Set(-1)
			if len(sum.DiffRows) > 0 {
				s.selected.Set(sum.DiffRows[0])
				if s.listEl != nil {
					s.listEl.ScrollTo(sum.DiffRows[0], style.Center)
				}
			}
		})
	}()
}

// jump goes to the next (dir > 0) or previous row with a difference.
func (s *hexSession) jump(dir int) {
	rows := s.sum.DiffRows
	from := s.selected.Peek()
	if from < 0 && s.listEl != nil {
		first, _ := s.listEl.Visible()
		from = first - 1
	}
	var k int
	if dir > 0 {
		k = sort.SearchInts(rows, from+1)
	} else {
		k = sort.SearchInts(rows, from) - 1
	}
	if k < 0 || k >= len(rows) {
		return
	}
	s.selected.Set(rows[k])
	if s.listEl != nil {
		s.listEl.ScrollTo(rows[k], style.Center)
	}
}

func (s *hexSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8), style.Align(style.Center)).Children(func() {
			pathField(s.app, s.leftPath, "左侧文件", false, s.reload)
			iconButton(icons.Swap, "交换左右", "交换左右").OnClick(func() {
				l, r := s.leftPath.Peek(), s.rightPath.Peek()
				s.leftPath.Set(r)
				s.rightPath.Set(l)
				s.reload()
			})
			pathField(s.app, s.rightPath, "右侧文件", false, s.reload)
		})
		toolbar(func() {
			ui.Dynamic(func() {
				rows := s.rowsSig.Get()
				switch {
				case s.loading.Get():
					ui.Spinner()
					ui.Text("读取中…").Style(style.TextColor(style.Palette.TextMuted))
				case rows == 0 && len(s.left) == 0 && len(s.right) == 0:
					ui.Text("选择两个文件开始对比").Style(style.TextColor(style.Palette.TextMuted))
				case s.sum.DiffBytes == 0:
					ui.Textf("两个文件完全相同（%s）", fileutil.HumanSize(int64(len(s.left)))).Style(style.TextColor(style.Palette.Success))
				default:
					ui.Textf("%d 字节不同，分布在 %d 行 · 首个差异在 0x%X · 左 %s / 右 %s",
						s.sum.DiffBytes, len(s.sum.DiffRows), s.sum.FirstDiff,
						fileutil.HumanSize(int64(len(s.left))), fileutil.HumanSize(int64(len(s.right)))).Style(style.TextColor(style.Palette.Danger))
				}
			})
			ui.Spacer()
			none := func() bool { return len(s.sum.DiffRows) == 0 }
			iconButton(icons.ChevronUp, "上一处差异", "上一处差异").Disabled(none).OnClick(func() { s.jump(-1) })
			iconButton(icons.ChevronDown, "下一处差异", "下一处差异").Disabled(none).OnClick(func() { s.jump(1) })
			iconButton(icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		})
		const rowWidth = 1180
		header := ui.Row().Style(style.Overflow(style.Clip), style.Padding(4, 8, 4, 8), style.Background(style.Palette.Surface)).Children(func() {
			cols := make([]string, hexcmp.Width)
			for i := range cols {
				cols[i] = fmt.Sprintf("%02X", i)
			}
			hex := strings.Join(cols, " ") + " "
			pad := strings.Repeat(" ", hexcmp.Width)
			ui.Text("偏移      "+hex+" "+pad+" │ "+hex+" "+pad).
				Style(style.Font("monospace"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
		ui.Dynamic(func() {
			rows := s.rowsSig.Get()
			n := hexcmp.Rows(s.left, s.right)
			_ = rows
			rowIdx := make([]int, n)
			for i := range rowIdx {
				rowIdx[i] = i
			}
			list := ui.List(rowIdx, func(i int) int { return i }, func(i int, r ui.ListRow) { s.row(i) }).
				Style(style.Grow(1)).RowWidth(rowWidth).Select(s.selected)
			list.ScrollWith(header)
			s.listEl = list
		})
	})
}

func (s *hexSession) row(r int) {
	c := ui.Current()
	t := c.Theme()
	off := r * hexcmp.Width
	spans := []ui.Span{{Text: fmt.Sprintf("%08X  ", off), Style: style.Of(style.Font("monospace"), style.TextColor(style.Palette.TextMuted))}}
	spans = appendSide(spans, t, s.left, s.right, off)
	spans = append(spans, ui.Span{Text: " │ ", Style: style.Of(style.Font("monospace"), style.TextColor(style.Palette.Border))})
	spans = appendSide(spans, t, s.right, s.left, off)
	ui.Spans(spans).Style(style.Padding(1, 8, 1, 8), style.SingleLine(true))
}

// appendSide adds the spans of one side of a row: its bytes in hex, then
// as text, those differing from the other side highlighted.
func appendSide(spans []ui.Span, t *ui.Theme, a, b []byte, off int) []ui.Span {
	var run strings.Builder
	runDiff, started := false, false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		attr := style.Of(style.Font("monospace"), style.TextColor(t.Text))
		if runDiff {
			attr = style.Of(style.Font("monospace"), style.TextColor(t.Danger), style.Background(t.Danger.Alpha(0.18)))
		}
		spans = append(spans, ui.Span{Text: run.String(), Style: attr})
		run.Reset()
	}
	emit := func(text string, diff bool) {
		if started && diff != runDiff {
			flush()
		}
		runDiff, started = diff, true
		run.WriteString(text)
	}
	for i := 0; i < hexcmp.Width; i++ {
		idx := off + i
		if idx < len(a) {
			emit(fmt.Sprintf("%02X ", a[idx]), hexcmp.Differs(a, b, idx))
		} else {
			emit("   ", false)
		}
	}
	emit(" ", false)
	for i := 0; i < hexcmp.Width; i++ {
		idx := off + i
		if idx < len(a) {
			emit(string(hexcmp.Printable(a[idx])), hexcmp.Differs(a, b, idx))
		} else {
			emit(" ", false)
		}
	}
	flush()
	return spans
}
