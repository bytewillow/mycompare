package fileutil

import "testing"

func TestRoundTrip(t *testing.T) {
	text := "你好，世界\nhello\n"
	for _, enc := range []Encoding{UTF8, UTF8BOM, UTF16LE, UTF16BE, GB18030} {
		data, err := Encode([]byte(text), enc)
		if err != nil {
			t.Fatal(enc, err)
		}
		got, gotEnc := Decode(data)
		if got != text || gotEnc != enc {
			t.Errorf("%s: decoded %q as %s", enc, got, gotEnc)
		}
	}
}

func TestLooksBinary(t *testing.T) {
	if LooksBinary([]byte("plain text")) {
		t.Error("text taken as binary")
	}
	if !LooksBinary([]byte{0x7f, 'E', 'L', 'F', 0, 0}) {
		t.Error("binary taken as text")
	}
}
