package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/fileutil"
	"mycompare/internal/store"
	"mycompare/internal/tablecmp"
)

func isTablePath(p string) bool {
	return tablecmp.IsTable(p)
}

// tableSession compares two CSV or XLSX files cell by cell, rather than as
// text lines. Read-only: MyCompare does not write spreadsheets back.
type tableSession struct {
	app                 *App
	leftPath, rightPath *ui.Signal[string]

	sheets    []string // names shared by position; "" for CSV
	sheet     *ui.Signal[int]
	grid      *tablecmp.Grid
	leftSize  int64
	rightSize int64
	loading   *ui.Signal[bool]
	err       *ui.Signal[string]
	gridGen   *ui.Signal[int]
	gen       int
}

func newTableSession(a *App, left, right string) *tableSession {
	s := &tableSession{
		app: a, leftPath: ui.NewSignal(left), rightPath: ui.NewSignal(right),
		sheet: ui.NewSignal(0), loading: ui.NewSignal(false), err: ui.NewSignal(""),
		gridGen: ui.NewSignal(0),
	}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

func newTableSessionFromState(a *App, t store.TabState) *tableSession {
	return newTableSession(a, t.Left, t.Right)
}

func (s *tableSession) State() store.TabState {
	return store.TabState{Kind: "table", Left: absPath(s.leftPath.Peek()), Right: absPath(s.rightPath.Peek())}
}

func (s *tableSession) Title() string {
	return "表格 " + shortPair(s.leftPath.Peek(), s.rightPath.Peek())
}
func (s *tableSession) Dirty() bool { return false }
func (s *tableSession) Close()      { s.gen++ }

func (s *tableSession) reload() {
	s.gen++
	gen := s.gen
	s.loading.Set(true)
	s.err.Set("")
	left, right := s.leftPath.Peek(), s.rightPath.Peek()
	go func() {
		var lsheets, rsheets []tablecmp.Sheet
		var lerr, rerr error
		var lsz, rsz int64
		if left != "" {
			lsheets, lerr = tablecmp.Load(left)
			if fi, e := os.Stat(left); e == nil {
				lsz = fi.Size()
			}
		}
		if right != "" {
			rsheets, rerr = tablecmp.Load(right)
			if fi, e := os.Stat(right); e == nil {
				rsz = fi.Size()
			}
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
			s.leftSize, s.rightSize = lsz, rsz
			s.buildSheets(lsheets, rsheets)
		})
	}()
}

// buildSheets pairs sheets by position: a CSV's single unnamed sheet
// against the other side's, or an XLSX's sheets in the order they come,
// since matching by name would miss a sheet renamed on one side (and the
// project's other comparisons, folders included, compare by position or
// by relative path, never by a value inside the file).
func (s *tableSession) buildSheets(left, right []tablecmp.Sheet) {
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	s.sheets = make([]string, n)
	for i := range s.sheets {
		name := ""
		if i < len(left) && left[i].Name != "" {
			name = left[i].Name
		} else if i < len(right) {
			name = right[i].Name
		}
		if name == "" {
			name = fmt.Sprintf("表 %d", i+1)
		}
		s.sheets[i] = name
	}
	if s.sheet.Peek() >= n {
		s.sheet.Set(0)
	}
	s.recompute(left, right)
}

func (s *tableSession) recompute(left, right []tablecmp.Sheet) {
	sheet := s.sheet.Peek()
	var l, r [][]string
	if sheet < len(left) {
		l = left[sheet].Rows
	}
	if sheet < len(right) {
		r = right[sheet].Rows
	}
	s.grid = tablecmp.Diff(l, r)
	s.gridGen.Update(func(n int) int { return n + 1 })
}

func (s *tableSession) swap() {
	l, r := s.leftPath.Peek(), s.rightPath.Peek()
	s.leftPath.Set(r)
	s.rightPath.Set(l)
	s.reload()
}

