package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/hexcmp"
	"mycompare/internal/store"
)

// hexSession compares two files byte by byte.
type hexSession struct {
	app                 *App
	leftPath, rightPath string
	left, right         []byte
	sum                 hexcmp.Summary
	loading             bool
	err                 string
	list                ui.ListState
	selected            int
	scrollTo            int // row to bring into view in the next frame, -1 none
	gen                 int
}

func newHexSession(a *App, left, right string) *hexSession {
	s := &hexSession{app: a, leftPath: left, rightPath: right, selected: -1, scrollTo: -1, sum: hexcmp.Summary{FirstDiff: -1}}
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
	return store.TabState{Kind: "hex", Left: absPath(s.leftPath), Right: absPath(s.rightPath)}
}

func (s *hexSession) Title() string { return "十六进制 " + shortPair(s.leftPath, s.rightPath) }
func (s *hexSession) Dirty() bool   { return false }
func (s *hexSession) Close()        { s.gen++ }

func (s *hexSession) reload() {
	s.gen++
	gen := s.gen
	l, r := s.leftPath, s.rightPath
	s.loading, s.err = true, ""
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
			s.loading = false
			if err := firstErr(lerr, rerr); err != nil {
				s.err = err.Error()
				return
			}
			s.left, s.right, s.sum = lb, rb, sum
			s.list = ui.ListState{}
			s.selected, s.scrollTo = -1, -1
			if len(sum.DiffRows) > 0 {
				s.selected, s.scrollTo = sum.DiffRows[0], sum.DiffRows[0]
			}
		})
	}()
}

// jump goes to the next (dir > 0) or previous row with a difference.
func (s *hexSession) jump(dir int) {
	rows := s.sum.DiffRows
	from := s.selected
	if from < 0 {
		first, _ := s.list.Visible()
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
	s.selected, s.scrollTo = rows[k], rows[k]
}

func (s *hexSession) View(c *ui.Context) {
	t := c.Theme()
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.reload)
	rows := hexcmp.Rows(s.left, s.right)
	s.list.Selected = &s.selected
	if s.scrollTo >= 0 {
		s.list.ScrollTo(s.scrollTo, ui.Center)
		s.scrollTo = -1
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).Padding(8).AlignItems(ui.Center).Children(func() {
			pathField(c, s.app, &s.leftPath, "左侧文件", false, s.reload)
			iconButton(c, icons.Swap, "交换左右", "交换左右").OnClick(func() {
				s.leftPath, s.rightPath = s.rightPath, s.leftPath
				s.reload()
			})
			pathField(c, s.app, &s.rightPath, "右侧文件", false, s.reload)
		})
		toolbar(c, func() {
			switch {
			case s.loading:
				ui.Spinner(c)
				ui.Text(c, "读取中…").TextColor(t.TextMuted)
			case rows == 0:
				ui.Text(c, "选择两个文件开始对比").TextColor(t.TextMuted)
			case s.sum.DiffBytes == 0:
				ui.Text(c, fmt.Sprintf("两个文件完全相同（%s）", fileutil.HumanSize(int64(len(s.left))))).TextColor(t.Success)
			default:
				ui.Text(c, fmt.Sprintf("%d 字节不同，分布在 %d 行 · 首个差异在 0x%X · 左 %s / 右 %s",
					s.sum.DiffBytes, len(s.sum.DiffRows), s.sum.FirstDiff,
					fileutil.HumanSize(int64(len(s.left))), fileutil.HumanSize(int64(len(s.right))))).TextColor(t.Danger)
			}
			ui.Spacer(c)
			none := len(s.sum.DiffRows) == 0
			iconButton(c, icons.ChevronUp, "上一处差异", "上一处差异").Disabled(none).OnClick(func() { s.jump(-1) })
			iconButton(c, icons.ChevronDown, "下一处差异", "下一处差异").Disabled(none).OnClick(func() { s.jump(1) })
			iconButton(c, icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
		})
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
		}
		const rowWidth = 1180
		header := ui.Row(c).Clip().PaddingX(8).PaddingY(4).Background(t.Surface).Children(func() {
			cols := make([]string, hexcmp.Width)
			for i := range cols {
				cols[i] = fmt.Sprintf("%02X", i)
			}
			hex := strings.Join(cols, " ") + " "
			pad := strings.Repeat(" ", hexcmp.Width)
			ui.Text(c, "偏移      "+hex+" "+pad+" │ "+hex+" "+pad).
				Font("monospace").TextColor(t.TextMuted).SingleLine()
		})
		list := ui.List(c, &s.list, rows, func(i int) { s.row(c, i) }).Grow(1).RowWidth(rowWidth)
		header.ScrollWith(list)
	})
}

func (s *hexSession) row(c *ui.Context, r int) {
	t := c.Theme()
	off := r * hexcmp.Width
	spans := []ui.Span{{Text: fmt.Sprintf("%08X  ", off), Font: "monospace", Color: t.TextMuted}}
	spans = appendSide(spans, t, s.left, s.right, off)
	spans = append(spans, ui.Span{Text: " │ ", Font: "monospace", Color: t.Border})
	spans = appendSide(spans, t, s.right, s.left, off)
	ui.RichText(c, spans...).PaddingX(8).PaddingY(1).SingleLine()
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
		sp := ui.Span{Text: run.String(), Font: "monospace", Color: t.Text}
		if runDiff {
			sp.Color, sp.Background = t.Danger, t.Danger.Alpha(0.18)
		}
		spans = append(spans, sp)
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
