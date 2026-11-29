package rules

import (
	"strings"
	"testing"
)

func TestScanComments(t *testing.T) {
	syn := SyntaxFor("main.go")
	st := newState()
	cases := []struct{ in, want string }{
		{`x := 1 // set x`, `x := 1`},
		{`s := "// not a comment"`, `s := "// not a comment"`},
		{`a /* one */ b`, `a  b`},
		{`c /* opens`, `c`},
		{`still comment`, ``},
		{`closes */ d`, ` d`},
		{"r := `raw // text", "r := `raw // text"},
		{"still raw /* text`", "still raw /* text`"},
	}
	for _, c := range cases {
		got, _ := syn.scan(c.in, &st, true, false)
		if got != c.want {
			t.Errorf("scan(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestScanStrings(t *testing.T) {
	syn := SyntaxFor("a.py")
	st := newState()
	got, _ := syn.scan(`print("hello \" world") # hi`, &st, true, true)
	if got != `print("")` {
		t.Errorf("got %q", got)
	}
}

func kinds(r Result) string {
	var b strings.Builder
	for _, row := range r.Rows {
		b.WriteByte("=~cda"[row.Kind])
	}
	return b.String()
}

func TestIgnoreComments(t *testing.T) {
	left := "func f() {\n\t// old note\n\treturn 1 // one\n}\n"
	right := "func f() {\n\treturn 1 // the number one\n\t/* added\n\t   block */\n}\n"
	syn := SyntaxFor("f.go")

	plain := Rules{}.MustCompile().CompareText(left, right, syn)
	if len(plain.Hunks) == 0 {
		t.Fatal("the texts differ")
	}
	r := Rules{IgnoreComments: true}.MustCompile().CompareText(left, right, syn)
	if len(r.Hunks) != 0 {
		t.Fatalf("only comments differ, got hunks %v (%s)", r.Hunks, kinds(r))
	}
	// Every line of both sides is laid out once, in order.
	checkLayout(t, r)
	if !(Rules{IgnoreComments: true}).MustCompile().Equal(left, right, syn) {
		t.Error("Equal disagrees with Compare")
	}
}

func TestFiltersAndReplacements(t *testing.T) {
	left := "version: 1.2.0\nname: aurora\nhost: old.example.com\n"
	right := "version: 1.3.0\nname: aurora\nhost: new.example.com\n"
	r := Rules{
		LineFilters:  []string{`^version:`},
		Replacements: []Replacement{{From: `\w+\.example\.com`, To: "HOST"}},
	}.MustCompile().CompareText(left, right, nil)
	if len(r.Hunks) != 0 || kinds(r) != "~=~" {
		t.Fatalf("got %s, hunks %v", kinds(r), r.Hunks)
	}
}

func TestBlankLinesAndChanges(t *testing.T) {
	left := "a\n\nb\nc\n"
	right := "a\nb\n\n\nX\n"
	r := Rules{IgnoreBlankLines: true}.MustCompile().CompareText(left, right, nil)
	if len(r.Hunks) != 1 {
		t.Fatalf("hunks = %v", r.Hunks)
	}
	h := r.Hunks[0]
	if h.A0 != 3 || h.A1 != 4 || h.B0 != 4 || h.B1 != 5 {
		t.Fatalf("the change is c → X alone, got %+v (%s)", h, kinds(r))
	}
	checkLayout(t, r)
}

func checkLayout(t *testing.T, r Result) {
	t.Helper()
	nextL, nextR := 0, 0
	for _, row := range r.Rows {
		if row.L >= 0 {
			if row.L != nextL {
				t.Fatalf("left line %d out of order in %s", row.L, kinds(r))
			}
			nextL++
		}
		if row.R >= 0 {
			if row.R != nextR {
				t.Fatalf("right line %d out of order in %s", row.R, kinds(r))
			}
			nextR++
		}
	}
	if nextL != len(r.A) || nextR != len(r.B) {
		t.Fatalf("laid out %d/%d and %d/%d lines", nextL, len(r.A), nextR, len(r.B))
	}
}

func TestParse(t *testing.T) {
	rs, err := ParseReplacements("foo => bar\n\n  (\\d+)px  =>  ${1}rem ")
	if err != nil || len(rs) != 2 || rs[1].From != `(\d+)px` || rs[1].To != "${1}rem" {
		t.Fatalf("got %+v, %v", rs, err)
	}
	if _, err := ParseReplacements("no arrow"); err == nil {
		t.Error("want an error")
	}
	if _, err := (Rules{LineFilters: []string{"("}}).Compile(); err == nil {
		t.Error("want an error for a bad filter")
	}
}
