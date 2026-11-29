package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/ui"

	"mycompare/internal/tablecmp"
	"mycompare/internal/fileutil"
	"mycompare/internal/store"
)

func isTablePath(p string) bool {
	return tablecmp.IsTable(p)
}

// tableSession compares two CSV or XLSX files cell by cell, rather than as
// text lines. Read-only: MyCompare does not write spreadsheets back.
type tableSession struct {
	app                 *App
	leftPath, rightPath string

	sheets       []string // names shared by position; "" for CSV
	sheet        int
	grid         *tablecmp.Grid
	leftSize     int64
	rightSize    int64
	loading      bool
	err          string
	gen          int

	table ui.ListState
}

func newTableSession(a *App, left, right string) *tableSession {
	s := &tableSession{app: a, leftPath: left, rightPath: right}
	if left != "" || right != "" {
		s.reload()
	}
	return s
}

func newTableSessionFromState(a *App, t store.TabState) *tableSession {
	return newTableSession(a, t.Left, t.Right)
}

func (s *tableSession) State() store.TabState {
	return store.TabState{Kind: "table", Left: absPath(s.leftPath), Right: absPath(s.rightPath)}
}

func (s *tableSession) Title() string { return "表格 " + shortPair(s.leftPath, s.rightPath) }
func (s *tableSession) Dirty() bool   { return false }
func (s *tableSession) Close()        { s.gen++ }

func (s *tableSession) reload() {
	s.gen++
	gen := s.gen
	s.loading, s.err = true, ""
	left, right := s.leftPath, s.rightPath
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
			s.loading = false
			if err := firstErr(lerr, rerr); err != nil {
				s.err = err.Error()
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
	if s.sheet >= n {
		s.sheet = 0
	}
	s.recompute(left, right)
}

func (s *tableSession) recompute(left, right []tablecmp.Sheet) {
	var l, r [][]string
	if s.sheet < len(left) {
		l = left[s.sheet].Rows
	}
	if s.sheet < len(right) {
		r = right[s.sheet].Rows
	}
	s.grid = tablecmp.Diff(l, r)
	s.table = ui.ListState{}
}

func (s *tableSession) swap() {
	s.leftPath, s.rightPath = s.rightPath, s.leftPath
	s.reload()
}

func (s *tableSession) View(c *ui.Context) {
	t := c.Theme()
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, s.reload)

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Gap(8).Padding(8).AlignItems(ui.Center).Children(func() {
			pathField(c, s.app, &s.leftPath, "左侧表格（.csv / .xlsx）", false, s.reload)
			ui.Button(c, "⇄").Tooltip("交换左右").OnClick(s.swap)
			pathField(c, s.app, &s.rightPath, "右侧表格（.csv / .xlsx）", false, s.reload)
		})
		toolbar(c, func() {
			if len(s.sheets) > 1 {
				sheet := s.sheets[s.sheet]
				if ui.Select(c, &sheet, s.sheets).Changed() {
					for i, name := range s.sheets {
						if name == sheet {
							s.sheet = i
						}
					}
					s.reload()
				}
			}
			ui.Spacer(c)
			switch {
			case s.loading:
				ui.Text(c, "加载中…").TextColor(t.TextMuted)
			case s.grid != nil:
				ui.Text(c, fmt.Sprintf("%d 行有改动 · 仅左侧 %d 行 · 仅右侧 %d 行",
					s.grid.ChangedRows, s.grid.RemovedRows, s.grid.AddedRows)).TextColor(t.TextMuted)
			}
			ui.Text(c, fileutil.HumanSize(s.leftSize)).TextColor(t.TextMuted).Tooltip("左侧文件大小")
			ui.Text(c, fileutil.HumanSize(s.rightSize)).TextColor(t.TextMuted).Tooltip("右侧文件大小")
			ui.Button(c, "重新加载").Tooltip("Cmd/Ctrl+R").OnClick(s.reload)
		})
		if s.err != "" {
			banner(c, s.err, t.Danger, "", nil)
			return
		}
		if s.loading || s.grid == nil {
			ui.Column(c).Grow(1).Center().Children(func() {
				if s.loading {
					ui.Spinner(c)
				} else {
					ui.Text(c, "选择或拖入左右两个表格文件开始对比").TextColor(t.TextMuted)
				}
			})
			return
		}
		s.renderGrid(c)
	})
}

// renderGrid shows the grid as a table with a row-number column, left and
// right values stacked in each cell (so a cell shows both sides at once
// rather than needing a click to see the other), colored by status.
func (s *tableSession) renderGrid(c *ui.Context) {
	t := c.Theme()
	g := s.grid
	cols := make([]ui.TableColumn, 0, g.Cols+1)
	cols = append(cols, ui.TableColumn{Title: "#", ID: "rownum", Width: 56, Align: ui.End, RowHeader: true, Fixed: true})
	for j := 0; j < g.Cols; j++ {
		cols = append(cols, ui.TableColumn{Title: colName(j), ID: fmt.Sprintf("c%d", j), Width: 160})
	}
	ui.Table(c, &s.table, cols, g.Rows, func(row, col int) {
		if col == 0 {
			ui.Text(c, fmt.Sprintf("%d", row+1)).TextColor(t.TextMuted).SingleLine()
			return
		}
		cell := g.Cells[row][col-1]
		switch cell.Status {
		case tablecmp.Same:
			ui.Text(c, cell.Left).SingleLine().TruncateMiddle()
		case tablecmp.Different:
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, cell.Left).TextColor(t.Danger).SingleLine().TruncateMiddle()
				ui.Text(c, cell.Right).TextColor(t.Text).SingleLine().TruncateMiddle()
			})
		case tablecmp.LeftOnly:
			ui.Text(c, cell.Left).TextColor(colorLeftOnly()).SingleLine().TruncateMiddle()
		case tablecmp.RightOnly:
			ui.Text(c, cell.Right).TextColor(colorRightOnly()).SingleLine().TruncateMiddle()
		}
	}).Grow(1)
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
