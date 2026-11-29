// Package rules compares texts under rules that let some differences not
// count: spaces, case, blank lines, comments, the
// contents of strings, lines that filters match, and text that
// replacements even out. Lines that the rules leave nothing of are
// unimportant: they are shown, but never make a difference.
package rules

import (
	"fmt"
	"regexp"
	"strings"

	"mycompare/internal/linediff"
)

// Replacement replaces what the regular expression From matches by To, on
// both sides, before they are compared, as a renamed identifier. To may
// refer to groups, as $1.
type Replacement struct {
	From, To string
}

// Rules say which differences do not count. The zero value compares texts
// as they are, but for their line endings.
type Rules struct {
	IgnoreSpace      bool // runs of spaces as one, none at the ends of lines
	IgnoreCase       bool
	IgnoreBlankLines bool // blank lines are unimportant
	IgnoreComments   bool // comments are dropped; lines of comments alone are unimportant
	IgnoreStrings    bool // the contents of strings are dropped
	// LineFilters are regular expressions: lines they match are
	// unimportant.
	LineFilters  []string
	Replacements []Replacement
}

// Active reports whether any rule is on.
func (r Rules) Active() bool {
	return r.IgnoreSpace || r.IgnoreCase || r.IgnoreBlankLines || r.IgnoreComments || r.IgnoreStrings ||
		len(r.LineFilters) > 0 || len(r.Replacements) > 0
}

// Summary describes the rules that are on, one by one.
func (r Rules) Summary() []string {
	var out []string
	add := func(on bool, s string) {
		if on {
			out = append(out, s)
		}
	}
	add(r.IgnoreSpace, "忽略空白")
	add(r.IgnoreCase, "忽略大小写")
	add(r.IgnoreBlankLines, "忽略空行")
	add(r.IgnoreComments, "忽略注释")
	add(r.IgnoreStrings, "忽略字符串内容")
	for _, f := range r.LineFilters {
		out = append(out, "过滤行 /"+f+"/")
	}
	for _, p := range r.Replacements {
		out = append(out, fmt.Sprintf("替换 /%s/ → %q", p.From, p.To))
	}
	return out
}

type replacement struct {
	re *regexp.Regexp
	to string
}

// Compiled is rules ready to compare with. It is safe for use by several
// goroutines at once.
type Compiled struct {
	Rules
	filters []*regexp.Regexp
	repl    []replacement
}

// Compile checks the regular expressions of r.
func (r Rules) Compile() (*Compiled, error) {
	c := &Compiled{Rules: r}
	for _, f := range r.LineFilters {
		re, err := regexp.Compile(f)
		if err != nil {
			return nil, fmt.Errorf("行过滤器 %q 不是有效的正则表达式：%v", f, err)
		}
		c.filters = append(c.filters, re)
	}
	for _, p := range r.Replacements {
		re, err := regexp.Compile(p.From)
		if err != nil {
			return nil, fmt.Errorf("替换规则 %q 不是有效的正则表达式：%v", p.From, err)
		}
		c.repl = append(c.repl, replacement{re, p.To})
	}
	return c, nil
}

// MustCompile is Compile for rules known to be valid; it panics otherwise.
func (r Rules) MustCompile() *Compiled {
	c, err := r.Compile()
	if err != nil {
		panic(err)
	}
	return c
}

// Line is a line as the rules compare it.
type Line struct {
	Key       string // what is compared
	Ignorable bool   // unimportant: it makes no difference
}

// Prepare works out how each line compares, its comments and strings told
// apart by syn (nil for none).
func (c *Compiled) Prepare(lines []string, syn *Syntax) []Line {
	out := make([]Line, len(lines))
	st := newState()
	lex := syn != nil && (c.IgnoreComments || c.IgnoreStrings)
	for i, raw := range lines {
		s := linediff.TrimEOL(raw)
		filtered := false
		for _, re := range c.filters {
			if re.MatchString(s) {
				filtered = true
				break
			}
		}
		hadComment := false
		if lex {
			// Scan filtered lines too, so that a comment they open
			// stays open in the lines after them.
			s, hadComment = syn.scan(s, &st, c.IgnoreComments, c.IgnoreStrings)
		}
		if filtered {
			out[i] = Line{Ignorable: true}
			continue
		}
		for _, r := range c.repl {
			s = r.re.ReplaceAllString(s, r.to)
		}
		if c.IgnoreSpace {
			s = strings.Join(strings.Fields(s), " ")
		}
		if c.IgnoreCase {
			s = strings.ToLower(s)
		}
		blank := strings.TrimSpace(s) == ""
		out[i] = Line{
			Key:       s,
			Ignorable: blank && (c.IgnoreBlankLines || (c.IgnoreComments && hadComment)),
		}
	}
	return out
}

// RowKind is what a row of two aligned texts shows.
type RowKind uint8

const (
	Same    RowKind = iota // the same line on both sides
	Minor                  // alike under the rules, or unimportant: no difference
	Changed                // a line replaced by another
	Deleted                // a line only the left has
	Added                  // a line only the right has
)

// Row is a row of two texts laid side by side.
type Row struct {
	Kind RowKind
	// L and R are the lines of each side, from 0, -1 for none.
	L, R int
	// Hunk is the difference the row belongs to, -1 for none; First marks
	// its first row.
	Hunk  int
	First bool
}

// Hunk is a difference: the left lines A0 to A1, exclusive, against the
// right lines B0 to B1. One of them may be empty.
type Hunk struct {
	A0, A1, B0, B1 int
}

