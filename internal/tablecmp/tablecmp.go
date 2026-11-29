// Package tablecmp compares two tabular files (CSV or XLSX) cell by cell,
// rather than as plain text lines.
package tablecmp

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

// IsTable reports whether name's extension is one Load understands.
func IsTable(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv", ".xlsx", ".xlsm":
		return true
	}
	return false
}

// Sheet is one sheet's grid of cells, as strings (a cell's displayed text,
// not its formula or raw number format).
type Sheet struct {
	Name string
	Rows [][]string
}

// Load reads path (.csv, .xlsx or .xlsm) into one Sheet per sheet. A .csv
// file has exactly one sheet named "" (no sheet concept of its own).
func Load(path string) ([]Sheet, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		rows, err := loadCSV(path)
		if err != nil {
			return nil, err
		}
		return []Sheet{{Name: "", Rows: rows}}, nil
	case ".xlsx", ".xlsm":
		return loadXLSX(path)
	default:
		return nil, fmt.Errorf("tablecmp: unsupported file type %s", filepath.Ext(path))
	}
}

func loadCSV(path string) ([][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1 // allow ragged rows; Diff pads them itself
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row := make([]string, len(rec))
		copy(row, rec)
		rows = append(rows, row)
	}
	return rows, nil
}

func loadXLSX(path string) ([]Sheet, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var sheets []Sheet
	for _, name := range f.GetSheetList() {
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, err
		}
		sheets = append(sheets, Sheet{Name: name, Rows: rows})
	}
	return sheets, nil
}

// CellStatus says how a cell compares to its counterpart.
type CellStatus int

const (
	// Same means both sides have this cell with equal text.
	Same CellStatus = iota
	// Different means both sides have this cell but the text differs.
	Different
	// LeftOnly means the row or column (so this cell) exists only on the left.
	LeftOnly
	// RightOnly means the row or column (so this cell) exists only on the right.
	RightOnly
)

// Cell is one compared cell, with both sides' text (one side empty when the
// cell is LeftOnly or RightOnly) and its status.
type Cell struct {
	Left, Right string
	Status      CellStatus
}

// Grid is the cell-by-cell comparison of two sheets, padded to the same
// number of rows and columns as the larger side.
type Grid struct {
	Rows, Cols int
	Cells      [][]Cell // [row][col]
	// Changed, Added (right-only) and Removed (left-only) count whole rows:
	// a row counts as Changed if any of its cells differ, as Added if it
	// exists only on the right, Removed if only on the left.
	ChangedRows, AddedRows, RemovedRows int
}

// Diff compares two grids of rows cell by cell. Rows and columns are
// compared by position (row 0 against row 0, and so on) — there is no
// attempt to detect an inserted row shifting everything below it, the way
// line diff does for text. This matches what a spreadsheet user expects
// when comparing two exports of "the same" table: columns identified by
// header, rows usually in the same order.
func Diff(left, right [][]string) *Grid {
	rows := max(len(left), len(right))
	cols := 0
	for _, r := range left {
		cols = max(cols, len(r))
	}
	for _, r := range right {
		cols = max(cols, len(r))
	}

	g := &Grid{Rows: rows, Cols: cols, Cells: make([][]Cell, rows)}
	for i := 0; i < rows; i++ {
		leftRow := rowAt(left, i)
		rightRow := rowAt(right, i)
		hasLeftRow := i < len(left)
		hasRightRow := i < len(right)

		g.Cells[i] = make([]Cell, cols)
		rowChanged := false
		for j := 0; j < cols; j++ {
			l := cellAt(leftRow, j)
			r := cellAt(rightRow, j)
			c := Cell{Left: l, Right: r}
			switch {
			case !hasLeftRow:
				c.Status = RightOnly
			case !hasRightRow:
				c.Status = LeftOnly
			case l == r:
				c.Status = Same
			default:
				c.Status = Different
				rowChanged = true
			}
			g.Cells[i][j] = c
		}
		switch {
		case !hasLeftRow:
			g.AddedRows++
		case !hasRightRow:
			g.RemovedRows++
		case rowChanged:
			g.ChangedRows++
		}
	}
	return g
}

func rowAt(rows [][]string, i int) []string {
	if i < 0 || i >= len(rows) {
		return nil
	}
	return rows[i]
}

func cellAt(row []string, j int) string {
	if j < 0 || j >= len(row) {
		return ""
	}
	return row[j]
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
