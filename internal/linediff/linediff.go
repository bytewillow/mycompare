// Package linediff compares two sequences of lines with Myers' O(ND)
// algorithm and reports the changed ranges as hunks. It also compares
// under rules that let some differences not count (spaces, case), aligns
// two texts into rows, and finds the words changed within a line.
package linediff

import "strings"

// Hunk is a change: A[A0:A1] is replaced by B[B0:B1]. One of the ranges
// may be empty (a pure insertion or deletion).
type Hunk struct {
	A0, A1, B0, B1 int
}

// maxEditDistance bounds the work (and memory, which grows with its
// square) spent on one comparison. Past it, the middle of the texts is
// reported as a single replaced block, which is still correct, just
// coarser.
const maxEditDistance = 3000

// SplitLines splits s into lines that keep their line feeds; the last
// line has none when s does not end in one. An empty text has no lines.
func SplitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := make([]string, 0, strings.Count(s, "\n")+1)
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			lines = append(lines, s)
			break
		}
		lines = append(lines, s[:i+1])
		s = s[i+1:]
	}
	return lines
}

// Lines returns the hunks that turn a into b, in order.
func Lines(a, b []string) []Hunk { return LinesFunc(a, b, nil) }

// LinesFunc is Lines comparing the lines by key(line), or as they are when
// key is nil, as Options.Key does to ignore spaces or case.
func LinesFunc(a, b []string, key func(string) string) []Hunk {
	ids := make(map[string]int32, len(a)+len(b))
	intern := func(lines []string) []int32 {
		out := make([]int32, len(lines))
		for i, l := range lines {
			if key != nil {
				l = key(l)
			}
			id, ok := ids[l]
			if !ok {
				id = int32(len(ids))
				ids[l] = id
			}
			out[i] = id
		}
		return out
	}
	x, y := intern(a), intern(b)

	// The common prefix and suffix need no search.
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	xm, ym := x[pre:len(x)-suf], y[pre:len(y)-suf]

	matches := myers(xm, ym)
	matches = append(matches, [2]int{len(xm), len(ym)}) // sentinel

	var hunks []Hunk
	i, j := 0, 0
	for _, m := range matches {
		if m[0] > i || m[1] > j {
			hunks = append(hunks, Hunk{A0: pre + i, A1: pre + m[0], B0: pre + j, B1: pre + m[1]})
		}
		i, j = m[0]+1, m[1]+1
	}
	return hunks
}

// myers returns the pairs (i, j) of matched elements a[i] == b[j] of a
// shortest edit script, in increasing order, or nil when the edit distance
// exceeds maxEditDistance.
func myers(a, b []int32) [][2]int {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return nil
	}
	max := n + m
	off := max + 1
	v := make([]int32, 2*max+3)
	// trace[d] holds v[-d..d] as it was before round d.
	var trace [][]int32
	found := false
	for d := 0; d <= max && d <= maxEditDistance; d++ {
		snap := make([]int32, 2*d+1)
		copy(snap, v[off-d:off+d+1])
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = int(v[off+k+1])
			} else {
				x = int(v[off+k-1]) + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = int32(x)
			if x >= n && y >= m {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return nil
	}

	var pairs [][2]int
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		snap := trace[d]
		get := func(k int) int { return int(snap[k+d]) }
		k := x - y
		var prevK int
		if k == -d || (k != d && get(k-1) < get(k+1)) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := get(prevK)
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			pairs = append(pairs, [2]int{x - 1, y - 1})
			x--
			y--
		}
		x, y = prevX, prevY
	}
	// The snake of round 0 starts at (0, 0).
	for x > 0 && y > 0 {
		pairs = append(pairs, [2]int{x - 1, y - 1})
		x--
		y--
	}
	for i, j := 0, len(pairs)-1; i < j; i, j = i+1, j-1 {
		pairs[i], pairs[j] = pairs[j], pairs[i]
	}
	return pairs
}
