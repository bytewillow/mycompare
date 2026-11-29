package hexcmp

import (
	"bytes"
	"fmt"
	"os"
)

// Width is the number of bytes in a row.
const Width = 16

// MaxSize is the largest file Load reads.
const MaxSize = 256 << 20

// Load reads the file at path, nil for an empty path.
func Load(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s 是文件夹", path)
	}
	if st.Size() > MaxSize {
		return nil, fmt.Errorf("%s 超过 %d MB，十六进制对比暂不支持", path, MaxSize>>20)
	}
	return os.ReadFile(path)
}

// Rows is the number of rows showing the longer of a and b.
func Rows(a, b []byte) int {
	return (max(len(a), len(b)) + Width - 1) / Width
}

// Differs reports whether the byte at i differs, a byte only one side has
// included.
func Differs(a, b []byte, i int) bool {
	if i >= len(a) || i >= len(b) {
		return i < len(a) || i < len(b)
	}
	return a[i] != b[i]
}

// Summary is what differs between two files.
type Summary struct {
	DiffRows  []int // rows with a difference, in order
	DiffBytes int
	FirstDiff int // offset of the first difference, -1 for none
}

// Summarize compares a and b.
func Summarize(a, b []byte) Summary {
	s := Summary{FirstDiff: -1}
	n := min(len(a), len(b))
	for row := 0; row*Width < n; row++ {
		lo, hi := row*Width, min((row+1)*Width, n)
		if bytes.Equal(a[lo:hi], b[lo:hi]) {
			continue
		}
		marked := false
		for i := lo; i < hi; i++ {
			if a[i] != b[i] {
				s.DiffBytes++
				if s.FirstDiff < 0 {
					s.FirstDiff = i
				}
				if !marked {
					s.DiffRows = append(s.DiffRows, row)
					marked = true
				}
			}
		}
	}
	if m := max(len(a), len(b)); m > n {
		if s.FirstDiff < 0 {
			s.FirstDiff = n
		}
		s.DiffBytes += m - n
		for row := n / Width; row <= (m-1)/Width; row++ {
			if k := len(s.DiffRows); k == 0 || s.DiffRows[k-1] != row {
				s.DiffRows = append(s.DiffRows, row)
			}
		}
	}
	return s
}

// Printable is the character showing b in the text column.
func Printable(b byte) byte {
	if b >= 0x20 && b < 0x7f {
		return b
	}
	return '.'
}
