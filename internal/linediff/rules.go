package linediff

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TrimEOL returns line without its line ending, \n or \r\n.
func TrimEOL(line string) string {
	line = strings.TrimSuffix(line, "\n")
	return strings.TrimSuffix(line, "\r")
}

// Options say which differences between lines do not count.
type Options struct {
	// IgnoreSpace takes runs of spaces and tabs as one space, and those
	// at the start and the end of a line as none.
	IgnoreSpace bool
	// IgnoreCase takes upper and lower case letters as the same.
	IgnoreCase bool
}

// Active reports whether any rule is on.
func (o Options) Active() bool { return o.IgnoreSpace || o.IgnoreCase }

// Key is the form in which a line is compared under o: without its line
// ending (so CRLF and LF lines, and a last line with or without its line
// feed, are alike), with its spaces and case evened out as o says.
func (o Options) Key(line string) string {
	s := TrimEOL(line)
	if o.IgnoreSpace {
		s = strings.Join(strings.Fields(s), " ")
	}
	if o.IgnoreCase {
		s = strings.ToLower(s)
	}
	return s
}

// RowKind is what a row of two aligned texts shows.
type RowKind uint8

const (
	RowSame    RowKind = iota // the same line on both sides
	RowMinor                  // lines alike under the rules, though their texts differ
	RowChanged                // a line replaced by another
	RowDeleted                // a line only the left has
	RowAdded                  // a line only the right has
)

// Row is a row of two texts laid side by side.
type Row struct {
	Kind RowKind
	// L and R are the lines of each side, from 0, -1 for none.
	L, R int
	// Hunk is the change the row belongs to, -1 for none, and First
	// marks its first row.
	Hunk  int
	First bool
}

// Align lays the lines of a and b out in rows, as hunks (from Lines or
// LinesFunc) pair them: unchanged lines across from each other, and the
// lines of a change paired in order, the longer side's rest alone.
func Align(a, b []string, hunks []Hunk) []Row {
	rows := make([]Row, 0, max(len(a), len(b)))
	same := func(i, j int) {
		k := RowSame
		if TrimEOL(a[i]) != TrimEOL(b[j]) {
			k = RowMinor
		}
		rows = append(rows, Row{Kind: k, L: i, R: j, Hunk: -1})
	}
	i, j := 0, 0
	for h, hk := range hunks {
		for i < hk.A0 && j < hk.B0 {
			same(i, j)
			i++
			j++
		}
		n, m := hk.A1-hk.A0, hk.B1-hk.B0
		for q := 0; q < max(n, m); q++ {
			r := Row{L: -1, R: -1, Hunk: h, First: q == 0}
			if q < n {
				r.L = hk.A0 + q
			}
			if q < m {
				r.R = hk.B0 + q
			}
			switch {
			case r.L >= 0 && r.R >= 0:
				r.Kind = RowChanged
			case r.L >= 0:
				r.Kind = RowDeleted
			default:
				r.Kind = RowAdded
			}
			rows = append(rows, r)
		}
		i, j = hk.A1, hk.B1
	}
	for i < len(a) && j < len(b) {
		same(i, j)
		i++
		j++
	}
	return rows
}

// Splice returns the text of target with its lines t0 to t1 replaced by
// block, ending lines where they meet so that none run together.
func Splice(target []string, t0, t1 int, block []string) string {
	var sb strings.Builder
	for _, l := range target[:t0] {
		sb.WriteString(l)
	}
	if len(block) > 0 && t0 > 0 && !strings.HasSuffix(target[t0-1], "\n") {
		sb.WriteString("\n")
	}
	for k, l := range block {
		sb.WriteString(l)
		if k == len(block)-1 && t1 < len(target) && !strings.HasSuffix(l, "\n") {
			sb.WriteString("\n")
		}
	}
	for _, l := range target[t1:] {
		sb.WriteString(l)
	}
	return sb.String()
}

// Segment is a run of a line's text, Changed when the other side lacks it.
type Segment struct {
	Text    string
	Changed bool
}

func isWord(r rune) bool {
	return r == '_' || ((unicode.IsLetter(r) || unicode.IsDigit(r)) && !unicode.Is(unicode.Han, r))
}

// tokens splits a line into runs of spaces, words, and single other
// characters; each Chinese character is a token of its own.
func tokens(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		j := i + size
		span := func(pred func(rune) bool) {
			for j < len(s) {
				r2, n := utf8.DecodeRuneInString(s[j:])
				if !pred(r2) {
					return
				}
				j += n
			}
		}
		switch {
		case unicode.IsSpace(r):
			span(unicode.IsSpace)
		case isWord(r):
			span(isWord)
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

func blank(t string) bool { return strings.TrimSpace(t) == "" }

// Words compares two lines word by word under o, and returns each as
// segments marking what the other lacks. Spaces never count as changed
// when o ignores them.
func Words(a, b string, o Options) (left, right []Segment) {
	ta, tb := tokens(a), tokens(b)
	key := func(t string) string {
		if o.IgnoreSpace && blank(t) {
			return " "
		}
		if o.IgnoreCase {
			return strings.ToLower(t)
		}
		return t
	}
	hunks := LinesFunc(ta, tb, key)
	ca, cb := make([]bool, len(ta)), make([]bool, len(tb))
	for _, h := range hunks {
		for i := h.A0; i < h.A1; i++ {
			ca[i] = true
		}
		for j := h.B0; j < h.B1; j++ {
			cb[j] = true
		}
	}
	return segments(ta, ca, o), segments(tb, cb, o)
}

func segments(toks []string, changed []bool, o Options) []Segment {
	var out []Segment
	for i, t := range toks {
		ch := changed[i] && !(o.IgnoreSpace && blank(t))
		if n := len(out); n > 0 && out[n-1].Changed == ch {
			out[n-1].Text += t
			continue
		}
		out = append(out, Segment{Text: t, Changed: ch})
	}
	return out
}
