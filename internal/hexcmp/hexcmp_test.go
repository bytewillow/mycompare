package hexcmp

import (
	"reflect"
	"testing"
)

func TestSummarize(t *testing.T) {
	a := make([]byte, 40)
	b := make([]byte, 50)
	b[3] = 1
	b[20] = 2
	s := Summarize(a, b)
	if s.FirstDiff != 3 {
		t.Errorf("FirstDiff = %d", s.FirstDiff)
	}
	if s.DiffBytes != 2+10 {
		t.Errorf("DiffBytes = %d", s.DiffBytes)
	}
	if want := []int{0, 1, 2, 3}; !reflect.DeepEqual(s.DiffRows, want) {
		t.Errorf("DiffRows = %v, want %v", s.DiffRows, want)
	}
	if Rows(a, b) != 4 {
		t.Errorf("Rows = %d", Rows(a, b))
	}
	if s := Summarize(a, a); s.DiffBytes != 0 || s.FirstDiff != -1 || len(s.DiffRows) != 0 {
		t.Errorf("equal files: %+v", s)
	}
}
