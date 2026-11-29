package tablecmp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsTable(t *testing.T) {
	cases := map[string]bool{
		"a.csv":  true,
		"A.CSV":  true,
		"a.xlsx": true,
		"a.xlsm": true,
		"a.xls":  false, // legacy binary format, not supported
		"a.txt":  false,
		"a.tsv":  false,
	}
	for name, want := range cases {
		if got := IsTable(name); got != want {
			t.Errorf("IsTable(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestLoadCSV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.csv")
	os.WriteFile(path, []byte("a,b,c\n1,2,3\n"), 0o644)

	sheets, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(sheets) != 1 {
		t.Fatalf("got %d sheets, want 1", len(sheets))
	}
	want := [][]string{{"a", "b", "c"}, {"1", "2", "3"}}
	if !rowsEqual(sheets[0].Rows, want) {
		t.Errorf("rows = %v, want %v", sheets[0].Rows, want)
	}
}

func TestLoadCSVRaggedRows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.csv")
	os.WriteFile(path, []byte("a,b,c\n1,2\n"), 0o644)

	sheets, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(sheets[0].Rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(sheets[0].Rows))
	}
	if len(sheets[0].Rows[1]) != 2 {
		t.Errorf("ragged row = %v, want 2 fields", sheets[0].Rows[1])
	}
}

func rowsEqual(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

func TestDiffSame(t *testing.T) {
	left := [][]string{{"a", "b"}, {"1", "2"}}
	right := [][]string{{"a", "b"}, {"1", "2"}}
	g := Diff(left, right)
	if g.ChangedRows != 0 || g.AddedRows != 0 || g.RemovedRows != 0 {
		t.Errorf("identical grids: changed=%d added=%d removed=%d, want all 0",
			g.ChangedRows, g.AddedRows, g.RemovedRows)
	}
	for _, row := range g.Cells {
		for _, c := range row {
			if c.Status != Same {
				t.Errorf("cell %+v status = %v, want Same", c, c.Status)
			}
		}
	}
}

func TestDiffChangedCell(t *testing.T) {
	left := [][]string{{"a", "b"}, {"1", "2"}}
	right := [][]string{{"a", "b"}, {"1", "99"}}
	g := Diff(left, right)
	if g.ChangedRows != 1 {
		t.Errorf("ChangedRows = %d, want 1", g.ChangedRows)
	}
	if g.Cells[1][0].Status != Same {
		t.Errorf("cell [1][0] = %v, want Same", g.Cells[1][0].Status)
	}
	if g.Cells[1][1].Status != Different {
		t.Errorf("cell [1][1] = %v, want Different", g.Cells[1][1].Status)
	}
	if g.Cells[1][1].Left != "2" || g.Cells[1][1].Right != "99" {
		t.Errorf("cell [1][1] = %+v, want Left=2 Right=99", g.Cells[1][1])
	}
}

func TestDiffAddedRemovedRows(t *testing.T) {
	left := [][]string{{"a"}, {"b"}}
	right := [][]string{{"a"}, {"b"}, {"c"}}
	g := Diff(left, right)
	if g.AddedRows != 1 {
		t.Errorf("AddedRows = %d, want 1", g.AddedRows)
	}
	if g.Rows != 3 {
		t.Errorf("Rows = %d, want 3", g.Rows)
	}
	if g.Cells[2][0].Status != RightOnly {
		t.Errorf("row 2 status = %v, want RightOnly", g.Cells[2][0].Status)
	}

	g2 := Diff(right, left)
	if g2.RemovedRows != 1 {
		t.Errorf("RemovedRows = %d, want 1", g2.RemovedRows)
	}
	if g2.Cells[2][0].Status != LeftOnly {
		t.Errorf("row 2 status = %v, want LeftOnly", g2.Cells[2][0].Status)
	}
}

func TestDiffRaggedColumns(t *testing.T) {
	left := [][]string{{"a", "b", "c"}}
	right := [][]string{{"a", "b"}}
	g := Diff(left, right)
	if g.Cols != 3 {
		t.Errorf("Cols = %d, want 3", g.Cols)
	}
	if g.Cells[0][2].Status != Different {
		t.Errorf("extra column status = %v, want Different (right is empty)", g.Cells[0][2].Status)
	}
	if g.Cells[0][2].Left != "c" || g.Cells[0][2].Right != "" {
		t.Errorf("extra column = %+v, want Left=c Right=\"\"", g.Cells[0][2])
	}
}

func TestDiffEmptyBothSides(t *testing.T) {
	g := Diff(nil, nil)
	if g.Rows != 0 || g.Cols != 0 {
		t.Errorf("empty diff = %dx%d, want 0x0", g.Rows, g.Cols)
	}
}

// fuzzLikeRandomTables is a lightweight stand-in for the project's usual
// "replicate the algorithm and run thousands of random cases" check: it
// builds random left/right grids and asserts Diff's invariants hold.
func TestDiffInvariantsRandom(t *testing.T) {
	seed := uint64(1)
	next := func(n int) int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int(seed>>33) % n
	}
	abs := func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	}

	for trial := 0; trial < 2000; trial++ {
		lr := abs(next(6))
		rr := abs(next(6))
		lc := abs(next(5))
		rc := abs(next(5))

		left := randomGrid(lr, lc, next)
		right := randomGrid(rr, rc, next)
		g := Diff(left, right)

		wantRows := lr
		if rr > wantRows {
			wantRows = rr
		}
		if g.Rows != wantRows {
			t.Fatalf("trial %d: Rows = %d, want %d", trial, g.Rows, wantRows)
		}
		if len(g.Cells) != g.Rows {
			t.Fatalf("trial %d: len(Cells) = %d, want %d", trial, len(g.Cells), g.Rows)
		}
		hasLeftRow := func(i int) bool { return i < lr }
		hasRightRow := func(i int) bool { return i < rr }
		for i, row := range g.Cells {
			if len(row) != g.Cols {
				t.Fatalf("trial %d row %d: len = %d, want %d", trial, i, len(row), g.Cols)
			}
			for j, c := range row {
				switch {
				case hasLeftRow(i) && hasRightRow(i):
					if c.Left == c.Right && c.Status != Same {
						t.Fatalf("trial %d [%d][%d]: equal text but status %v", trial, i, j, c.Status)
					}
					if c.Left != c.Right && c.Status != Different {
						t.Fatalf("trial %d [%d][%d]: unequal text but status %v", trial, i, j, c.Status)
					}
				case hasLeftRow(i) && !hasRightRow(i):
					if c.Status != LeftOnly {
						t.Fatalf("trial %d [%d][%d]: status %v, want LeftOnly (row missing on right)", trial, i, j, c.Status)
					}
				case !hasLeftRow(i) && hasRightRow(i):
					if c.Status != RightOnly {
						t.Fatalf("trial %d [%d][%d]: status %v, want RightOnly (row missing on left)", trial, i, j, c.Status)
					}
				}
			}
		}
	}
}

func randomGrid(rows, cols int, next func(int) int) [][]string {
	if rows == 0 {
		return nil
	}
	g := make([][]string, rows)
	alphabet := []string{"a", "b", "c", ""}
	for i := range g {
		// Occasionally make a ragged (shorter) row, like real CSVs do.
		rowLen := cols
		if next(4) == 0 && cols > 0 {
			rowLen = next(cols)
		}
		row := make([]string, rowLen)
		for j := range row {
			row[j] = alphabet[next(len(alphabet))]
		}
		g[i] = row
	}
	return g
}
