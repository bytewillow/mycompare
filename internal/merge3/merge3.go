// Package merge3 merges two texts that both changed a common ancestor, as
// diff3 and git merge do, and edits the conflict blocks it writes.
package merge3

import (
	"strings"

	"mycompare/internal/linediff"
)

// Kind says what happened to a region of the base text.
type Kind int

const (
	Unchanged Kind = iota // neither side changed it
	LeftOnly              // only the left side changed it
	RightOnly             // only the right side changed it
	BothSame              // both sides made the same change
	Conflict              // the sides changed it differently
)

// Region is a run of base lines and what each side made of it. Lines keep
// their line feeds.
type Region struct {
	Kind              Kind
	Base, Left, Right []string
	BaseStart         int // first base line, from 0
}

// Result is a merge.
type Result struct {
	Regions    []Region
	Conflicts  int // regions of Kind Conflict
	AutoMerged int // changed regions merged without a conflict
}

// Markers of the conflict blocks written into the merged text.
const (
	MarkLeft  = "<<<<<<< 左侧"
	MarkBase  = "||||||| 基准"
	MarkSep   = "======="
	MarkRight = ">>>>>>> 右侧"
)

// Merge merges the texts left and right, which both came from base.
func Merge(base, left, right string) Result {
	return MergeLines(linediff.SplitLines(base), linediff.SplitLines(left), linediff.SplitLines(right))
}

type tagged struct {
	h     linediff.Hunk
	right bool
}

// MergeLines merges lines, which keep their line feeds.
func MergeLines(base, left, right []string) Result {
	hl := linediff.Lines(base, left)
	hr := linediff.Lines(base, right)

	all := make([]tagged, 0, len(hl)+len(hr))
	i, j := 0, 0
	for i < len(hl) || j < len(hr) {
		if j >= len(hr) || (i < len(hl) && hl[i].A0 <= hr[j].A0) {
			all = append(all, tagged{hl[i], false})
			i++
		} else {
			all = append(all, tagged{hr[j], true})
			j++
		}
	}

	var res Result
	pos, dl, dr := 0, 0, 0 // base lines done; side index minus base index
	for k := 0; k < len(all); {
		g0, g1 := all[k].h.A0, all[k].h.A1
		end := k + 1
		// Changes that overlap or touch form one group.
		for end < len(all) && all[end].h.A0 <= g1 {
			if all[end].h.A1 > g1 {
				g1 = all[end].h.A1
			}
			end++
		}
		var fl, ll, fr, lr *linediff.Hunk
		for t := k; t < end; t++ {
			h := &all[t].h
			if all[t].right {
				if fr == nil {
					fr = h
				}
				lr = h
			} else {
				if fl == nil {
					fl = h
				}
				ll = h
			}
		}
		l0, l1 := g0+dl, g1+dl
		if fl != nil {
			l0, l1 = fl.B0-(fl.A0-g0), ll.B1+(g1-ll.A1)
		}
		r0, r1 := g0+dr, g1+dr
		if fr != nil {
			r0, r1 = fr.B0-(fr.A0-g0), lr.B1+(g1-lr.A1)
		}

		if g0 > pos {
			res.Regions = append(res.Regions, Region{
				Kind: Unchanged, BaseStart: pos,
				Base: base[pos:g0], Left: left[pos+dl : g0+dl], Right: right[pos+dr : g0+dr],
			})
		}
		reg := Region{BaseStart: g0, Base: base[g0:g1], Left: left[l0:l1], Right: right[r0:r1]}
		switch {
		case fr == nil:
			reg.Kind = LeftOnly
		case fl == nil:
			reg.Kind = RightOnly
		case equal(reg.Left, reg.Right):
			reg.Kind = BothSame
		default:
			reg.Kind = Conflict
		}
		if reg.Kind == Conflict {
			res.Conflicts++
		} else {
			res.AutoMerged++
		}
		res.Regions = append(res.Regions, reg)

		pos, dl, dr = g1, l1-g1, r1-g1
		k = end
	}
	if pos < len(base) {
		res.Regions = append(res.Regions, Region{
			Kind: Unchanged, BaseStart: pos,
			Base: base[pos:], Left: left[pos+dl:], Right: right[pos+dr:],
		})
	}
	return res
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Text is the merged text, with conflict blocks between markers.
func (r Result) Text() string {
	var b strings.Builder
	for _, reg := range r.Regions {
		switch reg.Kind {
		case Unchanged, LeftOnly:
			writeLines(&b, reg.Left)
		case RightOnly, BothSame:
			writeLines(&b, reg.Right)
		case Conflict:
			b.WriteString(MarkLeft + "\n")
			writeBlock(&b, reg.Left)
			b.WriteString(MarkBase + "\n")
			writeBlock(&b, reg.Base)
			b.WriteString(MarkSep + "\n")
			writeBlock(&b, reg.Right)
			b.WriteString(MarkRight + "\n")
		}
	}
	return b.String()
}

func writeLines(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString(l)
	}
}

