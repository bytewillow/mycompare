package linediff

import (
	"reflect"
	"testing"
)

func TestRulesHideDifferences(t *testing.T) {
	a := SplitLines("func main() {\n\tfmt.Println(\"Hi\")\n}\n")
	b := SplitLines("func  main()  {\r\n    fmt.println(\"hi\")   \r\n}")
	if len(Lines(a, b)) == 0 {
		t.Fatal("the raw texts differ")
	}
	space := Options{IgnoreSpace: true}
	if h := LinesFunc(a, b, space.Key); len(h) != 1 || h[0].A0 != 1 {
		t.Fatalf("ignoring spaces, only line 2 differs (in case): %v", h)
	}
	both := Options{IgnoreSpace: true, IgnoreCase: true}
	if h := LinesFunc(a, b, both.Key); len(h) != 0 {
		t.Fatalf("ignoring spaces and case, nothing differs: %v", h)
	}
}

func TestAlign(t *testing.T) {
	o := Options{IgnoreSpace: true}
	a := SplitLines("a\nb  c\nd\ne\n")
	b := SplitLines("a\nb c\nX\nY\ne\n")
	rows := Align(a, b, LinesFunc(a, b, o.Key))
	want := []Row{
		{Kind: RowSame, L: 0, R: 0, Hunk: -1},
		{Kind: RowMinor, L: 1, R: 1, Hunk: -1},
		{Kind: RowChanged, L: 2, R: 2, Hunk: 0, First: true},
		{Kind: RowAdded, L: -1, R: 3, Hunk: 0},
		{Kind: RowSame, L: 3, R: 4, Hunk: -1},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %+v", rows)
	}
}

func TestSplice(t *testing.T) {
	cases := []struct {
		target, block []string
		t0, t1        int
		want          string
	}{
		{[]string{"a\n", "b\n", "c\n"}, []string{"X\n"}, 1, 2, "a\nX\nc\n"},
		{[]string{"a\n", "b"}, []string{"x"}, 0, 1, "x\nb"}, // block's last line gets its line feed
		{[]string{"a"}, []string{"y\n"}, 1, 1, "a\ny\n"},    // appended after a last line without one
		{[]string{"a\n", "b\n"}, nil, 1, 2, "a\n"},          // a deletion
	}
	for _, c := range cases {
		if got := Splice(c.target, c.t0, c.t1, c.block); got != c.want {
			t.Errorf("Splice(%q, %d, %d, %q) = %q, want %q", c.target, c.t0, c.t1, c.block, got, c.want)
		}
	}
}

func join(segs []Segment, changed bool) string {
	s := ""
	for _, g := range segs {
		if g.Changed == changed {
			s += g.Text
		}
	}
	return s
}

func TestWords(t *testing.T) {
	l, r := Words(`return "Hello, " + name`, `return "Hello, " + strings.ToUpper(name) + "!"`, Options{})
	if join(l, true) != "" {
		t.Errorf("left has nothing the right lacks, got %q", join(l, true))
	}
	if got := join(r, true); got != `strings.ToUpper() + "!"` {
		t.Errorf("right's changes = %q", got)
	}
	l, r = Words("Foo  bar", "foo bar", Options{IgnoreSpace: true, IgnoreCase: true})
	if join(l, true) != "" || join(r, true) != "" {
		t.Errorf("nothing counts: %+v %+v", l, r)
	}
	_, r = Words("版本一", "版本二", Options{})
	if join(r, true) != "二" {
		t.Errorf("Chinese characters are words of their own: %+v", r)
	}
}
