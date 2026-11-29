// Package fileutil reads and writes text files in the encodings Chinese
// and Western users meet, and tells binary files apart.
package fileutil

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	xunicode "golang.org/x/text/encoding/unicode"
)

// Encoding is the encoding a text file was read in, and is saved in.
type Encoding string

const (
	UTF8    Encoding = "UTF-8"
	UTF8BOM Encoding = "UTF-8 BOM"
	UTF16LE Encoding = "UTF-16 LE"
	UTF16BE Encoding = "UTF-16 BE"
	GB18030 Encoding = "GB18030"
)

const sniff = 8000

// IsBinary reports whether the file at path looks binary: a NUL byte in
// its first few kilobytes, outside UTF-16 text. An empty path is not.
func IsBinary(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, sniff)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return LooksBinary(buf[:n]), nil
}

// LooksBinary reports whether data looks like the start of a binary file.
func LooksBinary(data []byte) bool {
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return false
	}
	return bytes.IndexByte(data, 0) >= 0
}

// ReadText reads the text file at path, "" for an empty path.
func ReadText(path string) (string, Encoding, error) {
	if path == "" {
		return "", UTF8, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", UTF8, err
	}
	s, enc := Decode(data)
	return s, enc, nil
}

// Decode decodes data by its byte order mark, as UTF-8 when valid, and as
// GB18030 (which covers GBK and GB2312) otherwise.
func Decode(data []byte) (string, Encoding) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(data[3:]), UTF8BOM
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		if s, err := decode(xunicode.UTF16(xunicode.LittleEndian, xunicode.ExpectBOM), data); err == nil {
			return s, UTF16LE
		}
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		if s, err := decode(xunicode.UTF16(xunicode.BigEndian, xunicode.ExpectBOM), data); err == nil {
			return s, UTF16BE
		}
	case utf8.Valid(data):
		return string(data), UTF8
	}
	if s, err := decode(simplifiedchinese.GB18030, data); err == nil {
		return s, GB18030
	}
	return string(data), UTF8
}

func decode(enc encoding.Encoding, data []byte) (string, error) {
	out, err := enc.NewDecoder().Bytes(data)
	return string(out), err
}

// Encode encodes UTF-8 text in enc.
func Encode(text []byte, enc Encoding) ([]byte, error) {
	switch enc {
	case UTF8BOM:
		return append([]byte{0xEF, 0xBB, 0xBF}, text...), nil
	case UTF16LE:
		return xunicode.UTF16(xunicode.LittleEndian, xunicode.UseBOM).NewEncoder().Bytes(text)
	case UTF16BE:
		return xunicode.UTF16(xunicode.BigEndian, xunicode.UseBOM).NewEncoder().Bytes(text)
	case GB18030:
		return simplifiedchinese.GB18030.NewEncoder().Bytes(text)
	}
	return text, nil
}

// WriteFile writes data to path, keeping the mode of a file already there.
func WriteFile(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	return os.WriteFile(path, data, mode)
}

// HumanSize writes a size as people read it.
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ShortTime writes a modification time.
func ShortTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05")
}