// writeBlock writes lines inside markers, ending the last with a line
// feed so that the marker after it starts a line.
func writeBlock(b *strings.Builder, lines []string) {
	writeLines(b, lines)
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		b.WriteString("\n")
	}
}

// Block is a conflict block found in a text.
type Block struct {
	Start, End        int // its lines, from 0, End past the closing marker
	Left, Base, Right []string
	HasBase           bool
}

func marker(line, m string) bool {
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, m) {
		return false
	}
	return len(line) == len(m) || line[len(m)] == ' '
}

// Blocks finds the conflict blocks of text: those of Text, or any written
// in git's style. Unclosed or nested markers are left alone.
func Blocks(text string) []Block {
	lines := linediff.SplitLines(text)
	var out []Block
	for i := 0; i < len(lines); i++ {
		if !marker(lines[i], "<<<<<<<") {
			continue
		}
		b := Block{Start: i}
		section := 0 // 0 left, 1 base, 2 right
		closed := false
	scan:
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			switch {
			case marker(l, "<<<<<<<"):
				break scan // a new block starts: this one is not closed
			case section == 0 && marker(l, "|||||||"):
				section, b.HasBase = 1, true
			case section < 2 && strings.TrimRight(l, "\r\n") == MarkSep:
				section = 2
			case section == 2 && marker(l, ">>>>>>>"):
				b.End, closed = j+1, true
				break scan
			default:
				switch section {
				case 0:
					b.Left = append(b.Left, l)
				case 1:
					b.Base = append(b.Base, l)
				default:
					b.Right = append(b.Right, l)
				}
			}
		}
		if closed {
			out = append(out, b)
			i = b.End - 1
		}
	}
	return out
}

// Choice resolves a conflict block.
type Choice int

const (
	TakeLeft Choice = iota
	TakeRight
	TakeBase
	LeftThenRight
	RightThenLeft
)

// Resolve replaces the conflict block index of text (as Blocks counts
// them) by the lines ch chooses. It reports false when there is no such
// block.
func Resolve(text string, index int, ch Choice) (string, bool) {
	blocks := Blocks(text)
	if index < 0 || index >= len(blocks) {
		return text, false
	}
	b := blocks[index]
	var repl []string
	switch ch {
	case TakeLeft:
		repl = b.Left
	case TakeRight:
		repl = b.Right
	case TakeBase:
		repl = b.Base
	case LeftThenRight:
		repl = append(append([]string{}, b.Left...), b.Right...)
	case RightThenLeft:
		repl = append(append([]string{}, b.Right...), b.Left...)
	}
	lines := linediff.SplitLines(text)
	var sb strings.Builder
	writeLines(&sb, lines[:b.Start])
	writeLines(&sb, repl)
	writeLines(&sb, lines[b.End:])
	return sb.String(), true
}