// Result is a comparison under rules.
type Result struct {
	A, B  []string // the lines compared, with their line endings
	Rows  []Row
	Hunks []Hunk
	// Minor counts the rows that differ only in what the rules ignore,
	// or are unimportant; Added and Deleted the lines of the differences.
	Minor, Added, Deleted int
}

// CompareText compares two texts.
func (c *Compiled) CompareText(a, b string, syn *Syntax) Result {
	return c.Compare(linediff.SplitLines(a), linediff.SplitLines(b), syn)
}

func kept(lines []Line) (idx []int, keys []string) {
	for i, l := range lines {
		if !l.Ignorable {
			idx = append(idx, i)
			keys = append(keys, l.Key)
		}
	}
	return idx, keys
}

// Compare compares two texts' lines, which keep their line endings.
// Unimportant lines are left out of the comparison, then laid out beside
// what is around them as Minor rows.
func (c *Compiled) Compare(a, b []string, syn *Syntax) Result {
	ia, ka := kept(c.Prepare(a, syn))
	ib, kb := kept(c.Prepare(b, syn))
	res := Result{A: a, B: b}

	i, j := 0, 0 // the next line of each side to lay out
	p, q := 0, 0 // the next kept line of each side
	// minor lays out the lines up to toI and toJ, all unimportant, side
	// by side.
	minor := func(toI, toJ int) {
		for i < toI || j < toJ {
			r := Row{Kind: Minor, L: -1, R: -1, Hunk: -1}
			if i < toI {
				r.L = i
				i++
			}
			if j < toJ {
				r.R = j
				j++
			}
			res.Rows = append(res.Rows, r)
			res.Minor++
		}
	}
	// match lays out the kept lines p and q, which compare equal.
	match := func() {
		minor(ia[p], ib[q])
		r := Row{Kind: Same, L: ia[p], R: ib[q], Hunk: -1}
		if linediff.TrimEOL(a[ia[p]]) != linediff.TrimEOL(b[ib[q]]) {
			r.Kind = Minor
			res.Minor++
		}
		res.Rows = append(res.Rows, r)
		i, j = ia[p]+1, ib[q]+1
		p++
		q++
	}

	for _, h := range linediff.Lines(ka, kb) {
		for p < h.A0 {
			match()
		}
		// The unimportant lines before the difference stay out of it on
		// the sides it has lines of; on a side it has none of, it starts
		// where that side is.
		toI, toJ := i, j
		if h.A1 > h.A0 {
			toI = ia[h.A0]
		}
		if h.B1 > h.B0 {
			toJ = ib[h.B0]
		}
		minor(toI, toJ)
		hk := Hunk{A0: i, A1: i, B0: j, B1: j}
		if h.A1 > h.A0 {
			hk.A1 = ia[h.A1-1] + 1
		}
		if h.B1 > h.B0 {
			hk.B1 = ib[h.B1-1] + 1
		}
		k := len(res.Hunks)
		n, m := hk.A1-hk.A0, hk.B1-hk.B0
		for t := 0; t < max(n, m); t++ {
			r := Row{L: -1, R: -1, Hunk: k, First: t == 0}
			if t < n {
				r.L = hk.A0 + t
			}
			if t < m {
				r.R = hk.B0 + t
			}
			switch {
			case r.L >= 0 && r.R >= 0:
				r.Kind = Changed
			case r.L >= 0:
				r.Kind = Deleted
			default:
				r.Kind = Added
			}
			res.Rows = append(res.Rows, r)
		}
		res.Hunks = append(res.Hunks, hk)
		res.Deleted += n
		res.Added += m
		i, j = hk.A1, hk.B1
		p, q = h.A1, h.B1
	}
	for p < len(ia) && q < len(ib) {
		match()
	}
	minor(len(a), len(b))
	return res
}

// Equal reports whether two texts compare equal under the rules, without
// laying them out.
func (c *Compiled) Equal(a, b string, syn *Syntax) bool {
	_, ka := kept(c.Prepare(linediff.SplitLines(a), syn))
	_, kb := kept(c.Prepare(linediff.SplitLines(b), syn))
	if len(ka) != len(kb) {
		return false
	}
	for k := range ka {
		if ka[k] != kb[k] {
			return false
		}
	}
	return true
}

// WordOptions are the rules that apply within a line, for highlighting the
// words that changed.
func (r Rules) WordOptions() linediff.Options {
	return linediff.Options{IgnoreSpace: r.IgnoreSpace, IgnoreCase: r.IgnoreCase}
}

// ParseFilters reads line filters, one regular expression a line.
func ParseFilters(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// ParseReplacements reads replacements, one a line, as "from => to".
func ParseReplacements(text string) ([]Replacement, error) {
	var out []Replacement
	for n, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		from, to, ok := strings.Cut(l, "=>")
		if !ok {
			return nil, fmt.Errorf("替换规则第 %d 行缺少 “=>”：%s", n+1, strings.TrimSpace(l))
		}
		out = append(out, Replacement{From: strings.TrimSpace(from), To: strings.TrimSpace(to)})
	}
	return out, nil
}

// FormatFilters and FormatReplacements write what ParseFilters and
// ParseReplacements read.
func FormatFilters(f []string) string { return strings.Join(f, "\n") }

func FormatReplacements(rs []Replacement) string {
	lines := make([]string, len(rs))
	for i, r := range rs {
		lines[i] = r.From + " => " + r.To
	}
	return strings.Join(lines, "\n")
}
