package report

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mycompare/internal/dircmp"
	"mycompare/internal/rules"
)

func TestTextReport(t *testing.T) {
	var b strings.Builder
	left := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n<script>\n"
	right := "a\nB\nc\nd\ne\nf\ng\nh\ni\nj\n<script> x\n"
	err := TextReport(&b, left, right, TextOptions{LeftName: "l.txt", RightName: "r.txt", Generated: time.Unix(0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"2</b>处差异", "差异 1 / 2", "<mark>B</mark>", "&lt;script&gt;", "行未改动"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(out, "<script>") {
		t.Error("the text is not escaped")
	}
}

func TestTextReportRules(t *testing.T) {
	var b strings.Builder
	TextReport(&b, "x = 1 // one\n", "x = 1 // uno\n", TextOptions{
		LeftName: "a.go", RightName: "a.go", Rules: rules.Rules{IgnoreComments: true},
	})
	if out := b.String(); !strings.Contains(out, "两边内容相同") || !strings.Contains(out, "忽略注释") {
		t.Errorf("got %s", out)
	}
}

func TestFolderReport(t *testing.T) {
	l, r := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(l, "same.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(r, "same.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(l, "a.txt"), []byte("1"), 0o644)
	os.MkdirAll(filepath.Join(r, "new"), 0o755)
	res, err := dircmp.Compare(context.Background(), l, r, dircmp.Options{Mode: dircmp.Content}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	FolderReport(&b, res, FolderOptions{})
	out := b.String()
	if !strings.Contains(out, "a.txt") || !strings.Contains(out, "new/") {
		t.Errorf("differences missing: %s", out)
	}
	if strings.Contains(out, "<td>same.txt</td>") {
		t.Error("a differences report leaves same files out")
	}
	b.Reset()
	FolderReport(&b, res, FolderOptions{All: true})
	if !strings.Contains(b.String(), "<td>same.txt</td>") {
		t.Error("a full report lists every file")
	}
}
