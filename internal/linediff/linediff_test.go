package linediff

import (
	"reflect"
	"strings"
	"testing"
)

func apply(a, b []string, hunks []Hunk) []string {
	var out []string
	pos := 0
	for _, h := range hunks {
		out = append(out, a[pos:h.A0]...)
		out = append(out, b[h.B0:h.B1]...)
		pos = h.A1
	}
	return append(out, a[pos:]...)
}

func TestLines(t *testing.T) {
	cases := []struct{ a, b string }{
		{"", ""},
		{"a\n", ""},
		{"", "a\n"},
		{"a\nb\nc\n", "a\nb\nc\n"},
		{"a\nb\nc\n", "a\nx\nc\n"},
		{"a\nb\nc\nd\ne\n", "a\nc\nd\nf\ne\ng\n"},
		{"1\n2\n3\n4\n5\n6\n", "0\n2\n3\n5\n6\n7\n8\n"},
		{"x\ny\n", "y\nx\n"},
	}
	for _, c := range cases {
		a, b := SplitLines(c.a), SplitLines(c.b)
		h := Lines(a, b)
		got := strings.Join(apply(a, b, h), "")
		if got != c.b {
			t.Errorf("Lines(%q, %q): applying %v gives %q", c.a, c.b, h, got)
		}
	}
}

func TestMinimal(t *testing.T) {
	a := SplitLines("a\nb\nc\n")
	b := SplitLines("a\nx\nc\n")
	want := []Hunk{{1, 2, 1, 2}}
	if got := Lines(a, b); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSplitLines(t *testing.T) {
	got := SplitLines("a\nb")
	if !reflect.DeepEqual(got, []string{"a\n", "b"}) {
		t.Fatalf("got %q", got)
	}
}