func (s *tableSession) View() {
	ui.Shortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8), style.Align(style.Center)).Children(func() {
			pathField(s.app, s.leftPath, "左侧表格（.csv / .xlsx）", false, s.reload)
			iconButton(icons.Swap, "交换左右", "交换左右").OnClick(s.swap)
			pathField(s.app, s.rightPath, "右侧表格（.csv / .xlsx）", false, s.reload)
		})
		toolbar(func() {
			ui.Show(func() bool { return len(s.sheets) > 1 }, func() {
				names := s.sheets
				label := ui.NewSignal(s.sheets[s.sheet.Peek()])
				ui.Select(label, names).OnChange(func() {
					for i, name := range names {
						if name == label.Peek() {
							s.sheet.Set(i)
						}
					}
					s.reload()
				})
			})
			ui.Spacer()
			ui.Dynamic(func() {
				switch {
				case s.loading.Get():
					ui.Text("加载中…").Style(style.TextColor(style.Palette.TextMuted))
				case s.grid != nil:
					s.gridGen.Get()
					ui.Textf("%d 行有改动 · 仅左侧 %d 行 · 仅右侧 %d 行",
						s.grid.ChangedRows, s.grid.RemovedRows, s.grid.AddedRows).Style(style.TextColor(style.Palette.TextMuted))
				}
			})
			// Bound through functions (not plain ui.Text(fileutil.HumanSize(...)),
			// which would read leftSize/rightSize exactly once, at mount,
			// while reload is still in flight and both are still their
			// zero value — a real run showed "0 B / 0 B" forever).
			ui.Text(func() string { s.gridGen.Get(); return fileutil.HumanSize(s.leftSize) }).Style(style.TextColor(style.Palette.TextMuted)).Tooltip("左侧文件大小")
			ui.Text(func() string { s.gridGen.Get(); return fileutil.HumanSize(s.rightSize) }).Style(style.TextColor(style.Palette.TextMuted)).Tooltip("右侧文件大小")
			iconButton(icons.RefreshCW, "重新加载", "重新加载（Cmd/Ctrl+R）").OnClick(s.reload)
		})
		ui.Show(func() bool { return s.err.Get() != "" }, func() {
			banner(s.err.Get(), style.Palette.Danger, "", nil)
		})
		ui.Show(func() bool { return s.err.Get() == "" }, func() {
			ui.Show(func() bool { s.gridGen.Get(); return s.loading.Get() || s.grid == nil }, func() {
				ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Show(func() bool { return s.loading.Get() }, func() {
						ui.Spinner()
					}, func() {
						ui.Text("选择或拖入左右两个表格文件开始对比").Style(style.TextColor(style.Palette.TextMuted))
					})
				})
			}, func() {
				// Show's branch body itself runs once, untracked, when
				// the branch mounts (confirmed by a real run: reading
				// gridGen here used to warn "reads a signal outside any
				// binding ... read it once and never again"). The outer
				// Show's cond only flips bool when grid appears or
				// disappears, not on every reload while it stays
				// non-nil, so a Dynamic reading gridGen here is what
				// actually remounts renderGrid's table on each reload.
				ui.Dynamic(func() {
					s.gridGen.Get()
					s.renderGrid()
				})
			})
		})
	})
}

// renderGrid shows the grid as a table with a row-number column, left and
// right values stacked in each cell (so a cell shows both sides at once
// rather than needing a click to see the other), colored by status.
func (s *tableSession) renderGrid() {
	g := s.grid
	cols := make([]ui.TableColumn, 0, g.Cols+1)
	cols = append(cols, ui.TableColumn{Title: "#", ID: "rownum", Width: 56, Align: style.End, RowHeader: true, Fixed: true})
	for j := 0; j < g.Cols; j++ {
		cols = append(cols, ui.TableColumn{Title: colName(j), ID: fmt.Sprintf("c%d", j), Width: 160})
	}
	rows := make([]int, g.Rows)
	for i := range rows {
		rows[i] = i
	}
	ui.Table(rows, func(row int) int { return row }, cols, func(row, col int) {
		if col == 0 {
			ui.Textf("%d", row+1).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			return
		}
		cell := g.Cells[row][col-1]
		switch cell.Status {
		case tablecmp.Same:
			ui.Text(cell.Left).Style(style.SingleLine(true)).TruncateMiddle()
		case tablecmp.Different:
			ui.Column().Style(style.Gap(1)).Children(func() {
				ui.Text(cell.Left).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true)).TruncateMiddle()
				ui.Text(cell.Right).Style(style.TextColor(style.Palette.Text), style.SingleLine(true)).TruncateMiddle()
			})
		case tablecmp.LeftOnly:
			ui.Text(cell.Left).Style(style.TextColor(colorLeftOnly()), style.SingleLine(true)).TruncateMiddle()
		case tablecmp.RightOnly:
			ui.Text(cell.Right).Style(style.TextColor(colorRightOnly()), style.SingleLine(true)).TruncateMiddle()
		}
	}).Style(style.Grow(1))
}

// colName gives a column its spreadsheet-style letter (A, B, …, Z, AA, …),
// the labeling a user comparing a CSV or XLSX already thinks in.
func colName(i int) string {
	name := ""
	for {
		name = string(rune('A'+i%26)) + name
		i = i/26 - 1
		if i < 0 {
			break
		}
	}
	return name
}
